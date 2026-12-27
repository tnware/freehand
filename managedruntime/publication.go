package managedruntime

import "slices"

// InventoryReservation protects a validated inventory until durable persistence
// completes. Finish must be called on every path; Finish(true) marks a successful
// durable commit, Finish(false) aborts. Repeated calls are harmless. No manager
// lock is held while the caller persists or publishes settings.
type InventoryReservation struct {
	manager     *Manager
	transaction *inventoryTransaction
	finished    bool // guarded by manager.mu
}

type inventoryTransaction struct {
	next      []Instance
	holders   int
	committed bool
	joinable  bool
}

// ReserveInstances validates next and blocks conflicting changes while the
// host saves settings. Defer [InventoryReservation.Finish] with false, then call
// Finish(true) after a successful commit. The manager publishes the inventory
// when all participants finish. Do not also call [Manager.ApplyInstances].
//
// A SaveInstances callback may join its manager's reservation once by passing
// the same inventory. Competing changes return [ErrBusy] while it is reserved.
func (m *Manager) ReserveInstances(next []Instance) (*InventoryReservation, error) {
	if m == nil {
		return nil, ErrNotReady
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrNotReady
	}
	if tx := m.transaction; tx != nil && tx.joinable && slices.Equal(tx.next, next) {
		tx.joinable = false
		tx.holders++
		r := &InventoryReservation{manager: m, transaction: tx}
		m.mu.Unlock()
		return r, nil
	}
	r, err := m.reserveLocked(next, false)
	m.mu.Unlock()
	if err == nil && m.checkIdle != nil {
		if err = m.checkIdle(); err != nil {
			r.Finish(false)
			return nil, &hostError{"could not change managed runtimes; finish active work and try again", err}
		}
	}
	return r, err
}

func (m *Manager) reserveLocked(next []Instance, joinable bool) (*InventoryReservation, error) {
	if err := m.admitLocked(); err != nil {
		return nil, err
	}
	if len(m.admitting) != 0 {
		return nil, ErrBusy
	}
	if err := m.validateUpdateLocked(next); err != nil {
		return nil, err
	}
	for _, w := range m.workers {
		w.mu.Lock()
		busy := w.busy
		w.mu.Unlock()
		if busy {
			return nil, ErrBusy
		}
	}
	tx := &inventoryTransaction{next: slices.Clone(next), holders: 1, joinable: joinable}
	m.busy = true
	m.transaction = tx
	return &InventoryReservation{manager: m, transaction: tx}, nil
}

// Finish records whether the inventory was committed and releases this
// reservation. Only the first call for each reservation counts. If any
// participant committed, the last participant publishes the new inventory.
func (r *InventoryReservation) Finish(committed bool) {
	if r == nil || r.manager == nil {
		return
	}
	m := r.manager
	m.mu.Lock()
	if r.finished {
		m.mu.Unlock()
		return
	}
	r.finished = true
	tx := r.transaction
	tx.committed = tx.committed || committed
	tx.holders--
	if tx.holders != 0 {
		m.mu.Unlock()
		return
	}
	m.transaction = nil
	// busy remains reserved through publication, so no invalidating transition
	// can enter between precommit validation and publication.
	m.mu.Unlock()
	m.finish(tx.next, tx.committed)
}
