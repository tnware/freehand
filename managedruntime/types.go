package managedruntime

import (
	"go.tnw.sh/freehand/modelprofile"
)

// Model describes a catalog entry and its qualified roles. ID selects the
// model for setup. Read Installed from the instance's [Status] to check
// whether its files passed verification during the most recent inspection.
type Model struct {
	// Source says where the files come from.
	Source *ModelSource `json:"source,omitempty"`
	// ID is the catalog ID used in an [Instance].
	ID string `json:"id"`
	// Name is the display name.
	Name string `json:"name"`
	// Description is a short explanation for display.
	Description string `json:"description"`
	// SizeBytes is the total size of the model's files.
	SizeBytes int64 `json:"sizeBytes"`
	// Installed means the files were present and verified.
	Installed bool `json:"installed"`
	// UpdateAvailable means an older pinned release is installed. It keeps
	// working. DownloadModel replaces it.
	UpdateAvailable bool `json:"updateAvailable"`
	// RequiresUpdate means the installed runtime is too old for this model's
	// pinned release. Until it is updated, DownloadModel returns
	// [ErrUpdateRequired].
	RequiresUpdate bool `json:"requiresUpdate"`
	// Recommended marks a suggested choice.
	Recommended bool `json:"recommended"`
	// Realtime means the model accepts live audio.
	Realtime bool `json:"realtime"`
	// Profile is the main model profile ID. Prefer Contracts.
	Profile string `json:"profile"`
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
	// ID is the value to pass to [Manager.WaitOperation].
	ID uint64 `json:"id"`
	// Kind is the type of work.
	Kind string `json:"kind"`
	// Model is the model the work applies to, or empty.
	Model string `json:"model"`
	// Outcome says whether the work is running or how it ended.
	Outcome string `json:"outcome"`
	// Error is the failure in display text, or empty.
	Error string `json:"error"`
}

// AcquisitionProgress contains only bounded counters and an allowlisted phase.
// TotalBytes is zero when unknown. Bytes measure acquired bytes, not verified
// bytes; a full transfer is never evidence of successful installation.
type AcquisitionProgress struct {
	// Phase is "preparing", "downloading", "verifying", or empty.
	Phase string `json:"phase"`
	// Bytes is the number of bytes received.
	Bytes int64 `json:"bytes"`
	// TotalBytes is the expected size, or zero when unknown.
	TotalBytes int64 `json:"totalBytes"`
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
	// StartupProgress is the current launch step, or nil when not starting.
	StartupProgress *StartupProgress `json:"startupProgress,omitempty"`
	// Acquisition is the progress of a model download.
	Acquisition AcquisitionProgress `json:"acquisition"`
	// Operation is the latest work.
	Operation Operation `json:"operation"`
	// Supported means the engine can run on this computer.
	Supported bool `json:"supported"`
	// State is the state of the runtime.
	State string `json:"state"`
	// Enabled means the instance is configured for use.
	Enabled bool `json:"enabled"`
	// SelectedModel is the catalog ID of the main model.
	SelectedModel string `json:"selectedModel"`
	// SelectedDiarizationModel is the catalog ID of the speaker model, or empty.
	SelectedDiarizationModel string `json:"selectedDiarizationModel,omitempty"`
	// SelectedSpeechModel is the catalog ID of the synthesis model, or empty.
	SelectedSpeechModel string `json:"selectedSpeechModel,omitempty"`
	// SelectedCleanupModel is the catalog ID of the cleanup model, or empty.
	SelectedCleanupModel string `json:"selectedCleanupModel,omitempty"`
	// Realtime means the main model accepts live audio.
	Realtime bool `json:"realtime"`
	// Backend is the installed backend, or empty before installation.
	Backend string `json:"backend"`
	// Version is the engine release.
	Version string `json:"version"`
	// UpdateAvailable means a newer pinned release can be installed.
	UpdateAvailable bool `json:"updateAvailable"`
	// Progress is the fraction complete from 0 to 1, or -1.
	Progress float64 `json:"progress"`
	// Phase is the kind of work in progress, or empty.
	Phase string `json:"phase"`
	// Error is the latest failure in display text, or empty.
	Error string `json:"error"`
	// Models lists the engine's models and which are installed.
	Models []Model `json:"models"`
}
