package managedruntime

import (
	"runtime"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// platformRecipe is acquisition/host policy, separate from provider/model
// behavior. Each host supplies its executable layout and accelerator policy.
type platformRecipe struct {
	// Derived compatibility access for existing adapter fixtures/consumers.
	// Never initialize pins here: recipeFor remains the sole pin registry.
	release artifact.Asset
	cuda    artifact.Bundle
	version string
	artifact.Bundle
	minDriver, minCapability float64
}
type platformRecipeKey struct {
	provider          ProviderID
	os, arch, backend string
}

var platformRecipes = map[platformRecipeKey]platformRecipe{
	{NeMoSpeechCPP, "windows", "amd64", "cpu"}:    nemoRecipe("cpu", "windows-x86_64-cpu", "4b63d229e79ac286db87f9363e319eba04054011c8b6b03db7efbfcaf2634918", 7921002),
	{NeMoSpeechCPP, "windows", "amd64", "cuda"}:   nemoRecipe("cuda", "windows-x86_64-cuda", "9f0bea4b64151d06b6205794abd1b57892a1ec1e2faefabc65e712c109bbcf8a", 544367460),
	{NeMoSpeechCPP, "windows", "amd64", "vulkan"}: nemoRecipe("vulkan", "windows-x86_64-vulkan", "b235e28dfb9b004e5211c7cdcc666497b7cdfe33f80d301e2a008917e0351ec0", 21832854),
	{NeMoSpeechCPP, "darwin", "arm64", "cpu"}:     nemoRecipe("cpu", "macos-aarch64-cpu", "84ba541819788123f6950afa125d37c878c1ddb2e31b533aea66e2e045eb7934", 6182401),
	{NeMoSpeechCPP, "darwin", "arm64", "metal"}:   nemoRecipe("metal", "macos-aarch64-metal", "0062fde374788ef9dd723154d8f07c4e208520678e8273adaf562d4682887a09", 7201714),
	{NeMoSpeechCPP, "darwin", "amd64", "cpu"}:     nemoRecipe("cpu", "macos-x86_64-cpu", "5aec456bb39b9cc8a9d3ccd1d7af18bda4682b97446f19ff355281391c582859", 7080771),
	{LlamaCPP, "darwin", "arm64", "cpu"}: {version: "b10809", Executable: "llama-b10809/llama-server", Archives: []artifact.Asset{
		{Backend: "cpu", URL: "https://github.com/ggml-org/llama.cpp/releases/download/b10809/llama-b10809-bin-macos-arm64.tar.gz", SHA256: "7d692df9e1e386e62f1c12b843903218041e6cd74c9415aa39a7ed3176f9eaa2", Size: 11123196},
	}},
	{LlamaCPP, "darwin", "arm64", "metal"}: {version: "b10809", Executable: "llama-b10809/llama-server", Archives: []artifact.Asset{
		{Backend: "metal", URL: "https://github.com/ggml-org/llama.cpp/releases/download/b10809/llama-b10809-bin-macos-arm64.tar.gz", SHA256: "7d692df9e1e386e62f1c12b843903218041e6cd74c9415aa39a7ed3176f9eaa2", Size: 11123196},
	}},
	{LlamaCPP, "darwin", "amd64", "cpu"}: {version: "b10809", Executable: "llama-b10809/llama-server", Archives: []artifact.Asset{
		{Backend: "cpu", URL: "https://github.com/ggml-org/llama.cpp/releases/download/b10809/llama-b10809-bin-macos-x64.tar.gz", SHA256: "13b34aa8a5d87341a21065a83f54a8167e1aaa6fe0d66065de01632a1ed64be6", Size: 11175330},
	}},
	{LlamaCPP, "windows", "amd64", "cpu"}: {version: "b10809", Executable: "llama-server.exe", Archives: []artifact.Asset{
		{Backend: "cpu", URL: "https://github.com/ggml-org/llama.cpp/releases/download/b10809/llama-b10809-bin-win-cpu-x64.zip", SHA256: "9df3158ed228a641a4b127942d7f459f24c9e13f04682659d05c00c80099b6b5", Size: 18407457},
	}},
	{LlamaCPP, "windows", "amd64", "cuda"}: {version: "b10809", minDriver: 551.78, minCapability: 5.0, Executable: "llama-server.exe", Required: []string{"ggml-cuda.dll", "cudart64_12.dll", "cublas64_12.dll", "cublasLt64_12.dll"}, Archives: []artifact.Asset{
		{Backend: "cuda", URL: "https://github.com/ggml-org/llama.cpp/releases/download/b10809/llama-b10809-bin-win-cuda-12.4-x64.zip", SHA256: "c77bfcd9ed8d91e8721a2d6a290b907fddd4fa5412a47b21c6fa1709116b85f9", Size: 253938543},
		{Backend: "cuda", URL: "https://github.com/ggml-org/llama.cpp/releases/download/b10809/cudart-llama-bin-win-cuda-12.4-x64.zip", SHA256: "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6", Size: 391443627},
	}},
	{WhisperCPP, "windows", "amd64", "cpu"}: {version: "v1.8.3", Executable: "Release/whisper-server.exe", Archives: []artifact.Asset{
		{Backend: "cpu", URL: "https://github.com/ggml-org/whisper.cpp/releases/download/v1.8.3/whisper-bin-x64.zip", SHA256: "d824b1e37599f882b396e73f1ee0bfd5d0529f700314c48311dcbd00b803321d", Size: 3968674},
	}},
	{WhisperCPP, "windows", "amd64", "cuda"}: {version: "v1.8.3", minDriver: 551.78, minCapability: 5.0, Executable: "Release/whisper-server.exe", Required: []string{"Release/ggml-cuda.dll", "Release/cudart64_12.dll", "Release/cublas64_12.dll", "Release/cublasLt64_12.dll"}, Archives: []artifact.Asset{
		{Backend: "cuda", URL: "https://github.com/ggml-org/whisper.cpp/releases/download/v1.8.3/whisper-cublas-12.4.0-bin-x64.zip", SHA256: "c12a563333d3c3707be70754dc0e87c1cb58aa6333a87055bbcf9b524488dfb0", Size: 459854042},
	}},
}

func recipeFor(provider ProviderID, os, arch, backend string) (platformRecipe, bool) {
	r, ok := platformRecipes[platformRecipeKey{provider, os, arch, backend}]
	return r, ok
}

func hostBackends(provider ProviderID) []string {
	return installableBackends(provider, runtime.GOOS, runtime.GOARCH)
}

// NeMo selects automatically. Some pinned recipes remain readable solely for
// existing installations and must not be offered for a fresh installation.
func installableBackends(provider ProviderID, os, arch string) []string {
	if provider == NeMoSpeechCPP && os == "darwin" && arch == "arm64" {
		return []string{"metal"}
	}
	backends := []string{}
	for _, backend := range []string{"cpu", "cuda", "metal"} {
		if _, ok := recipeFor(provider, os, arch, backend); ok {
			backends = append(backends, backend)
		}
	}
	return backends
}

// Compatibility projection for existing provider consumers; pins live only in
// the table above. Admission still resolves the actual host against the table.
func hostCPURecipe(provider ProviderID) platformRecipe {
	r, ok := recipeFor(provider, runtime.GOOS, runtime.GOARCH, "cpu")
	if !ok {
		// Retain metadata for unavailable providers; admission still resolves
		// the actual host and cannot install this fallback recipe.
		r, _ = recipeFor(provider, "windows", "amd64", "cpu")
	}
	r.release = r.Archives[0]
	cuda, _ := recipeFor(provider, "windows", "amd64", "cuda")
	r.cuda = cuda.Bundle
	return r
}
