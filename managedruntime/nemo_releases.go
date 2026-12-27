package managedruntime

import (
	"os"
	"runtime"
	"strings"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

const (
	// nemoVersion is the pinned upstream runtime version, not the library version.
	nemoVersion = "0.4.0"
	// previousNeMoVersion stays usable until the user chooses to update.
	previousNeMoVersion = "0.1.0"
)

const nemoReleases = "https://github.com/NVIDIA/NeMo-Speech.cpp/releases/download/"

// Current archives hold everything inside a folder named after the archive.
func nemoRecipe(backend, platform, sha256 string, size int64) platformRecipe {
	name := "nemo-speech-" + nemoVersion + "-" + platform
	return newNeMoRecipe(nemoVersion, backend, name, name+"/", platform, sha256, size)
}

// v0.1.0 used the archive root on Windows and a fixed folder on macOS.
func previousNeMoRecipe(backend, platform, sha256 string, size int64) platformRecipe {
	folder := ""
	if strings.HasPrefix(platform, "macos") {
		folder = "nemo-speech/"
	}
	return newNeMoRecipe(previousNeMoVersion, backend, "nemo-speech-"+previousNeMoVersion+"-"+platform, folder, platform, sha256, size)
}

func newNeMoRecipe(version, backend, name, folder, platform, sha256 string, size int64) platformRecipe {
	executable, extension := "bin/nemo-speech", ".tar.gz"
	if strings.HasPrefix(platform, "windows") {
		executable, extension = "bin/nemo-speech.exe", ".zip"
	}
	asset := artifact.Asset{Backend: backend, URL: nemoReleases + "v" + version + "/" + name + extension, SHA256: sha256, Size: size}
	r := platformRecipe{version: version, Bundle: artifact.Bundle{Executable: folder + executable, Archives: []artifact.Asset{asset}}}
	if backend == "cuda" {
		// CUDA 13.
		r.minDriver, r.minCapability = 581, 7.5
	}
	return r
}

// nemoInstallation is a verified runtime on disk.
type nemoInstallation struct {
	backend, version, executable string
}

func (i nemoInstallation) outdated() bool { return i.version != nemoVersion }

// installedNeMoRecipe picks the release the files claim to be. It proves
// nothing: callers verify against the chosen pins.
func installedNeMoRecipe(root, backend string) (platformRecipe, bool) {
	if previous, ok := previousInstallation(NeMoSpeechCPP, root, backend); ok {
		return previous, true
	}
	return recipeFor(NeMoSpeechCPP, runtime.GOOS, runtime.GOARCH, backend)
}

// nemoModelRelease pins every file one version of a model needs.
type nemoModelRelease struct {
	modelSpec
	// Magpie only.
	tokenizer modelSpec
	members   []nemoTokenizerMember
	// The current runtime cannot load it.
	previousRuntimeOnly bool
}

func currentNeMoModel(id string) nemoModelRelease {
	release := nemoModelRelease{modelSpec: modelSpecs[id]}
	if id == "magpie-tts" {
		release.tokenizer, release.members = nemoTokenizerArchive, nemoTokenizerMembers
	}
	return release
}

// Models published with v0.1.0. Downloading the current file replaces them.
// Parakeet has not changed since.
var previousNeMoModels = map[string]nemoModelRelease{
	// Lacks the embedded tokenizer, so the runtime ignores custom vocabulary.
	"nemotron-3.5": {modelSpec: modelSpec{"nvidia/nemotron-3.5-asr-streaming-0.6b", "1c8deaecc64b91f034d73e08dd8b64625eb3395d", "nemotron-3.5-asr-streaming-0.6b.q8_0.gguf", "a5c435f294eea8f88ce68dd27b8c3bfea7f777cb2fbba04fcd30eaa555f429ae", 741548352}},
	// v0.4.0 rejects the v2602 checkpoint: "unsupported v2607
	// language_to_tokenizer_mapping".
	"magpie-tts": {
		previousRuntimeOnly: true,
		modelSpec:           modelSpec{"nvidia/magpie_tts_multilingual_357m", "452ef560f972c38d5fc16476259aac9456453547", "magpie_tts_multilingual_357m.v2602.f16.gguf", "901d299a8b1df016cf81cae0089a7a7c15627b9633d033357e15a47d9a219a75", 448604832},
		tokenizer:           modelSpec{"nvidia/magpie_tts_multilingual_357m", "452ef560f972c38d5fc16476259aac9456453547", "magpie_tts_multilingual_357m.nemo", "2b930b399933dd384b17ec16a5f1ebf921e2017b760c4fd608c11077a68793fc", 33554432},
		members: []nemoTokenizerMember{
			{"05adc40366e149b69319acd4b28a4919_pt_br_prondict-v1.0.dict", "6492abc404db16bbad83dd9d7f9a60eb617699f0a3ff54b3be6184e14507b745", 3580284},
			{"339da71c54b046f98cbcf38ef6d4ff67_hindi_phoneme_merged_phoneme_dict.dict", "978a7aa5a0e3334b13c19015cc61f3ff1b96ce6ac7a31c482e5c22a61f19586c", 7320312},
			{"41913ebaa70342058574da74293b7630_magpie_tts_multilingual_357m.nemo.speakers.json", "36cdcf01ebc0afb506660ac71f2d0a211236374ad5c872d7d8d985a3f9f6ccaf", 68},
			{"61d57a4ccb064d1e8e3d9f871c571932_heteronyms-052722", "b701909aedf753172eff223950f8859cd4b9b4c80199cf0a6e9ac4a307c8f8ec", 1606},
			{"74b3e832fe914a569fcd42b51d06b2f1_ipa_dict_nv23.05.txt", "252e8eaf60dfd891520759913dc8534393eebfa8d57192365f76f9229f294e9e", 5419},
			{"7dbc31751f224f2486090d59dc95b9f7_es_ES_nv230301.dict", "94c9a25bb359f733cd863c887d0112e7ae19a744b0333ef64b6a88e576428669", 2230910},
			{"c5e4ec2af5a14ce294f4b9edcc936535_de_nv230119.heteronym", "771cc585a574fd35bd14f4ce6108edf1e0e512a8dbc810db7de4c1165ba9d0ef", 44566},
			{"cf01ab5c48c84f3282ef7888263361e5_de_nv230119.dict", "5c7bbf3346ebd6dc57769b5cc805124215cb1bcc3b8174c4254e9e928c5d6094", 4313907},
			{"dc7d60d6b15a4651b21c9ca2932b62c6_ipa_cmudict-0.7b_nv23.01.txt", "dd0927fffc89e8539ea0a26ccbc164a908f4b3de9613d924c90afa5300e00f72", 3093097},
			{"model_config.yaml", "fda01948a40a04316b26553b53546cbd2103952b8d0e2813176ea33852bb96a2", 7496},
		},
	},
}

// removePreviousNeMoModel reclaims the superseded files. The shared codec stays.
func removePreviousNeMoModel(root, id string) error {
	previous, ok := previousNeMoModels[id]
	if !ok || previous.revision == modelSpecs[id].revision {
		return nil
	}
	return os.RemoveAll(previous.directory(root))
}

// removeUnusableNeMoModels frees files that stopped working with the runtime
// update that just finished.
func removeUnusableNeMoModels(root string) error {
	for id, previous := range previousNeMoModels {
		if previous.previousRuntimeOnly {
			if err := removePreviousNeMoModel(root, id); err != nil {
				return err
			}
		}
	}
	return nil
}
