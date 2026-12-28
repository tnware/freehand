package managedruntime

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
	"go.tnw.sh/freehand/modelprofile"
)

// ProviderID identifies a built-in runtime family across settings saves.
type ProviderID string

// NeMoSpeechCPP identifies the NeMo-Speech.cpp speech server.
const NeMoSpeechCPP ProviderID = "nemo-speech-cpp"

// LlamaCPP identifies the llama.cpp text cleanup and transcription server.
const LlamaCPP ProviderID = "llama-cpp"

// WhisperCPP identifies the whisper.cpp transcription server.
const WhisperCPP ProviderID = "whisper-cpp"

// MaxInstances bounds the number of instances, including those still stopping
// after deletion.
const MaxInstances = 8

// LegacyInstanceID preserves the original single-runtime installation path.
const LegacyInstanceID = "nemo-default"

// Instance is the host's saved runtime selection. Keep ID and Provider stable
// to preserve the installation. Model is the primary catalog ID. NeMo can also
// load a SpeechModel for synthesis and a DiarizationModel for speaker labels.
// llama.cpp can load a CleanupModel next to a transcription model, or use a
// cleanup model as its only Model. AutoStart applies when the manager first
// inspects the instance and requires all selected models to be installed.
type Instance struct {
	// ID is a permanent identifier chosen by the host.
	ID string `json:"id"`
	// Name is the display name.
	Name string `json:"name"`
	// Provider is the engine that runs the models.
	Provider ProviderID `json:"provider"`
	// Model is the catalog ID of the main model.
	Model string `json:"model"`
	// DiarizationModel is the catalog ID of an optional speaker model.
	DiarizationModel string `json:"diarizationModel,omitempty"`
	// SpeechModel is the catalog ID of an optional synthesis model.
	SpeechModel string `json:"speechModel,omitempty"`
	// CleanupModel is the catalog ID of an optional cleanup model.
	CleanupModel string `json:"cleanupModel,omitempty"`
	// AutoStart starts the instance during [Manager.Initialize].
	AutoStart bool `json:"autoStart"`
}

// ModelForRole returns the selected model for one role. It is empty when NeMo
// has no speech model.
func (i Instance) ModelForRole(role compatibility.Role) string {
	switch {
	case role == compatibility.Diarization:
		return i.DiarizationModel
	case i.Provider == NeMoSpeechCPP && role == compatibility.Speech:
		return i.SpeechModel
	case i.CleanupModel != "" && role == compatibility.PostProcessing:
		return i.CleanupModel
	}
	return i.Model
}

// Contract pairs the server protocol with the selected model's behavior for
// one role. Pass both profiles to the corresponding inference client.
type Contract struct {
	// Role is the task this contract covers.
	Role compatibility.Role `json:"role"`
	// CompatibilityProfile selects the server's protocol.
	CompatibilityProfile compatibility.ID `json:"compatibilityProfile"`
	// ModelProfile selects the rules for the model's behavior.
	ModelProfile modelprofile.ID `json:"modelProfile"`
	// Behavior is the resolved profile, for display and option checks.
	Behavior modelprofile.Profile `json:"behavior"`
}

// ProviderDescriptor describes the built-in catalog and host support.
// Backends lists candidates for this platform. Accelerator availability can
// depend on the installed hardware and drivers. Source includes pinned
// artifacts for other platforms and existing installations.
type ProviderDescriptor struct {
	// UnavailableReason explains in display text why Supported is false.
	UnavailableReason string `json:"unavailableReason,omitempty"`
	// Backends lists potential fresh installations on this host. NeMo chooses automatically.
	Backends []string `json:"backends"`
	// Source lists the pinned downloads.
	Source *RuntimeSource `json:"source,omitempty"`
	// ID identifies the engine.
	ID ProviderID `json:"id"`
	// Name is the display name.
	Name string `json:"name"`
	// Version is the pinned release.
	Version string `json:"version"`
	// Supported means the engine can be installed on this computer.
	Supported bool `json:"supported"`
	// Models lists the catalog. It does not show what is installed.
	Models []Model `json:"models"`
}

// Providers own their metadata, qualification and adapter construction. This
// registry contains implemented providers only, not future placeholders.
type provider interface {
	descriptor() ProviderDescriptor
	qualify(string, compatibility.Role) (Contract, error)
	newAdapter(string, artifact.Source) runtimeAdapter
}

var providers = map[ProviderID]provider{NeMoSpeechCPP: nemoProvider{}, LlamaCPP: llamaProvider, WhisperCPP: whisperProvider}

