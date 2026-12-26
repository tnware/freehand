package managedruntime

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"go.tnw.sh/freehand/compatibility"
)

// ManagerOptions connects runtime ownership to the host without depending on
// its settings store, UI, credentials, or application framework.
type ManagerOptions struct {
	// Directory is an absolute host-owned data directory. Installation and model
	// operations reject links, reparse points, and unsafe directory ancestors.
	Directory string
	// Instances is copied. Existing IDs and provider identities must remain
	// stable across host settings saves and library upgrades.
	Instances []Instance
	// SaveInstances persists inventory edits. It may join a matching reservation
	// through ReserveInstances when the host saves related settings atomically.
	// A nil callback leaves persistence entirely with the host.
	SaveInstances func([]Instance) error
	// Changed receives bounded status snapshots, never process output. Calls may
	// arrive on background goroutines and must return promptly. UI hosts must
	// marshal updates onto their UI/event boundary rather than blocking here.
	// Read-only Manager methods may be called synchronously. Mutating methods
	// and Close must be dispatched after returning: callback publication is
	// serialized, so synchronous mutation or shutdown can deadlock or time out.
	Changed func(InstanceStatus)
	// Logger is optional. Diagnostics contain bounded operation state only.
	Logger *slog.Logger
	// CheckIdle rejects changes that would invalidate in-flight host requests.
	// The callback must coordinate with request admission: publish active work
	// before releasing admission, and reject mutations while that work is active.
	// The host must ResolveFor after admission to obtain a current endpoint lease.
	CheckIdle func() error
}

type InstanceStatus struct {
	Instance          Instance `json:"instance"`
	Status            Status   `json:"status"`
	ActiveModel       string   `json:"activeModel"`
	ActiveSpeechModel string   `json:"activeSpeechModel,omitempty"`
}

type InstanceRequest struct {
	InstanceID string `json:"instanceID"`
}

type BackendRequest struct {
	InstanceID string `json:"instanceID"`
	Backend    string `json:"backend"`
}

type ModelRequest struct {
	InstanceID string `json:"instanceID"`
	Model      string `json:"model"`
}

type ResolvedEndpoint struct {
	InstanceID   string     `json:"instanceID"`
	Provider     ProviderID `json:"provider"`
	CatalogModel string     `json:"catalogModel"`
	Generation   uint64     `json:"generation"`
	BaseURL      string     `json:"baseURL"`
	Model        string     `json:"model"`
	Contract     Contract   `json:"contract"`
}

// Manager owns inventory and admission. Each instance delegates process state
// to one worker. Directory is the application-data root.
// Lock order is manager -> worker; callbacks and persistence run under neither.
type Manager struct {
	mu           sync.Mutex
	directory    string
	instances    []Instance
	workers      map[string]*worker
	retired      map[string]*worker
	processes    map[ProviderID]*providerProcess
	save         func([]Instance) error
	changed      func(InstanceStatus)
	logger       *slog.Logger
	checkIdle    func() error
	ctx          context.Context
	cancel       context.CancelFunc
	busy, closed bool
	transaction  *inventoryTransaction
	initErr      error
}

// NewManager is metadata-only. Invalid initial inventories fail closed at
// startup; callers should validate before committing a settings snapshot.
func NewManager(o ManagerOptions) *Manager {
	m := &Manager{directory: o.Directory, save: o.SaveInstances, changed: o.Changed, logger: o.Logger, checkIdle: o.CheckIdle, workers: map[string]*worker{}, retired: map[string]*worker{}}
	m.initErr = ValidateInstances(o.Instances)
	if m.initErr == nil {
		m.instances = slices.Clone(o.Instances)
		for _, i := range m.instances {
			m.workers[i.ID] = m.newWorker(i)
		}
	}
	return m
}

func instanceConfig(i Instance) workerConfig {
	_, realtimeErr := Qualify(i.Provider, i.Model, compatibility.Realtime)
	return workerConfig{Model: i.Model, SpeechModel: i.SpeechModel, Enabled: true, Realtime: realtimeErr == nil, AutoStart: i.AutoStart}
}

func (m *Manager) newWorker(i Instance) *worker {
	w := newWorker(instanceDirectory(m.directory, i.ID), providers[i.Provider], instanceConfig(i), m.logger, m.checkIdle)
	if m.processes == nil {
		m.processes = make(map[ProviderID]*providerProcess)
	}
	if m.processes[i.Provider] == nil {
		m.processes[i.Provider] = &providerProcess{}
	}
	w.providerProcess = m.processes[i.Provider]
	w.changed = func(snapshot workerSnapshot) { m.notifyWorker(i.ID, w, snapshot) }
	return w
}

func (m *Manager) GetProviders() []ProviderDescriptor {
	ids := make([]ProviderID, 0, len(providers))
	for id := range providers {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]ProviderDescriptor, 0, len(ids))
	for _, id := range ids {
		out = append(out, providers[id].descriptor())
	}
	return out
}

func instanceSnapshot(i Instance, w *worker) InstanceStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return InstanceStatus{Instance: i, Status: w.snapshotLocked(), ActiveModel: w.endpoint.Model, ActiveSpeechModel: w.endpoint.SpeechModel}
}

func (m *Manager) GetInstances() []InstanceStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]InstanceStatus, 0, len(m.instances))
	for _, i := range m.instances {
		out = append(out, instanceSnapshot(i, m.workers[i.ID]))
	}
	return out
}

func (m *Manager) notifyWorker(id string, w *worker, snapshot workerSnapshot) {
	m.mu.Lock()
	if m.closed || m.workers[id] != w || m.changed == nil {
		m.mu.Unlock()
		return
	}
	var st InstanceStatus
	for _, i := range m.instances {
		if i.ID == id {
			st = InstanceStatus{Instance: i, Status: snapshot.Status, ActiveModel: snapshot.activeModel, ActiveSpeechModel: snapshot.activeSpeechModel}
			break
		}
	}
	changed := m.changed
	m.mu.Unlock()
	changed(st)
}

func (m *Manager) notifyAll() {
	m.mu.Lock()
	pairs := make(map[string]*worker, len(m.workers))
	for id, w := range m.workers {
		pairs[id] = w
	}
	m.mu.Unlock()
	for _, w := range pairs {
		w.notify()
	}
}

func (m *Manager) ResolveFor(expected Instance, role compatibility.Role) (ResolvedEndpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.busy || m.initErr != nil {
		return ResolvedEndpoint{}, ErrNotReady
	}
	for _, i := range m.instances {
		if i.ID != expected.ID {
			continue
		}
		if i != expected {
			return ResolvedEndpoint{}, ErrNotReady
		}
		catalogModel := i.ModelForRole(role)
		c, err := Qualify(i.Provider, catalogModel, role)
		if err != nil {
			return ResolvedEndpoint{}, err
		}
		w := m.workers[i.ID]
		w.mu.Lock()
		defer w.mu.Unlock()
		ep, err := w.resolveLocked()
		if err != nil {
			return ResolvedEndpoint{}, err
		}
		model := ep.Model
		if i.Provider == NeMoSpeechCPP && role == compatibility.Speech {
			model = ep.SpeechModel
		}
		if model == "" {
			return ResolvedEndpoint{}, ErrNotReady
		}
		return ResolvedEndpoint{InstanceID: i.ID, Provider: i.Provider, CatalogModel: catalogModel, Generation: w.generation, BaseURL: ep.BaseURL, Model: model, Contract: c}, nil
	}
	return ResolvedEndpoint{}, ErrNotReady
}
