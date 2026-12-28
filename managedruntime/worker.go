package managedruntime

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"sync"
	"sync/atomic"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// runtimeEndpoint is the adapter result kept private until the manager qualifies
// and publishes a ResolvedEndpoint for a specific role and instance generation.
type runtimeEndpoint struct {
	Enabled         bool
	BaseURL         string
	Model           string
	FileDiarization bool
	SpeechModel     string
	CleanupModel    string
	Realtime        bool
	Profile         string
	// SwappedVoices reports that the loaded speech file lists its voice names
	// in the wrong order. See magpieSpeakerIDs.
	SwappedVoices bool
}

type runtimeAdapter interface {
	Inspect(context.Context) (string, []Model, error)
	Install(context.Context, func(float64)) (string, error)
	Pull(context.Context, string, func(AcquisitionProgress)) error
	RemoveModel(context.Context, string) error
	Remove(context.Context) error
	Start(context.Context, string) (processHandle, runtimeEndpoint, error)
}

type worker struct {
	mu              sync.Mutex
	publicationMu   sync.Mutex
	directory       string
	lockFile        *os.File
	lockErr         error
	configuration   workerConfig
	changed         func(workerSnapshot)
	logger          *slog.Logger
	checkIdle       func() error
	status          Status
	endpoint        runtimeEndpoint
	busy, closed    bool
	generation      uint64
	provider        provider
	adapter         runtimeAdapter
	ctx             context.Context
	cancel          context.CancelFunc
	operationCancel context.CancelFunc
	completion      *operationCompletion
	processCancel   context.CancelFunc
	output          processOutput
	outputLaunch    uint64
	startingProcess processHandle
	process         processHandle
	providerProcess *providerProcess
	wg              sync.WaitGroup
}

// Lease identities remain distinct even when a deleted instance is recreated.
var leaseGeneration atomic.Uint64

var operationSequence atomic.Uint64

type workerConfig struct {
	Model                        string
	DiarizationModel             string
	SpeechModel                  string
	CleanupModel                 string
	Enabled, Realtime, AutoStart bool
}

// selected lists every model the server loads.
func (c workerConfig) selected() []string {
	ids := []string{c.Model}
	for _, id := range []string{c.SpeechModel, c.CleanupModel, c.DiarizationModel} {
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c workerConfig) installed(models []Model) bool {
	for _, id := range c.selected() {
		if !slices.ContainsFunc(models, func(m Model) bool { return m.ID == id && m.Installed }) {
			return false
		}
	}
	return true
}

// serves reports whether the endpoint names every selected model.
func (e runtimeEndpoint) serves(c workerConfig) bool {
	return e.BaseURL != "" && e.Model != "" && (c.DiarizationModel == "" || e.FileDiarization) &&
		(c.SpeechModel == "" || e.SpeechModel != "") && (c.CleanupModel == "" || e.CleanupModel != "")
}

func newWorker(root string, p provider, cfg workerConfig, logger *slog.Logger, idle func() error, source artifact.Source) *worker {
	d := p.descriptor()
	return &worker{
		directory: root, configuration: cfg, provider: p, adapter: p.newAdapter(root, source),
		providerProcess: &providerProcess{}, logger: logger, checkIdle: idle,
		generation: leaseGeneration.Add(1),
		status:     Status{Supported: d.Supported, State: "not_installed", Version: d.Version, Progress: -1, Models: []Model{}},
	}
}

func (s *worker) GetStatus() Status { s.mu.Lock(); defer s.mu.Unlock(); return s.snapshotLocked() }

func (s *worker) snapshotLocked() Status {
	st := s.status
	if st.StartupProgress != nil {
		st.StartupProgress = new(*st.StartupProgress)
	}
	st.Enabled = s.configuration.Enabled
	st.SelectedModel = s.configuration.Model
	st.SelectedDiarizationModel = s.configuration.DiarizationModel
	st.SelectedSpeechModel = s.configuration.SpeechModel
	st.SelectedCleanupModel = s.configuration.CleanupModel
	st.Realtime = s.configuration.Realtime
	st.Models = cloneModels(st.Models)
	return st
}

// Private publication data keeps endpoint identity coherent without adding it
// to the renderer status DTO. Callbacks run outside the state mutex.
type workerSnapshot struct {
	Status
	activeModel        string
	activeSpeechModel  string
	activeCleanupModel string
}

func (s workerSnapshot) selects(i Instance) bool {
	return s.SelectedModel == i.Model && s.SelectedDiarizationModel == i.DiarizationModel &&
		s.SelectedSpeechModel == i.SpeechModel && s.SelectedCleanupModel == i.CleanupModel
}

func (s *worker) publicationLocked() workerSnapshot {
	return workerSnapshot{Status: s.snapshotLocked(), activeModel: s.endpoint.Model, activeSpeechModel: s.endpoint.SpeechModel, activeCleanupModel: s.endpoint.CleanupModel}
}

func (s *worker) notify() {
	s.publicationMu.Lock()
	defer s.publicationMu.Unlock()
	s.mu.Lock()
	snapshot := s.publicationLocked()
	s.mu.Unlock()
	if s.changed != nil {
		s.changed(snapshot)
	}
}

func (s *worker) resolveLocked() (runtimeEndpoint, error) {
	if !s.configuration.Enabled {
		return runtimeEndpoint{}, nil
	}
	// Mutation reserves busy before entering the activity gate. A start that
	// already captured an endpoint holds that gate until its active publication;
	// later starts must not cross the guard-to-transition gap.
	if !s.status.Supported || s.closed || s.busy || s.status.State != "running" || !s.liveEndpointLocked() {
		return runtimeEndpoint{}, ErrNotReady
	}
	return s.endpoint, nil
}

// The process monitor may still be waiting for the lock after a child exits.
func (s *worker) liveEndpointLocked() bool {
	if s.process == nil || !s.endpoint.Enabled {
		return false
	}
	if !s.endpoint.serves(s.configuration) {
		return false
	}
	select {
	case <-s.process.Done():
		return false
	default:
		return true
	}
}

func (s *worker) admitLocked() error {
	if !s.status.Supported {
		return ErrUnsupported
	}
	if s.closed {
		return errors.New("managed speech is shutting down")
	}
	if s.busy {
		return ErrBusy
	}
	return nil
}

func (s *worker) idle() error {
	if s.checkIdle != nil {
		if err := s.checkIdle(); err != nil {
			return &hostError{"finish active speech work before changing the managed runtime", err}
		}
	}
	return nil
}

func (s *worker) configureLocked(p workerConfig) processHandle {
	old := s.configuration
	s.configuration = p
	if old == p {
		return nil
	}
	s.generation = leaseGeneration.Add(1)
	if !slices.Equal(old.selected(), p.selected()) || !p.Enabled {
		if s.operationCancel != nil {
			s.operationCancel()
		}
		kill := s.process
		s.process = nil
		s.endpoint = runtimeEndpoint{}
		if s.processCancel != nil {
			s.processCancel()
			s.processCancel = nil
		}
		if kill != nil {
			s.status.State = "stopped"
		}
		return kill
	}
	s.endpoint.Realtime = p.Realtime
	return nil
}

func (s *worker) supportsModel(id string) bool {
	for _, model := range s.provider.descriptor().Models {
		if model.ID == id {
			return true
		}
	}
	return false
}