// Qualify returns the contract for a supported provider, catalog model ID,
// and role. It does not check host support, local installation, or readiness.
func Qualify(id ProviderID, model string, role compatibility.Role) (Contract, error) {
	p, ok := providers[id]
	if !ok {
		return Contract{}, errors.New("choose a supported managed runtime provider")
	}
	return p.qualify(model, role)
}

// QualifyInstance describes a valid selection without inspecting files or
// starting a process. Unlike [Qualify], it accounts for selected companions.
// Use [Manager.ResolveFor] to check what the running instance can serve.
func QualifyInstance(i Instance, role compatibility.Role) (Contract, error) {
	if err := ValidateInstance(i); err != nil {
		return Contract{}, err
	}
	return i.contract(role)
}

// The manager has already validated its inventory.
func (i Instance) contract(role compatibility.Role) (Contract, error) {
	c, err := Qualify(i.Provider, i.ModelForRole(role), role)
	if role == compatibility.Transcription && i.DiarizationModel == "" {
		c.Behavior.Capabilities.FileDiarization = false
	}
	return c, err
}

var instanceIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidateInstance checks the instance ID, display name, provider, and model
// selection without inspecting the local installation. Use [ValidateInstances]
// to check the entire inventory for duplicate IDs and size limits.
func ValidateInstance(i Instance) error {
	if !instanceIDPattern.MatchString(i.ID) || windowsReservedID(i.ID) {
		return errors.New("choose a safe runtime instance ID of at most 64 characters")
	}
	if !utf8.ValidString(i.Name) || len(i.Name) > 80 || strings.TrimSpace(i.Name) == "" || strings.ContainsAny(i.Name, "\x00\r\n") {
		return errors.New("choose a runtime name of at most 80 UTF-8 bytes")
	}
	p, ok := providers[i.Provider]
	if !ok {
		return errors.New("choose a supported managed runtime provider")
	}
	if i.DiarizationModel != "" {
		if _, err := p.qualify(i.DiarizationModel, compatibility.Diarization); err != nil {
			return err
		}
		c, err := p.qualify(i.Model, compatibility.Transcription)
		if err != nil || !c.Behavior.Capabilities.FileDiarization {
			return errors.New("choose a transcription model that supports speaker labels")
		}
	}
	if i.SpeechModel != "" {
		if i.Provider != NeMoSpeechCPP {
			return errors.New("this runtime provider does not support a separate speech model")
		}
		if _, err := p.qualify(i.SpeechModel, compatibility.Speech); err != nil {
			return err
		}
	}
	if i.CleanupModel != "" {
		if i.Provider != LlamaCPP {
			return errors.New("this runtime provider does not support a separate cleanup model")
		}
		if _, err := p.qualify(i.CleanupModel, compatibility.PostProcessing); err != nil {
			return err
		}
		if _, err := p.qualify(i.Model, compatibility.PostProcessing); err == nil {
			return errors.New("the selected model already provides cleanup")
		}
	}
	if i.Provider == NeMoSpeechCPP {
		_, err := p.qualify(i.Model, compatibility.Transcription)
		return err
	}
	for _, model := range p.descriptor().Models {
		if model.ID == i.Model {
			return nil
		}
	}
	return errors.New("choose a qualified model for this runtime provider")
}
func windowsReservedID(id string) bool {
	switch id {
	case "con", "prn", "aux", "nul":
		return true
	}
	return len(id) == 4 && (strings.HasPrefix(id, "com") || strings.HasPrefix(id, "lpt")) && id[3] >= '1' && id[3] <= '9'
}

// ValidateInstances validates durable shape, not new-provider admission. Older
// inventories may contain copies; rejecting them here would prevent loading
// otherwise repairable settings. Manager reservations prohibit adding copies.
func ValidateInstances(instances []Instance) error {
	if len(instances) > MaxInstances {
		return errors.New("too many managed runtime instances")
	}
	seen := make(map[string]bool, len(instances))
	for _, i := range instances {
		if err := ValidateInstance(i); err != nil {
			return err
		}
		if seen[i.ID] {
			return errors.New("runtime instance IDs must be unique")
		}
		seen[i.ID] = true
	}
	return nil
}
func instanceDirectory(root, id string) string {
	if id == LegacyInstanceID {
		return filepath.Join(root, "managed-runtime")
	}
	return filepath.Join(root, "managed-runtimes", id)
}
