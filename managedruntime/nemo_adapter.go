package managedruntime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
	"go.tnw.sh/freehand/managedruntime/internal/process"
)

type nemoAdapter struct {
	root          string
	source        artifact.Source
	launch        launchProcess
	listenerOwner func(int, int) (bool, error)
	modelClient   func() *http.Client
	graphics      func() []graphicsAdapter
}

func newAdapter(root string) *nemoAdapter {
	return &nemoAdapter{root: root, launch: launchOwned, listenerOwner: process.OwnsListener, modelClient: modelClient, graphics: hostGraphics}
}

// NeMo's parser accepts arbitrary NEMO_SPEECH_* configuration, including
// model paths, API keys and download origins. Never inherit that configuration.
func childEnvironment(root string, inherited []string) []string {
	if runtime.GOOS == "darwin" {
		// NeMo invokes system curl for explicit model acquisition. Do not inherit
		// shell PATH, DYLD injection, proxy/auth, or model-manager configuration.
		return append(ggmlEnvironment(inherited), "PATH=/usr/bin:/bin", "NEMO_SPEECH_MODEL_DIR="+filepath.Join(root, "models"))
	}
	env := make([]string, 0, len(inherited)+1)
	for _, v := range inherited {
		key, _, _ := strings.Cut(v, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "NEMO_") || strings.HasPrefix(key, "HF_") || strings.HasPrefix(key, "HUGGING_FACE_") {
			continue
		}
		env = append(env, v)
	}
	return append(env, "NEMO_SPEECH_MODEL_DIR="+filepath.Join(nemoPath(root), "models"))
}
func (a *nemoAdapter) commandProgress(ctx context.Context, runtime nemoInstallation, sample func(), args ...string) ([]byte, error) {
	p, err := a.launch(ctx, runtime.executable, args, filepath.Join(a.root, "runtime"), childEnvironment(a.root, os.Environ()))
	if err != nil {
		return nil, err
	}
	if sample != nil {
		tick := time.NewTicker(acquisitionInterval)
		defer tick.Stop()
		sample()
	waitProgress:
		for {
			select {
			case <-ctx.Done():
				break waitProgress
			case <-p.Done():
				break waitProgress
			case <-tick.C:
				sample()
			}
		}
	}
	if err = p.Wait(ctx); err != nil {
		// Job cancellation can race the child's exit notification. Its OS exit
		// error is not an acquisition failure when our cancellation caused it.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	overflow := p.StdoutOverflow()
	if overflow {
		return nil, errors.New("runtime metadata exceeded its limit")
	}
	return p.Stdout(), nil
}

func (a *nemoAdapter) recheck() error { return artifact.Forget(a.root) }

// installation verifies the runtime on disk against the release it came from.
func (a *nemoAdapter) installation(ctx context.Context) (nemoInstallation, error) {
	if err := artifact.Recover(a.root); err != nil {
		return nemoInstallation{}, err
	}
	base := filepath.Join(a.root, "runtime")
	marker, err := os.ReadFile(filepath.Join(base, ".backend"))
	if err != nil {
		return nemoInstallation{}, err
	}
	recipe, ok := installedNeMoRecipe(a.root, string(marker))
	if !ok {
		return nemoInstallation{}, artifact.ErrIntegrity
	}
	if err = artifact.Verify(ctx, base, recipe.Bundle); err != nil {
		return nemoInstallation{}, err
	}
	return nemoInstallation{backend: string(marker), version: recipe.version, executable: filepath.Join(base, filepath.FromSlash(recipe.Executable))}, nil
}

// installedVersion names the release on disk for status, without verifying it.
func (a *nemoAdapter) installedVersion(backend string) string {
	recipe, ok := installedNeMoRecipe(a.root, backend)
	if !ok {
		return ""
	}
	return recipe.version
}
func (a *nemoAdapter) Inspect(ctx context.Context) (string, []Model, error) {
	if err := a.clearDownloadDiagnostics(); err != nil {
		return "", nil, err
	}
	installed, err := a.installation(ctx)
	if err != nil {
		return "", nil, err
	}
	models := (nemoProvider{}).descriptor().Models
	for i := range models {
		release, err := installed.installedModel(ctx, a.root, models[i].ID)
		models[i].Installed = err == nil
		models[i].UpdateAvailable = err == nil && release.revision != nemoByID[models[i].ID].revision
		models[i].RequiresUpdate = installed.outdated()
		if ctx.Err() != nil {
			return installed.backend, nil, ctx.Err()
		}
	}
	return installed.backend, models, nil
}
func releaseClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Minute, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 15 * time.Second}).DialContext, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second}, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		host := req.URL.Hostname()
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" || (host != "github.com" && host != "release-assets.githubusercontent.com" && host != "objects.githubusercontent.com") {
			return errors.New("runtime download redirected outside the official release host")
		}
		return nil
	}}
}

