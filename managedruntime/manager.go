package managedruntime

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"sync"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// ManagerOptions connects runtime ownership to the host without depending on
// its settings store, UI, credentials, or application framework.
type ManagerOptions struct {
	// Directory is an absolute host-owned data directory. Installation and model
	// operations reject links, reparse points, and unsafe directory ancestors.
	// Each supported instance locks its installation before inspection and
	// keeps it through shutdown. Contention returns [ErrInstallationInUse].
	Directory string
	// OpenArtifact optionally supplies every missing pinned archive and model
	// file during explicit setup. With a source configured there is no fallback
	// to built-in downloads. See [ArtifactRequest] for the callback contract.
	OpenArtifact func(context.Context, ArtifactRequest) (io.ReadCloser, error)
	// Instances is copied. Existing IDs and provider identities must remain
	// stable across host settings saves and library upgrades.
	Instances []Instance
	// MaxInstances limits active and draining installations together.
	// Zero imposes no limit. If the initial inventory exceeds the limit,
	// Initialize and inventory edits fail. Reduce the saved inventory or
	// raise the limit before constructing the manager.
	MaxInstances int
	// SingleInstancePerProvider restricts new inventory entries and process
	// ownership to one installation per provider. Existing duplicates can
	// still be loaded and removed, but cannot be reinstalled until resolved.
	SingleInstancePerProvider bool
	// SaveInstances persists inventory edits. It may join a matching reservation
	// through [Manager.ReserveInstances] when the host saves related settings atomically.
	// A nil callback leaves persistence entirely with the host.
	SaveInstances func([]Instance) error
	// Changed receives bounded status snapshots, never process output. Calls may
	// overlap across instances and must return promptly. Synchronize shared
	// state and dispatch UI updates to the host's event loop. It is safe to
	// read snapshots with [Manager.Instances] here. Publication is serialized
	// per instance, so schedule waits, mutations, and Close after returning
	// to avoid deadlocks or timeouts.
	Changed func(InstanceStatus)
	// Logger is optional. Diagnostics contain bounded operation state only.
	Logger *slog.Logger
	// CheckIdle optionally rejects changes that would invalidate in-flight host
	// requests. Calls can overlap across instances. A host serializing all
	// mutations with its own requests may omit it. This guard receives no
	// instance ID, so rejecting all changes during active work affects every instance.
	// The callback must coordinate with request admission: publish active work
	// before releasing admission, and reject mutations while that work is active.
	// The host must ResolveFor after admission to obtain a current endpoint lease.
	CheckIdle func() error
}

// InstanceStatus pairs a saved selection with its observed state. ActiveModel,
// ActiveSpeechModel and ActiveCleanupModel are the names used for requests to
// the running server.
// They can differ from the catalog IDs in Instance.
type InstanceStatus struct {
	// Instance is the saved selection.
	Instance Instance `json:"instance"`
	// Status is the current state.
	Status Status `json:"status"`
	// ActiveModel is the running server's name for the main model, or empty.
	ActiveModel string `json:"activeModel"`
	// ActiveSpeechModel is the running server's name for the synthesis model, or
	// empty.
	ActiveSpeechModel string `json:"activeSpeechModel,omitempty"`
	// ActiveCleanupModel is the running server's name for the cleanup model, or
	// empty.
	ActiveCleanupModel string `json:"activeCleanupModel,omitempty"`
}

// InstanceRequest identifies one configured runtime by its stable instance ID.
type InstanceRequest struct {
	// InstanceID selects the instance.
	InstanceID string `json:"instanceID"`
}

// BackendRequest selects a binary for [Manager.InstallBackend]. Choose an
// available Backend from [Manager.BinaryOptions] for the instance's provider.
type BackendRequest struct {
	// InstanceID selects the instance.
	InstanceID string `json:"instanceID"`
	// Backend is "cpu", "cuda", "metal", or "vulkan".
	Backend string `json:"backend"`
}

// ModelRequest identifies a model to download or remove. Model is a catalog
// ID from [ProviderDescriptor], even when the server uses another name.
type ModelRequest struct {
	// InstanceID selects the instance.
	InstanceID string `json:"instanceID"`
	// Model is the catalog ID.
	Model string `json:"model"`
}

// ResolvedEndpoint describes a running server for one role. Send Model to
// BaseURL using Contract. CatalogModel identifies the corresponding inventory
// entry. A change in Generation invalidates previously resolved settings.
type ResolvedEndpoint struct {
	// InstanceID is the instance that owns the server.
	InstanceID string `json:"instanceID"`
	// Provider is the engine that runs it.
	Provider ProviderID `json:"provider"`
	// CatalogModel is the catalog ID of the model for this role.
	CatalogModel string `json:"catalogModel"`
	// Generation changes whenever the server or its settings change.
	Generation uint64 `json:"generation"`
	// BaseURL is the address for request routes.
	BaseURL string `json:"baseURL"`
	// Model is the name to send in requests.
	Model string `json:"model"`
	// Contract holds the profiles to send in requests.
	Contract Contract `json:"contract"`

	swappedVoices bool
}

// Voice returns what to send as the voice for name, which is usually name
// itself. Only call it when constructing a request by hand. The local package
// already applies any correction required by the loaded model revision.
func (e ResolvedEndpoint) Voice(name string) string {
	if e.swappedVoices {
		if id, ok := magpieSpeakerIDs[name]; ok {
			return id
		}
	}
	return name
}

