package managedruntime

import (
	"go.tnw.sh/freehand/modelprofile"
)

// Model describes a catalog entry and its qualified roles. ID selects the
// model for setup. Read Installed from the instance's [Status] to check
// whether its files passed verification during the most recent inspection.
type Model struct {
	Source      *ModelSource `json:"source,omitempty"`
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	SizeBytes   int64        `json:"sizeBytes"`
	Installed   bool         `json:"installed"`
	// UpdateAvailable means an older pinned release is installed. It keeps
	// working. DownloadModel replaces it.
	UpdateAvailable bool `json:"updateAvailable"`
	// RequiresUpdate means the installed runtime is too old for this model's
	// pinned release. Until it is updated, DownloadModel returns
	// [ErrUpdateRequired].
	RequiresUpdate bool   `json:"requiresUpdate"`
	Recommended    bool   `json:"recommended"`
	Realtime       bool   `json:"realtime"`
	Profile        string `json:"profile"`
	// Contracts is the authoritative per-role capability catalog for this model.
	Contracts []Contract `json:"contracts"`
	// Behavior is the resolved model/backend contract, independent of manual settings.
	Behavior *modelprofile.Profile `json:"behavior,omitempty"`
}

// Operation records asynchronous work. ID is unique within this process.
// Outcome is [OutcomeRunning], [OutcomeSucceeded], [OutcomeCancelled], or
// [OutcomeFailed]. The next operation replaces this record in [Status].
// Pass ID to [Manager.WaitOperation] to wait for this specific operation.
//
// Kind is "startup" for the first inspection, "catalog" for a refresh,
// "install", "download", "remove_model", "remove", "start", "stop", or
// "restart".
type Operation struct {
	ID      uint64 `json:"id"`
	Kind    string `json:"kind"`
	Model   string `json:"model"`
	Outcome string `json:"outcome"`
	Error   string `json:"error"`
}

// AcquisitionProgress contains only bounded counters and an allowlisted phase.
// TotalBytes is zero when unknown. Bytes measure acquired bytes, not verified
// bytes; a full transfer is never evidence of successful installation.
type AcquisitionProgress struct {
	Phase      string `json:"phase"`
	Bytes      int64  `json:"bytes"`
	TotalBytes int64  `json:"totalBytes"`
}

// Status describes the instance at the time of observation. State describes
// the runtime, while Operation describes the latest work. A running server
// can remain usable after a failed catalog refresh. Use [Manager.ResolveFor]
// to check readiness for a request. Progress is a fraction or -1 when unknown.
// Version is the installed release, or the pinned one before installation.
// UpdateAvailable means the installed release is older than the pinned one. It
// keeps working until [Manager.Install] replaces it.
//
// State is "not_installed", "installing", "installed", "starting", "running",
// "stopping", "stopped", or "error". Downloading a model also reports
// "installing".
type Status struct {
	StartupProgress          *StartupProgress    `json:"startupProgress,omitempty"`
	Acquisition              AcquisitionProgress `json:"acquisition"`
	Operation                Operation           `json:"operation"`
	Supported                bool                `json:"supported"`
	State                    string              `json:"state"`
	Enabled                  bool                `json:"enabled"`
	SelectedModel            string              `json:"selectedModel"`
	SelectedDiarizationModel string              `json:"selectedDiarizationModel,omitempty"`
	SelectedSpeechModel      string              `json:"selectedSpeechModel,omitempty"`
	SelectedCleanupModel     string              `json:"selectedCleanupModel,omitempty"`
	Realtime                 bool                `json:"realtime"`
	Backend                  string              `json:"backend"`
	Version                  string              `json:"version"`
	UpdateAvailable          bool                `json:"updateAvailable"`
	Progress                 float64             `json:"progress"`
	Phase                    string              `json:"phase"`
	Error                    string              `json:"error"`
	Models                   []Model             `json:"models"`
}
