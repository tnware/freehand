package managedruntime

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

func (g ggmlProvider) bundle(backend string) (artifact.Bundle, error) {
	if r, ok := recipeFor(g.id, runtime.GOOS, runtime.GOARCH, backend); ok {
		// Existing consumers project these fields from the registry; retain
		// fixture overrides without maintaining a second set of release pins.
		if backend == "cpu" {
			r.Archives = []artifact.Asset{g.release}
			r.Executable = g.Executable
		} else if backend == "cuda" {
			r.Bundle = g.cuda
		}
		return r.Bundle, nil
	}
	return artifact.Bundle{}, errors.New("Choose a binary supported on this operating system and architecture.")
}

// arguments launches the first model alone, or every model behind one port.
func (g ggmlProvider) arguments(ids []string, root string, port int, backend string) ([]string, error) {
	listen := []string{"--host", "127.0.0.1", "--port", strconv.Itoa(port)}
	if g.id == LlamaCPP {
		if len(ids) > 1 {
			return append(append([]string{"--models-preset", llamaPresetPath(root), "--models-max", strconv.Itoa(len(ids))}, listen...), llamaArguments(backend)...), nil
		}
		args := []string{"-m", g.specs[ids[0]].path(root)}
		if m, ok := g.speech[ids[0]]; ok {
			args = append(args, "--mmproj", m.encoder.path(root))
		}
		args = append(args, listen...)
		args = append(args, "--alias", ids[0], "--ctx-size", strconv.Itoa(g.contextSize(ids[0])))
		return append(args, llamaArguments(backend)...), nil
	}
	if len(ids) != 1 {
		return nil, errors.New("This runtime loads one model at a time.")
	}
	args := append([]string{"-m", g.specs[ids[0]].path(root)}, listen...)
	if backend == "cpu" {
		args = append(args, "--no-gpu")
	}
	return append(args, "--no-flash-attn"), nil
}

var errCUDAUnavailable = errors.New("NVIDIA CUDA requires a compatible GPU and driver. Update the NVIDIA driver or choose CPU.")

// Metadata only: never instantiate a backend or load a model for admission.
// An uncertain probe fails closed rather than silently selecting CPU or GPU.
func cudaMetadataSupported(output string, minDriver, minCapability float64) bool {
	parts := strings.Split(strings.TrimSpace(output), ",")
	if len(parts) != 2 {
		return false
	}
	driver, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || math.IsNaN(driver) || math.IsInf(driver, 0) {
		return false
	}
	capability, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil || math.IsNaN(capability) || math.IsInf(capability, 0) {
		return false
	}
	return driver >= minDriver && capability >= minCapability
}

// admit rechecks the graphics card and driver that a GPU binary needs.
func (a *ggmlAdapter) admit(ctx context.Context, backend string) error {
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	switch backend {
	case "vulkan":
		if !vulkanAvailable(a.graphics()) {
			return errVulkanUnavailable
		}
		return nil
	case "cuda":
	default:
		return nil
	}
	recipe, ok := recipeFor(a.recipe.id, runtime.GOOS, runtime.GOARCH, "cuda")
	if !ok {
		return errCUDAUnavailable
	}
	gpu := probeGPU(ctx, a.launch)
	if err := ctx.Err(); err != nil {
		return err
	}
	if !cudaAvailable(recipe, gpu) {
		return errCUDAUnavailable
	}
	return nil
}

// Query the same default NVIDIA ordinal used by CUDA_VISIBLE_DEVICES=0 and
// CUDA0 at model launch. No PATH search, inherited overrides, or raw output DTO.
func probeGPU(ctx context.Context, launch launchProcess) gpuMetadata {
	unknown := gpuMetadata{}
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "nvidia-smi.exe")
	if runtime.GOOS != "windows" || !filepath.IsAbs(exe) {
		return unknown
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p, err := launch(probe, exe, []string{"--id=0", "--query-gpu=driver_version,compute_cap", "--format=csv,noheader,nounits"}, filepath.Dir(exe), ggmlEnvironment(os.Environ()))
	if err != nil {
		return unknown
	}
	if err := p.Wait(probe); err != nil {
		return unknown
	}
	overflow := p.StdoutOverflow()
	if overflow {
		return unknown
	}
	return gpuMetadata{vendor: "nvidia", ordinal: 0, output: string(p.Stdout()), known: true}
}
