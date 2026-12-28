package managedruntime

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strconv"
)

// ProviderRequest admits only provider identity, never paths or launch flags.
type ProviderRequest struct {
	// Provider selects the engine.
	Provider ProviderID `json:"provider"`
}

// BinaryOption describes one backend. Supported means a recipe exists for
// the platform. Available also accounts for host requirements such as the
// OS version or GPU driver.
type BinaryOption struct {
	// Backend is "cpu", "cuda", "metal", or "vulkan".
	Backend string `json:"backend"`
	// Supported means a build exists for this platform.
	Supported bool `json:"supported"`
	// Available means this computer can run that build.
	Available bool `json:"available"`
	// Reason explains the choice in display text.
	Reason string `json:"reason"`
}

// BinaryOptions summarizes the binary choices for this host. Check Supported
// before using RecommendedBackend. Installation checks availability again.
type BinaryOptions struct {
	// Provider is the engine these choices are for.
	Provider ProviderID `json:"provider"`
	// OS is this computer's operating system, as in [runtime.GOOS].
	OS string `json:"os"`
	// Architecture is this computer's processor type, as in [runtime.GOARCH].
	Architecture string `json:"architecture"`
	// Supported means at least one option is available.
	Supported bool `json:"supported"`
	// RecommendedBackend is the suggested option.
	RecommendedBackend string `json:"recommendedBackend"`
	// Reason explains the recommendation, or why there is none.
	Reason string `json:"reason"`
	// Options lists every option, including unavailable ones.
	Options []BinaryOption `json:"options"`
}

type gpuMetadata struct {
	vendor  string
	ordinal int
	output  string
	known   bool
}
type binaryHost struct {
	os, arch  string
	gpu       gpuMetadata
	graphics  []graphicsAdapter
	osVersion uint32
}

// KnownBackend reports whether a backend name is valid. Use [Manager.BinaryOptions]
// to check availability for a particular provider and host.
func KnownBackend(backend string) bool {
	switch backend {
	case "cpu", "cuda", "metal", "vulkan":
		return true
	}
	return false
}

func cudaAvailable(r platformRecipe, g gpuMetadata) bool {
	return g.known && g.vendor == "nvidia" && g.ordinal == 0 && cudaMetadataSupported(g.output, r.minDriver, r.minCapability)
}

func (h binaryHost) option(provider ProviderID, backend string) (option BinaryOption, recommended bool) {
	recipe, supported := recipeFor(provider, h.os, h.arch, backend)
	option = BinaryOption{Backend: backend, Supported: supported}
	switch {
	case !supported:
		option.Reason = "Not available for this computer."
	case !supportsOSVersion(provider, h.os, h.osVersion):
		option.Reason = "Needs macOS 13.3 or later."
	case backend == "cpu":
		option.Available = true
		option.Reason = "Runs on the processor. Works on any computer, but slower than a graphics card."
	case backend == "metal":
		option.Available, recommended = true, true
		option.Reason = "Uses the graphics built into Apple Silicon."
	case backend == "vulkan":
		option.Available, recommended = vulkanAvailable(h.graphics), vulkanRecommended(h.graphics)
		option.Reason = "Vulkan works with AMD, Intel and NVIDIA graphics."
		if !option.Available {
			option.Reason = "No graphics driver with Vulkan support was found."
		}
	default:
		option.Available = cudaAvailable(recipe, h.gpu)
		recommended = option.Available
		option.Reason = "Uses your NVIDIA graphics card."
		if !option.Available {
			option.Reason = "No supported NVIDIA graphics card and driver were found. CUDA needs driver " + strconv.FormatFloat(recipe.minDriver, 'f', 2, 64) + " or later."
		}
	}
	return option, recommended
}

// selectBinaryOptions lists the choices from the most compatible to the
// fastest. The last recommended one wins, except that CUDA beats Vulkan.
func selectBinaryOptions(provider ProviderID, host binaryHost) (BinaryOptions, error) {
	if _, ok := providers[provider]; !ok {
		return BinaryOptions{}, errors.New("choose a supported managed runtime provider")
	}
	result := BinaryOptions{Provider: provider, OS: host.os, Architecture: host.arch, Options: []BinaryOption{}}
	backends := []string{"cpu", "cuda"}
	if host.os == "darwin" {
		backends = []string{"cpu", "metal"}
	}
	if _, ok := recipeFor(provider, host.os, host.arch, "vulkan"); ok {
		backends = append(backends, "vulkan")
	}
	for _, backend := range backends {
		// NeMo's Apple Silicon CPU binary remains only for old installations.
		if provider == NeMoSpeechCPP && backend == "cpu" && !slices.Contains(installableBackends(provider, host.os, host.arch), "cpu") {
			if _, ok := recipeFor(provider, host.os, host.arch, "cpu"); ok {
				continue
			}
		}
		option, recommended := host.option(provider, backend)
		result.Options = append(result.Options, option)
		if !option.Available {
			continue
		}
		result.Supported = true
		if result.RecommendedBackend == "" || recommended && result.RecommendedBackend != "cuda" {
			result.RecommendedBackend, result.Reason = backend, option.Reason
		}
	}
	if !result.Supported {
		result.Reason = result.Options[0].Reason
	}
	return result, nil
}

// inspectBinaryHost reads driver metadata. It never runs a model.
func inspectBinaryHost(ctx context.Context, launch launchProcess, graphics func() []graphicsAdapter) binaryHost {
	host := binaryHost{os: runtime.GOOS, arch: runtime.GOARCH, osVersion: hostOSVersion()}
	if host.os == "windows" {
		host.gpu, host.graphics = probeGPU(ctx, launch), graphics()
	}
	return host
}

// BinaryOptions reports a provider's backend choices after
// [Manager.Initialize]. It may query GPU driver metadata. It never downloads
// files, runs a model, or changes the installation. Use [Manager.InstallBackend]
// to request a specific choice.
func (m *Manager) BinaryOptions(request ProviderRequest) (BinaryOptions, error) {
	if _, ok := providers[request.Provider]; !ok {
		return BinaryOptions{}, errors.New("choose a supported managed runtime provider")
	}
	m.mu.Lock()
	if m.closed || m.ctx == nil {
		m.mu.Unlock()
		return BinaryOptions{}, ErrNotReady
	}
	ctx := m.ctx
	m.mu.Unlock()
	host := inspectBinaryHost(ctx, launchOwned, hostGraphics)
	if err := ctx.Err(); err != nil {
		return BinaryOptions{}, ErrNotReady
	}
	return selectBinaryOptions(request.Provider, host)
}