func (a *nemoAdapter) options(ctx context.Context) (BinaryOptions, error) {
	return selectBinaryOptions(NeMoSpeechCPP, inspectBinaryHost(ctx, a.launch, a.graphics))
}

// Install adds the pinned runtime, or replaces an older or damaged one. The old
// files stay in place until the new ones verify. Models that still work are kept.
// It picks the recommended backend unless an update can keep the chosen one.
func (a *nemoAdapter) Install(ctx context.Context, progress func(float64)) (string, error) {
	backend := ""
	if marker, err := os.ReadFile(filepath.Join(a.root, "runtime", ".backend")); err == nil {
		options, err := a.options(ctx)
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(options.Options, func(o BinaryOption) bool { return o.Backend == string(marker) && o.Available }) {
			backend = string(marker)
		}
	}
	return a.InstallBackend(ctx, backend, progress)
}

// InstallBackend uses the recommended backend when backend is empty.
func (a *nemoAdapter) InstallBackend(ctx context.Context, backend string, progress func(float64)) (string, error) {
	if !(nemoProvider{}).descriptor().Supported {
		return "", ErrUnsupported
	}
	if err := artifact.CheckRoot(a.root); err != nil {
		return "", err
	}
	if err := os.MkdirAll(a.root, 0700); err != nil {
		return "", err
	}
	installed, err := a.installation(ctx)
	if err == nil && !installed.outdated() && (backend == "" || backend == installed.backend) {
		return installed.backend, nil
	}
	if err != nil && !os.IsNotExist(err) && !errors.Is(err, artifact.ErrIntegrity) {
		return "", err
	}
	options, err := a.options(ctx)
	if err != nil {
		return "", err
	}
	if backend == "" {
		backend = options.RecommendedBackend
	} else if !slices.ContainsFunc(options.Options, func(o BinaryOption) bool { return o.Backend == backend && o.Available }) {
		switch backend {
		case "cuda":
			return "", errCUDAUnavailable
		case "vulkan":
			return "", errVulkanUnavailable
		}
		return "", ErrUnsupported
	}
	recipe, ok := recipeFor(NeMoSpeechCPP, runtime.GOOS, runtime.GOARCH, backend)
	if !ok {
		return "", ErrUnsupported
	}
	if err := installBundle(ctx, a.root, recipe.Bundle, a.source, progress); err != nil {
		return "", err
	}
	// The update already succeeded. Leftovers are harmless and Pull retries.
	_ = removeUnusableNeMoModels(a.root)
	return backend, nil
}
func (a *nemoAdapter) Pull(ctx context.Context, id string, progress func(AcquisitionProgress)) error {
	report := acquisitionReporter{emit: progress}
	report.update(AcquisitionProgress{Phase: "preparing"})
	if _, ok := nemoByID[id]; !ok {
		return errors.New("choose a supported managed speech model")
	}
	if err := a.clearDownloadDiagnostics(); err != nil {
		return err
	}
	installed, err := a.installation(ctx)
	if err != nil {
		return err
	}
	// Current models are only qualified with the current runtime.
	if installed.outdated() {
		return ErrUpdateRequired
	}
	release := currentNeMoModel(id)
	if release.verify(ctx, a.root) != nil {
		if err := a.acquire(ctx, installed, release, &report); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return removePreviousNeMoModel(a.root, id)
}

func (a *nemoAdapter) acquire(ctx context.Context, installed nemoInstallation, release nemoModelRelease, report *acquisitionReporter) error {
	// An interrupted host transfer can be retried with either source.
	if len(release.members) != 0 {
		if err := clearTokenizerStages(release.tokenizerDirectory(a.root)); err != nil {
			return err
		}
	}
	bounded, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	if a.source != nil {
		return release.acquireFiles(bounded, a.root, a.source, report)
	}
	if release.method == FreehandHuggingFace {
		client := a.modelClient()
		defer client.CloseIdleConnections()
		return acquireModel(bounded, a.root, []modelSpec{release.modelSpec}, artifact.HTTPSource(client), report.emit)
	}
	_, pullErr := a.commandProgress(bounded, installed, func() {
		report.update(release.acquiredBytes(a.root))
	}, "--json", "model", "pull", release.repo)
	if err := a.clearDownloadDiagnostics(); err != nil {
		return err
	}
	if pullErr != nil {
		return pullErr
	}
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	measured := release.acquiredBytes(a.root)
	measured.Phase = "verifying"
	report.update(measured)
	return release.verify(ctx, a.root)
}
func (a *nemoAdapter) RemoveModel(ctx context.Context, id string) error {
	spec, ok := nemoByID[id]
	if !ok {
		return errors.New("choose a supported managed speech model")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	// The model manager has no remove command. Delete only pinned revisions.
	if err := removePreviousNeMoModel(a.root, id); err != nil {
		return err
	}
	if err := os.RemoveAll(spec.directory(a.root)); err != nil {
		return err
	}
	if len(spec.members) != 0 {
		// This qualified codec belongs exclusively to the selected TTS bundle.
		return os.RemoveAll(spec.codec.directory(a.root))
	}
	return nil
}
func (a *nemoAdapter) Remove(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	return os.RemoveAll(a.root)
}
func loopbackClient() *http.Client {
	return &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func metadataJSON(ctx context.Context, client *http.Client, url string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("runtime is not ready")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10+1))
	if err != nil {
		return err
	}
	if len(b) > 64<<10 {
		return errors.New("runtime metadata exceeded its limit")
	}
	return json.Unmarshal(b, target)
}
func (a *nemoAdapter) waitReady(ctx context.Context, p processHandle, base string, port int) (string, error) {
	model, _, err := a.waitReadyModels(ctx, p, base, port, false, false)
	return model, err
}

func (a *nemoAdapter) waitReadyModels(ctx context.Context, p processHandle, base string, port int, speech, diarization bool) (string, string, error) {
	client := loopbackClient()
	defer client.CloseIdleConnections()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-p.Done():
			return "", "", errors.New("managed speech exited before becoming ready")
		default:
		}
		var ready struct{ Ready bool }
		if metadataJSON(ctx, client, base+"/ready", &ready) == nil && ready.Ready {
			owner, err := a.listenerOwner(port, p.PID())
			if err != nil {
				return "", "", err
			}
			if owner {
				var inventory struct {
					Data []nemoLoadedModel
				}
				if err = metadataJSON(ctx, client, base+"/v1/models", &inventory); err == nil {
					// Each configured engine was given exact verified local inputs.
					// Requests must repeat the identity the server reports.
					model, speechModel, err := nemoModelIdentities(inventory.Data, speech, diarization)
					if err != nil {
						return "", "", err
					}
					owner, err = a.listenerOwner(port, p.PID())
					if err != nil {
						return "", "", err
					}
					if owner {
						select {
						case <-p.Done():
							return "", "", errors.New("managed speech stopped during readiness")
						case <-ctx.Done():
							return "", "", ctx.Err()
						default:
							return model, speechModel, nil
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-p.Done():
			return "", "", errors.New("managed speech exited before becoming ready")
		case <-tick.C:
		}
	}
}
func (a *nemoAdapter) Start(ctx context.Context, id string) (processHandle, runtimeEndpoint, error) {
	return a.startConfigured(ctx, workerConfig{Model: id})
}

func nemoServes(model string, role compatibility.Role) bool {
	_, err := (nemoProvider{}).qualify(model, role)
	return err == nil
}

func (a *nemoAdapter) startConfigured(ctx context.Context, cfg workerConfig) (processHandle, runtimeEndpoint, error) {
	id, speechID := cfg.Model, cfg.SpeechModel
	if cfg.CleanupModel != "" || (cfg.DiarizationModel != "" && !nemoServes(cfg.DiarizationModel, compatibility.Diarization)) {
		return nil, runtimeEndpoint{}, errors.New("choose a supported companion for the speech model")
	}
	if !nemoServes(id, compatibility.Transcription) {
		return nil, runtimeEndpoint{}, errors.New("choose a supported managed speech model")
	}
	if speechID != "" && !nemoServes(speechID, compatibility.Speech) {
		return nil, runtimeEndpoint{}, errors.New("choose a supported managed text-to-speech model")
	}
	reportStartupProgress(ctx, "verifying_runtime")
	installed, err := a.installation(ctx)
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	backend := installed.backend
	reportStartupProgress(ctx, "verifying_model")
	model, err := installed.installedModel(ctx, a.root, id)
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	var diarizer nemoModelRelease
	if cfg.DiarizationModel != "" {
		if installed.outdated() {
			return nil, runtimeEndpoint{}, ErrUpdateRequired
		}
		diarizer, err = installed.installedModel(ctx, a.root, cfg.DiarizationModel)
		if err != nil {
			return nil, runtimeEndpoint{}, err
		}
	}
	var speech nemoModelRelease
	if speechID != "" {
		if speech, err = installed.installedModel(ctx, a.root, speechID); err != nil {
			return nil, runtimeEndpoint{}, err
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	device := "cpu"
	if backend != "cpu" {
		device = "gpu:0"
	}
	modelRoot := nemoPath(a.root)
	args := []string{"serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--asr-model", model.path(modelRoot), "--device", device, "--no-ui", "--access-log", "--log-format", "json"}
	if cfg.DiarizationModel != "" {
		args = append(args, "--diar-model", diarizer.path(modelRoot))
	}
	if speechID != "" {
		args = append(args, "--tts-model", speech.path(modelRoot), "--codec-model", speech.codec.path(modelRoot), "--tokenizer-dir", speech.tokenizerDirectory(modelRoot))
	}
	if backend == "cpu" {
		args = append(args, "--no-warmup")
	}
	reportStartupProgress(ctx, "launching")
	p, err := a.launch(runtimeProcessContext(ctx), installed.executable, args, filepath.Join(a.root, "runtime"), childEnvironment(a.root, os.Environ()))
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	bounded, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if backend != "cpu" {
		reportStartupProgress(ctx, "loading_warming")
	} else {
		reportStartupProgress(ctx, "waiting_ready")
	}
	identity, speechIdentity, err := a.waitReadyModels(bounded, p, base, port, speechID != "", cfg.DiarizationModel != "")
	if err != nil {
		p.Kill()
		stop, done := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer done()
		_ = p.Wait(stop)
		return p, runtimeEndpoint{}, err
	}
	// Readiness uses the server origin; speech clients append their routes to
	// the OpenAI-compatible API base, which includes NeMo's /v1 prefix.
	return p, runtimeEndpoint{Enabled: true, BaseURL: base + "/v1", Model: identity, SpeechModel: speechIdentity, FileDiarization: cfg.DiarizationModel != "", Realtime: nemoServes(id, compatibility.Realtime), Profile: nemoByID[id].Profile, SwappedVoices: speech.revision == mislabeledMagpieRevision}, nil
}
