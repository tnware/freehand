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
	{LlamaCPP, "darwin", "arm64", "cpu"}:          llamaRecipe(llamaVersion, "cpu", "macos-arm64.tar.gz", "2aabc6be47f7287c30c734c6af2118a765b8e1db17bde84af3a34c134561d84b", 17281988),
	{LlamaCPP, "darwin", "arm64", "metal"}:        llamaRecipe(llamaVersion, "metal", "macos-arm64.tar.gz", "2aabc6be47f7287c30c734c6af2118a765b8e1db17bde84af3a34c134561d84b", 17281988),
	{LlamaCPP, "darwin", "amd64", "cpu"}:          llamaRecipe(llamaVersion, "cpu", "macos-x64.tar.gz", "bae9cd399cb4d676a85c736edbc7c0ef4e186a5be615efd0b8d17bdaaff04b86", 12864698),
	{LlamaCPP, "windows", "amd64", "cpu"}:         llamaRecipe(llamaVersion, "cpu", "win-cpu-x64.zip", "5d91f747a77f5418ba825ec7f6b7a51c31fdbada720a51ad6ba3c3982525fbef", 25741203),
	{LlamaCPP, "windows", "amd64", "cuda"}:        llamaRecipe(llamaVersion, "cuda", "win-cuda-12.4-x64.zip", "eeb76673d161f9711eccc069628d922ed2e21447f9204908a8b51c48bf07207b", 377856069),
	{LlamaCPP, "windows", "amd64", "vulkan"}:      llamaRecipe(llamaVersion, "vulkan", "win-vulkan-x64.zip", "71436f810fce3195ce5f90603184cc14da31f5401c60d1624ef8c723ff74a0cd", 39010051),
	{WhisperCPP, "windows", "amd64", "cpu"}:       whisperRecipe(whisperVersion, "cpu", "whisper-bin-x64.zip", "ecca07b277d943e9b9f4712856a144b857271a6b333104e511e1988e80db582b", 9168428),
	{WhisperCPP, "windows", "amd64", "cuda"}:      whisperRecipe(whisperVersion, "cuda", "whisper-bin-win-cuda-12.4.0-x64.zip", "34f872ce724ca1ff0a4afca481853e5ee74250f8cb22153e499f953562846039", 735571214),
}

func recipeFor(provider ProviderID, os, arch, backend string) (platformRecipe, bool) {
	r, ok := platformRecipes[platformRecipeKey{provider, os, arch, backend}]
	return r, ok
}

func hostBackends(provider ProviderID) []string {
	return installableBackends(provider, runtime.GOOS, runtime.GOARCH)
}

// NeMo's Apple Silicon CPU recipe remains readable solely for existing
// installations and must not be offered for a fresh one.
func installableBackends(provider ProviderID, os, arch string) []string {
	if provider == NeMoSpeechCPP && os == "darwin" && arch == "arm64" {
		return []string{"metal"}
	}
	backends := []string{}
	for _, backend := range []string{"cpu", "cuda", "metal", "vulkan"} {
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
