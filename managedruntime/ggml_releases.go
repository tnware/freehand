package managedruntime

import (
	"strings"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

const (
	// Later llama.cpp releases have no Intel Mac build.
	llamaVersion         = "b13171"
	previousLlamaVersion = "b10809"
	// whisper.cpp publishes v1.9.6 binaries under this tag. It is the commit
	// before the version number changed.
	whisperVersion         = "b5907"
	previousWhisperVersion = "v1.8.3"
)

// Both upstreams build with CUDA 12.4.
const (
	ggmlMinDriver     = 551.78
	ggmlMinCapability = 5.0
)

func llamaRecipe(version, backend, asset, sha256 string, size int64) platformRecipe {
	const releases = "https://github.com/ggml-org/llama.cpp/releases/download/"
	release := func(name, sha256 string, size int64) artifact.Asset {
		return artifact.Asset{Backend: backend, URL: releases + version + "/" + name, SHA256: sha256, Size: size}
	}
	r := platformRecipe{version: version, Bundle: artifact.Bundle{
		Executable: "llama-server.exe",
		Archives:   []artifact.Asset{release("llama-"+version+"-bin-"+asset, sha256, size)},
	}}
	if strings.HasPrefix(asset, "macos") {
		r.Executable = "llama-" + version + "/llama-server"
	}
	if backend == "cuda" {
		r.minDriver, r.minCapability = ggmlMinDriver, ggmlMinCapability
		r.Required = []string{"ggml-cuda.dll", "cudart64_12.dll", "cublas64_12.dll", "cublasLt64_12.dll"}
		// NVIDIA's libraries are the same file in every release so far.
		r.Archives = append(r.Archives, release("cudart-llama-bin-win-cuda-12.4-x64.zip", "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6", 391443627))
	}
	return r
}

func whisperRecipe(version, backend, asset, sha256 string, size int64) platformRecipe {
	const releases = "https://github.com/ggml-org/whisper.cpp/releases/download/"
	r := platformRecipe{version: version, Bundle: artifact.Bundle{
		Executable: "Release/whisper-server.exe",
		Archives:   []artifact.Asset{{Backend: backend, URL: releases + version + "/" + asset, SHA256: sha256, Size: size}},
	}}
	if backend == "cuda" {
		r.minDriver, r.minCapability = ggmlMinDriver, ggmlMinCapability
		r.Required = []string{"Release/ggml-cuda.dll", "Release/cudart64_12.dll", "Release/cublas64_12.dll", "Release/cublasLt64_12.dll"}
	}
	return r
}

// ggmlInstallation is a verified runtime on disk.
type ggmlInstallation struct {
	backend, version, executable string
}

// installedRelease picks the release the files claim to be. It proves nothing:
// callers verify against the chosen pins.
func (a *ggmlAdapter) installedRelease(backend string) (string, artifact.Bundle, error) {
	if recipe, ok := previousInstallation(a.recipe.id, a.root, backend); ok {
		return recipe.version, recipe.Bundle, nil
	}
	bundle, err := a.recipe.bundle(backend)
	return a.recipe.version, bundle, err
}

// installedVersion names the release on disk for status, without verifying it.
func (a *ggmlAdapter) installedVersion(backend string) string {
	version, _, err := a.installedRelease(backend)
	if err != nil {
		return ""
	}
	return version
}
