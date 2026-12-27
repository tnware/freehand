package managedruntime

import (
	"net/url"
	"path"
	"sort"
	"strings"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// ArtifactRequest describes a single required file. SHA256 is the lowercase
// hex digest and SizeBytes is exact. URL is empty for Magpie, including
// its codec and individually pinned tokenizer files. Filename is a hint, not a
// unique identifier. Prefer the digest for cache lookups.
//
// ManagerOptions.OpenArtifact must return a fresh stream or an error. The
// manager closes successful streams and verifies all bytes before use. The
// callback and its reads must honor cancellation and may run concurrently
// across instances. The host owns credentials, redirects and transport policy.
// The manager gives a runtime bundle one shared deadline of ten minutes times
// its archive count, including extraction and verification. A model gets 45
// minutes including its companions. The host may impose shorter limits.
type ArtifactRequest struct {
	// Filename is a name hint for the file.
	Filename string
	// URL is the default download address, or empty.
	URL string
	// SHA256 is the checksum in lowercase hex.
	SHA256 string
	// SizeBytes is the exact size.
	SizeBytes int64
}

// ModelAcquisitionMethod identifies the default source when OpenArtifact is nil.
type ModelAcquisitionMethod string

const (
	// FreehandHuggingFace means the library fetches a pinned Hugging Face file.
	FreehandHuggingFace ModelAcquisitionMethod = "freehand_hugging_face"
	// NeMoModelManager delegates acquisition to NeMo's model manager.
	NeMoModelManager ModelAcquisitionMethod = "nemo_model_manager"
)

// ModelSource discloses default acquisition ownership and the pins Freehand verifies.
// With NeMoModelManager, Repository is the model manager's logical repo identity and the
// pins originate in the release model index, not CLI list output. That index
// does not establish a Hugging Face publisher or direct download URL here;
// those optional fields are deliberately absent for delegated acquisition.
// Publisher for direct downloads is the hosting repository namespace, not an
// assertion about the model's original training author.
type ModelSource struct {
	// AcquisitionMethod says what downloads the file.
	AcquisitionMethod ModelAcquisitionMethod `json:"acquisitionMethod"`
	// MetadataOrigin says where the pinned details come from.
	MetadataOrigin string `json:"metadataOrigin"`
	// Publisher is the account that hosts the file, or empty.
	Publisher string `json:"publisher,omitempty"`
	// Repository is the repository that holds the file.
	Repository string `json:"repository"`
	// RepositoryURL is the repository's web page, or empty.
	RepositoryURL string `json:"repositoryURL,omitempty"`
	// Revision is the pinned version of the repository.
	Revision string `json:"revision"`
	// Filename is the file's name.
	Filename string `json:"filename"`
	// SHA256 is the file's checksum in lowercase hex.
	SHA256 string `json:"sha256"`
	// URL is the direct download address, or empty.
	URL string `json:"url,omitempty"`
	// Companions lists other files the model needs.
	Companions []*ModelSource `json:"companions,omitempty"`
}

func (s modelSpec) source(method ModelAcquisitionMethod) *ModelSource {
	source := &ModelSource{AcquisitionMethod: method, Repository: s.repo, Revision: s.revision, Filename: s.filename, SHA256: s.sha256}
	switch method {
	case FreehandHuggingFace:
		source.MetadataOrigin = "freehand_pinned_catalog"
		source.Publisher, _, _ = strings.Cut(s.repo, "/")
		source.RepositoryURL = "https://huggingface.co/" + s.repo
		source.URL = source.RepositoryURL + "/resolve/" + s.revision + "/" + s.filename
	case NeMoModelManager:
		source.MetadataOrigin = "nemo_release_model_index"
	default:
		return nil
	}
	return source
}

// RuntimeSource describes this build's pinned release, not the installed state
// or host availability. Artifact backend/host labels identify bundle members;
// e.g. llama.cpp CUDA requires both its server and CUDA dependency archives.
// Installation admission remains authoritative for available binary choices.
type RuntimeSource struct {
	// RepositoryURL is the engine's source repository.
	RepositoryURL string `json:"repositoryURL"`
	// ReleaseURL is the web page of the pinned release.
	ReleaseURL string `json:"releaseURL"`
	// Artifacts lists the pinned archives.
	Artifacts []RuntimeArtifact `json:"artifacts"`
}

// RuntimeArtifact identifies one pinned archive. A backend may require
// multiple archives for the same OS and architecture.
type RuntimeArtifact struct {
	// OS is the operating system, as in [runtime.GOOS].
	OS string `json:"os"`
	// Architecture is the processor type, as in [runtime.GOARCH].
	Architecture string `json:"architecture"`
	// Backend is "cpu", "cuda", "metal", or "vulkan".
	Backend string `json:"backend"`
	// Filename is the archive's name.
	Filename string `json:"filename"`
	// URL is the download address.
	URL string `json:"url"`
	// SHA256 is the archive's checksum in lowercase hex.
	SHA256 string `json:"sha256"`
	// SizeBytes is the archive's exact size.
	SizeBytes int64 `json:"sizeBytes"`
}

// Project only built-in acquisition recipes. No renderer URL, filesystem state,
// subprocess, network lookup, or independent frontend pin registry is involved.
func runtimeSource(provider ProviderID) *RuntimeSource {
	source := &RuntimeSource{Artifacts: []RuntimeArtifact{}}
	appendAsset := func(os, arch string, a artifact.Asset) bool {
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return false
		}
		repo, release, ok := strings.Cut(u.Path, "/releases/download/")
		tag, filename, hasFile := strings.Cut(release, "/")
		if !ok || !hasFile || tag == "" || filename == "" || strings.Count(repo, "/") != 2 {
			return false
		}
		repositoryURL := "https://github.com" + repo
		releaseURL := repositoryURL + "/releases/tag/" + tag
		if source.RepositoryURL != "" && (source.RepositoryURL != repositoryURL || source.ReleaseURL != releaseURL) {
			return false
		}
		source.RepositoryURL, source.ReleaseURL = repositoryURL, releaseURL
		source.Artifacts = append(source.Artifacts, RuntimeArtifact{OS: os, Architecture: arch, Backend: a.Backend, Filename: path.Base(u.Path), URL: a.URL, SHA256: a.SHA256, SizeBytes: a.Size})
		return true
	}
	for key, recipe := range platformRecipes {
		if key.provider != provider {
			continue
		}
		for _, a := range recipe.Archives {
			if !appendAsset(key.os, key.arch, a) {
				return nil
			}
		}
	}
	if len(source.Artifacts) == 0 {
		return nil
	}
	sort.Slice(source.Artifacts, func(i, j int) bool {
		a, b := source.Artifacts[i], source.Artifacts[j]
		return a.OS+"/"+a.Architecture+"/"+a.Backend+"/"+a.Filename < b.OS+"/"+b.Architecture+"/"+b.Backend+"/"+b.Filename
	})
	return source
}
