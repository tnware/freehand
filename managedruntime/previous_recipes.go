package managedruntime

import (
	"path/filepath"
	"runtime"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// Existing installations only. New installations always use platformRecipes.
var previousRecipes = map[platformRecipeKey]platformRecipe{
	{NeMoSpeechCPP, "windows", "amd64", "cpu"}:    previousNeMoRecipe("cpu", "windows-x86_64-cpu", "5e4ea81046012edcd77fd8848de8eefb5a4ba38cc26f52eb544ab184695a75d6", 4730421),
	{NeMoSpeechCPP, "windows", "amd64", "cuda"}:   previousNeMoRecipe("cuda", "windows-x86_64-cuda", "ba024204e76ca2fa4eefa8787506c3c49e418147f627f60cf9206a582b60089c", 106044768),
	{NeMoSpeechCPP, "windows", "amd64", "vulkan"}: previousNeMoRecipe("vulkan", "windows-x86_64-vulkan", "b5e7b04a637da4eb25a60253e2db65774998e8dfb48c08b4db763009b82ac7ac", 21967184),
	{NeMoSpeechCPP, "darwin", "arm64", "cpu"}:     previousNeMoRecipe("cpu", "macos-aarch64-cpu", "971661d38d4bf97a63c528d13041a964316d25068d8df045e5b4839848092f25", 3299661),
	{NeMoSpeechCPP, "darwin", "arm64", "metal"}:   previousNeMoRecipe("metal", "macos-aarch64-metal", "f1dff4f9dd9c96214f8cb78b982812459132df8a4ad1a42409fd94de4a366244", 3465028),
	{NeMoSpeechCPP, "darwin", "amd64", "cpu"}:     previousNeMoRecipe("cpu", "macos-x86_64-cpu", "042a4612e07460fab6a39b5d862aa1e39d0ac3eaedfdb979f3f5fc12de510c20", 3618245),
	{LlamaCPP, "darwin", "arm64", "cpu"}:          llamaRecipe(previousLlamaVersion, "cpu", "macos-arm64.tar.gz", "7d692df9e1e386e62f1c12b843903218041e6cd74c9415aa39a7ed3176f9eaa2", 11123196),
	{LlamaCPP, "darwin", "arm64", "metal"}:        llamaRecipe(previousLlamaVersion, "metal", "macos-arm64.tar.gz", "7d692df9e1e386e62f1c12b843903218041e6cd74c9415aa39a7ed3176f9eaa2", 11123196),
	{LlamaCPP, "darwin", "amd64", "cpu"}:          llamaRecipe(previousLlamaVersion, "cpu", "macos-x64.tar.gz", "13b34aa8a5d87341a21065a83f54a8167e1aaa6fe0d66065de01632a1ed64be6", 11175330),
	{LlamaCPP, "windows", "amd64", "cpu"}:         llamaRecipe(previousLlamaVersion, "cpu", "win-cpu-x64.zip", "9df3158ed228a641a4b127942d7f459f24c9e13f04682659d05c00c80099b6b5", 18407457),
	{LlamaCPP, "windows", "amd64", "cuda"}:        llamaRecipe(previousLlamaVersion, "cuda", "win-cuda-12.4-x64.zip", "c77bfcd9ed8d91e8721a2d6a290b907fddd4fa5412a47b21c6fa1709116b85f9", 253938543),
	{WhisperCPP, "windows", "amd64", "cpu"}:       whisperRecipe(previousWhisperVersion, "cpu", "whisper-bin-x64.zip", "d824b1e37599f882b396e73f1ee0bfd5d0529f700314c48311dcbd00b803321d", 3968674),
	{WhisperCPP, "windows", "amd64", "cuda"}:      whisperRecipe(previousWhisperVersion, "cuda", "whisper-cublas-12.4.0-bin-x64.zip", "c12a563333d3c3707be70754dc0e87c1cb58aa6333a87055bbcf9b524488dfb0", 459854042),
}

// previousInstallation reports the older release that the files claim to be,
// using the recorded checksums or the size of a kept archive.
func previousInstallation(provider ProviderID, root, backend string) (platformRecipe, bool) {
	recipe, ok := previousRecipes[platformRecipeKey{provider, runtime.GOOS, runtime.GOARCH, backend}]
	return recipe, ok && artifact.Resembles(filepath.Join(root, "runtime"), recipe.Bundle)
}
