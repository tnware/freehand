package managedruntime

import (
	"errors"
	"slices"
)

// ApplyInstances replaces the inventory without calling SaveInstances.
// Use [ReserveInstances] before committing a durable settings transaction.
func ApplyInstances(m *Manager, instances []Instance) error {
	r, err := ReserveInstances(m, instances)
	if err != nil {
		return err
	}
	r.Finish(true)
	return nil
}

// publicationLocked only changes metadata and fences/cancels affected workers.
// Provider identity cannot change in-place: a different provider needs a new ID
// so no adapter can adopt another provider's installation or model cache.
func (m *Manager) publicationLocked(next []Instance) (kills []processHandle, closing, starting []*worker) {
	nextIDs := map[string]bool{}
	for _, i := range next {
		nextIDs[i.ID] = true
	}
	for _, old := range m.instances {
		w := m.workers[old.ID]
		if !nextIDs[old.ID] {
			w.mu.Lock()
			w.closed = true
			w.mu.Unlock()
			closing = append(closing, w)
			m.retired[old.ID] = w
			delete(m.workers, old.ID)
		}
	}
	for _, i := range next {
		w := m.workers[i.ID]
		if w == nil {
			w = m.newWorker(i)
			m.workers[i.ID] = w
			if m.ctx != nil {
				starting = append(starting, w)
			}
		} else {
			var old Instance
			for _, row := range m.instances {
				if row.ID == i.ID {
					old = row
					break
				}
			}
			if old != i {
				w.mu.Lock()
				generation := w.generation
				if p := w.configureLocked(instanceConfig(i)); p != nil {
					kills = append(kills, p)
				}
				if w.generation == generation {
					w.generation = leaseGeneration.Add(1)
				}
				w.mu.Unlock()
			}
		}
	}
	m.instances = slices.Clone(next)
	m.initErr = nil
	return
}

func (m *Manager) validateUpdateLocked(next []Instance) error {
	if err := ValidateInstances(next); err != nil {
		return err
	}
	// Existing duplicate providers remain repairable without rewriting IDs,
	// directories or Connections. Only retained identities may coexist; a
	// publication may reduce that legacy set, never add or replace a copy.
	seenProviders := make(map[ProviderID]string)
	for _, i := range next {
		if m.workers[i.ID] == nil {
			for _, old := range m.instances {
				if old.Provider == i.Provider {
					return errors.New("This runtime provider is already configured. Use its existing installation.")
				}
			}
			if _, exists := seenProviders[i.Provider]; exists {
				return errors.New("Only one instance per runtime provider may be configured.")
			}
		}
		seenProviders[i.Provider] = i.ID
	}
	// Deleted owners still count while draining: neither their process trees
	// nor directory mutations may be replaced by an unbounded stream of IDs.
	owners := len(m.workers) + len(m.retired)
	for _, i := range next {
		if m.workers[i.ID] == nil && m.retired[i.ID] == nil {
			owners++
		}
	}
	if owners > MaxInstances {
		return errors.New("Wait for deleted runtime instances to finish stopping before adding more.")
	}
	for _, i := range next {
		if m.retired[i.ID] != nil {
			return errors.New("Wait for the deleted runtime instance to finish stopping before reusing its ID.")
		}
		for _, old := range m.instances {
			if old.ID == i.ID && old.Provider != i.Provider {
				return errors.New("Use a new instance ID for a different runtime provider.")
			}
		}
	}
	return nil
}

func (m *Manager) finish(next []Instance, publish bool) {
	m.mu.Lock()
	var kills []processHandle
	var closing, starting []*worker
	if publish {
		kills, closing, starting = m.publicationLocked(next)
	}
	if m.closed {
		closing = append(closing, starting...)
		starting = nil
	}
	ctx := m.ctx
	m.busy = false
	m.mu.Unlock()
	for _, w := range closing {
		w.closeNow()
		// Admission is closed: reserve the directory until every old operation
		// and process monitor exits, then release the owner rather than leaking it.
		go func(w *worker) {
			w.wg.Wait()
			m.mu.Lock()
			for id, retired := range m.retired {
				if retired == w {
					delete(m.retired, id)
				}
			}
			m.mu.Unlock()
		}(w)
	}
	for _, p := range kills {
		p.Kill()
	}
	for _, w := range starting {
		_ = w.startup(ctx)
	}
	m.notifyAll()
}

func (m *Manager) change(update func([]Instance) ([]Instance, error)) error {
	m.mu.Lock()
	if err := m.admitLocked(); err != nil {
		m.mu.Unlock()
		return err
	}
	next, err := update(slices.Clone(m.instances))
	if err != nil {
		m.mu.Unlock()
		return err
	}
	r, err := m.reserveLocked(next, false)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if m.checkIdle != nil {
		if err := m.checkIdle(); err != nil {
			r.Finish(false)
			return &hostError{"Could not change managed runtimes. Finish active work and try again.", err}
		}
	}
	if m.save != nil {
		m.mu.Lock()
		r.transaction.joinable = true
		m.mu.Unlock()
		err = m.save(slices.Clone(next))
		m.mu.Lock()
		r.transaction.joinable = false
		m.mu.Unlock()
	}
	r.Finish(err == nil)
	if err != nil {
		return &hostError{"Could not save managed runtime changes. Review the host application settings, then try again.", err}
	}
	return nil
}

// SetInstance adds or updates an instance by ID, invoking SaveInstances when
// configured. A provider change requires a new ID. Changing the selected model
// stops the previous process. Call [Manager.Start] to launch the new selection.
func (m *Manager) SetInstance(i Instance) error {
	if err := ValidateInstance(i); err != nil {
		return err
	}
	return m.change(func(rows []Instance) ([]Instance, error) {
		for n := range rows {
			if rows[n].ID == i.ID {
				rows[n] = i
				return rows, nil
			}
		}
		return append(rows, i), nil
	})
}

// DeleteInstance removes an inventory entry, invoking SaveInstances when
// configured, and shuts down its worker. Installed files remain on disk.
// To uninstall them, complete [Manager.Remove] before deleting the entry.
func (m *Manager) DeleteInstance(r InstanceRequest) error {
	return m.change(func(rows []Instance) ([]Instance, error) {
		for n := range rows {
			if rows[n].ID == r.InstanceID {
				return slices.Delete(rows, n, n+1), nil
			}
		}
		return nil, errors.New("Choose an existing managed runtime instance.")
	})
}