// Manager owns the configured instances and their child processes. Construct
// it with [NewManager] and do not copy it. Concurrent callers can read status
// while work proceeds. Conflicting operations may return [ErrBusy].
type Manager struct {
	// Lock order is manager then worker. Callbacks and persistence run under neither.
	mu           sync.Mutex
	directory    string
	source       artifact.Source
	instances    []Instance
	workers      map[string]*worker
	retired      map[string]*worker
	maxInstances int
	processes    map[ProviderID]*providerProcess // non-nil for single-instance providers
	save         func([]Instance) error
	changed      func(InstanceStatus)
	logger       *slog.Logger
	checkIdle    func() error
	ctx          context.Context
	cancel       context.CancelFunc
	admitting    map[string]bool // Per-instance guard while handing off to a worker.
	busy, closed bool            // busy reserves the entire inventory for publication.
	transaction  *inventoryTransaction
	initErr      error
}

// NewManager copies the initial inventory without starting processes or
// downloading files. [Manager.Initialize] reports invalid initial settings.
// Use [ValidateInstances] to check settings before saving them.
func NewManager(o ManagerOptions) *Manager {
	m := &Manager{
		directory: o.Directory, save: o.SaveInstances, changed: o.Changed,
		logger: o.Logger, checkIdle: o.CheckIdle, maxInstances: o.MaxInstances, initErr: validateInventory(o.Instances, o.MaxInstances),
		workers: make(map[string]*worker), retired: make(map[string]*worker),
		admitting: make(map[string]bool),
	}
	if o.SingleInstancePerProvider {
		m.processes = make(map[ProviderID]*providerProcess)
	}
	if open := o.OpenArtifact; open != nil {
		m.source = func(ctx context.Context, request artifact.Request) (io.ReadCloser, error) {
			r, err := open(ctx, ArtifactRequest(request))
			if err == nil && r == nil {
				return nil, io.ErrUnexpectedEOF
			}
			return r, err
		}
	}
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
	return workerConfig{Model: i.Model, DiarizationModel: i.DiarizationModel, SpeechModel: i.SpeechModel, CleanupModel: i.CleanupModel, Enabled: true, Realtime: realtimeErr == nil, AutoStart: i.AutoStart}
}

func (m *Manager) newWorker(i Instance) *worker {
	w := newWorker(instanceDirectory(m.directory, i.ID), providers[i.Provider], instanceConfig(i), m.logger, m.checkIdle, m.source)
	if m.processes != nil {
		if m.processes[i.Provider] == nil {
			m.processes[i.Provider] = w.providerProcess
		}
		w.providerProcess = m.processes[i.Provider]
	}
	w.changed = func(snapshot workerSnapshot) { m.notifyWorker(i.ID, w, snapshot) }
	return w
}

// Providers returns the built-in catalog sorted by provider ID. It includes
// unsupported providers and can be called before [Manager.Initialize].
func (m *Manager) Providers() []ProviderDescriptor {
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
	return InstanceStatus{Instance: i, Status: w.snapshotLocked(), ActiveModel: w.endpoint.Model, ActiveSpeechModel: w.endpoint.SpeechModel, ActiveCleanupModel: w.endpoint.CleanupModel}
}

// Instances returns detached snapshots in inventory order. It reads the
// last observed state without rescanning files or waiting for pending work.
func (m *Manager) Instances() []InstanceStatus {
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
			// The selection can change while a snapshot waits here. That
			// change publishes its own status, so drop the older one.
			if !snapshot.selects(i) {
				m.mu.Unlock()
				return
			}
			st = InstanceStatus{Instance: i, Status: snapshot.Status, ActiveModel: snapshot.activeModel, ActiveSpeechModel: snapshot.activeSpeechModel, ActiveCleanupModel: snapshot.activeCleanupModel}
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

// ResolveFor returns the live endpoint for role if expected still matches the
// entire saved instance. It returns [ErrNotReady] if the selection changed or
// the endpoint is unavailable. It does not wait for startup or start a process.
// Call it after admitting the host request in coordination with CheckIdle.
func (m *Manager) ResolveFor(expected Instance, role compatibility.Role) (ResolvedEndpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.busy || m.admitting[expected.ID] || m.initErr != nil {
		return ResolvedEndpoint{}, ErrNotReady
	}
	for _, i := range m.instances {
		if i.ID != expected.ID {
			continue
		}
		if i != expected {
			return ResolvedEndpoint{}, ErrNotReady
		}
		if role == compatibility.Diarization && i.DiarizationModel == "" {
			return ResolvedEndpoint{}, ErrNotReady
		}
		catalogModel := i.ModelForRole(role)
		c, err := i.contract(role)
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
		if role == compatibility.Transcription {
			c.Behavior.Capabilities.FileDiarization = c.Behavior.Capabilities.FileDiarization && ep.FileDiarization
		}
		model := ep.Model
		switch {
		case role == compatibility.Diarization:
			// NeMo advertises the shared ASR companion under this verified ID.
			if i.Provider != NeMoSpeechCPP || !ep.FileDiarization {
				return ResolvedEndpoint{}, ErrNotReady
			}
			model = nemoDiarizationID
		case i.Provider == NeMoSpeechCPP && role == compatibility.Speech:
			model = ep.SpeechModel
		case i.CleanupModel != "" && role == compatibility.PostProcessing:
			model = ep.CleanupModel
		}
		if model == "" {
			return ResolvedEndpoint{}, ErrNotReady
		}
		return ResolvedEndpoint{InstanceID: i.ID, Provider: i.Provider, CatalogModel: catalogModel, Generation: w.generation, BaseURL: ep.BaseURL, Model: model, Contract: c, swappedVoices: role == compatibility.Speech && ep.SwappedVoices}, nil
	}
	return ResolvedEndpoint{}, ErrNotReady
}
