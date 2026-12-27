package managedruntime

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.tnw.sh/freehand/managedruntime/internal/artifact"
)

// Shared acquisition and process boundary for the two pinned GGML recipes.
// NeMo keeps its own CLI model manager and automatic accelerator policy.
type ggmlAdapter struct {
	root          string
	source        artifact.Source
	recipe        ggmlProvider
	launch        launchProcess
	listenerOwner func(int, int) (bool, error)
	graphics      func() []graphicsAdapter
}

func (a *ggmlAdapter) recheck() error { return artifact.Forget(a.root) }

// installation verifies the runtime on disk against the release it came from.
func (a *ggmlAdapter) installation(ctx context.Context) (ggmlInstallation, error) {
	if err := artifact.Recover(a.root); err != nil {
		return ggmlInstallation{}, err
	}
	base := filepath.Join(a.root, "runtime")
	marker, err := os.ReadFile(filepath.Join(base, ".backend"))
	if err != nil {
		return ggmlInstallation{}, err
	}
	version, bundle, err := a.installedRelease(string(marker))
	if err != nil {
		return ggmlInstallation{}, artifact.ErrIntegrity
	}
	if err := artifact.Verify(ctx, base, bundle); err != nil {
		return ggmlInstallation{}, err
	}
	return ggmlInstallation{backend: string(marker), version: version, executable: filepath.Join(base, filepath.FromSlash(bundle.Executable))}, nil
}
func (a *ggmlAdapter) outdated(i ggmlInstallation) bool { return i.version != a.recipe.version }
func (a *ggmlAdapter) Inspect(ctx context.Context) (string, []Model, error) {
	installed, err := a.installation(ctx)
	if err != nil {
		return "", nil, err
	}
	models := a.recipe.descriptor().Models
	for i := range models {
		models[i].Installed = a.verifyModel(ctx, models[i].ID) == nil
		models[i].RequiresUpdate = a.needsUpdate(installed, models[i].ID)
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
	}
	return installed.backend, models, nil
}

func (a *ggmlAdapter) verifyModel(ctx context.Context, id string) error {
	for _, file := range a.recipe.files(id) {
		if err := file.check(ctx, a.root); err != nil {
			return err
		}
	}
	return nil
}

// needsUpdate reports a model that is only qualified with the pinned release.
func (a *ggmlAdapter) needsUpdate(installed ggmlInstallation, id string) bool {
	_, speech := a.recipe.speech[id]
	return speech && a.outdated(installed)
}

// Install adds the pinned runtime, or replaces an older or damaged one. The old
// files stay in place until the new ones verify. Models are kept.
func (a *ggmlAdapter) Install(ctx context.Context, progress func(float64)) (string, error) {
	if !a.recipe.descriptor().Supported {
		return "", ErrUnsupported
	}
	installed, err := a.installation(ctx)
	if err == nil && !a.outdated(installed) {
		return installed.backend, nil
	}
	if err != nil && !os.IsNotExist(err) && !errors.Is(err, artifact.ErrIntegrity) {
		return "", err
	}
	// An update or a repair keeps the backend that was chosen before.
	backend := "cpu"
	if marker, err := os.ReadFile(filepath.Join(a.root, "runtime", ".backend")); err == nil {
		if _, err := a.recipe.bundle(string(marker)); err == nil {
			backend = string(marker)
		}
	}
	return a.InstallBackend(ctx, backend, progress)
}
func (a *ggmlAdapter) InstallBackend(ctx context.Context, backend string, progress func(float64)) (string, error) {
	if !a.recipe.descriptor().Supported {
		return "", ErrUnsupported
	}
	b, err := a.recipe.bundle(backend)
	if err != nil {
		return "", err
	}
	if err := artifact.Recover(a.root); err != nil {
		return "", err
	}
	if installed, err := a.installation(ctx); err == nil && installed.backend == backend && !a.outdated(installed) {
		return backend, nil
	}
	if err := a.admit(ctx, backend); err != nil {
		return "", err
	}
	if err := installBundle(ctx, a.root, b, a.source, progress); err != nil {
		return "", err
	}
	return backend, nil
}

// Public model files only. Signed CDN redirects are allowed on exact HF hosts;
// never forward credentials, proxy configuration, or arbitrary redirect origins.
func modelClient() *http.Client {
	c := releaseClient()
	c.Timeout = 45 * time.Minute
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		h := req.URL.Hostname()
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" || (h != "huggingface.co" && h != "cdn-lfs.huggingface.co" && h != "cdn-lfs-us-1.huggingface.co" && h != "cas-bridge.xethub.hf.co" && h != "us.aws.cdn.hf.co") {
			return errors.New("Model download redirected outside the official model hosts.")
		}
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		return nil
	}
	return c
}
func (a *ggmlAdapter) Pull(ctx context.Context, id string, progress func(AcquisitionProgress)) error {
	files := a.recipe.files(id)
	if len(files) == 0 {
		return errors.New("Choose a qualified runtime model.")
	}
	installed, err := a.installation(ctx)
	if err != nil {
		return err
	}
	if a.needsUpdate(installed, id) {
		return ErrUpdateRequired
	}
	open := a.source
	if open == nil {
		client := modelClient()
		defer client.CloseIdleConnections()
		open = artifact.HTTPSource(client)
	}
	return acquireModel(ctx, a.root, files, open, progress)
}
func (a *ggmlAdapter) RemoveModel(ctx context.Context, id string) error {
	files := a.recipe.files(id)
	if len(files) == 0 {
		return errors.New("Choose a qualified runtime model.")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	// Whisper variants share a revision directory; never delete their siblings.
	for _, file := range files {
		if err := os.Remove(file.path(a.root)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
func (a *ggmlAdapter) Remove(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	return os.RemoveAll(a.root)
}

// Allowlist OS necessities rather than enumerate all current/future LLAMA_,
// WHISPER_, GGML_, HF_, curl/proxy/auth and backend-plugin override variables.
func ggmlEnvironment(inherited []string) []string {
	env := []string{}
	for _, v := range inherited {
		key, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(key) {
		// NVIDIA NVML requires ProgramFiles even with an absolute nvidia-smi
		// path. Keep this OS location, never the user's PATH or CUDA overrides.
		case "SYSTEMROOT", "WINDIR", "TEMP", "TMP", "PROGRAMFILES", "TMPDIR":
			env = append(env, v)
		}
	}
	return env
}

// environment adds what a server needs to the allowlisted variables.
func (g ggmlProvider) environment(inherited []string, root, backend string) []string {
	env := ggmlEnvironment(inherited)
	switch backend {
	case "cuda":
		env = append(env, "CUDA_VISIBLE_DEVICES=0")
	case "vulkan":
		// Graphics drivers keep compiled code here. Without it, the first
		// requests after every start take seconds.
		for _, v := range inherited {
			if key, _, _ := strings.Cut(v, "="); strings.EqualFold(key, "LOCALAPPDATA") {
				env = append(env, v)
			}
		}
	}
	if g.id == LlamaCPP {
		// The server lists the models in its download cache. Use an empty one.
		cache := llamaCache(root)
		env = append(env, "LLAMA_CACHE="+cache, "HF_HOME="+cache, "HF_HUB_CACHE="+cache)
	}
	return env
}

func (a *ggmlAdapter) waitReady(ctx context.Context, p processHandle, base string, port int, models ...string) error {
	client := loopbackClient()
	defer client.CloseIdleConnections()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.Done():
			return errors.New("Managed runtime exited before becoming ready.")
		default:
		}
		owner, err := a.listenerOwner(port, p.PID())
		if err != nil {
			return err
		}
		var health struct{ Status string }
		if owner && metadataJSON(ctx, client, base+"/health", &health) == nil && health.Status == "ok" {
			identity := true
			if a.recipe.id == LlamaCPP {
				ready, err := llamaModelsReady(ctx, client, base, models)
				if err != nil {
					return err
				}
				identity = ready
			}
			// whisper.cpp has no model inventory API. Identity is the exact verified
			// local file passed to the owned PID, not an invented /v1/models route.
			if identity {
				owner, err = a.listenerOwner(port, p.PID())
				if err != nil {
					return err
				}
				if owner {
					select {
					case <-p.Done():
						return errors.New("Managed runtime stopped during readiness.")
					case <-ctx.Done():
						return ctx.Err()
					default:
						return nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.Done():
			return errors.New("Managed runtime exited before becoming ready.")
		case <-tick.C:
		}
	}
}
func (a *ggmlAdapter) Start(ctx context.Context, id string) (processHandle, runtimeEndpoint, error) {
	return a.StartModels(ctx, id, "")
}

// StartModels also loads a cleanup model unless cleanup is empty.
func (a *ggmlAdapter) StartModels(ctx context.Context, id, cleanup string) (processHandle, runtimeEndpoint, error) {
	ids := []string{id}
	if cleanup != "" {
		ids = append(ids, cleanup)
	}
	for _, id := range ids {
		if len(a.recipe.files(id)) == 0 {
			return nil, runtimeEndpoint{}, errors.New("Choose a qualified runtime model.")
		}
	}
	if !a.recipe.descriptor().Supported {
		return nil, runtimeEndpoint{}, ErrUnsupported
	}
	reportStartupProgress(ctx, "verifying_runtime")
	installed, err := a.installation(ctx)
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	backend := installed.backend
	if len(ids) > 1 && a.outdated(installed) {
		return nil, runtimeEndpoint{}, ErrUpdateRequired
	}
	reportStartupProgress(ctx, "verifying_model")
	for _, id := range ids {
		if a.needsUpdate(installed, id) {
			return nil, runtimeEndpoint{}, ErrUpdateRequired
		}
		if err := a.verifyModel(ctx, id); err != nil {
			return nil, runtimeEndpoint{}, err
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if err := a.admit(ctx, backend); err != nil {
		return nil, runtimeEndpoint{}, err
	}
	env := a.recipe.environment(os.Environ(), a.root, backend)
	directory := filepath.Dir(installed.executable)
	if len(ids) > 1 {
		if err := a.recipe.writeLlamaPreset(a.root, directory, ids); err != nil {
			return nil, runtimeEndpoint{}, err
		}
	}
	args, err := a.recipe.arguments(ids, a.root, port, backend)
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	reportStartupProgress(ctx, "launching")
	p, err := a.launch(runtimeProcessContext(ctx), installed.executable, args, directory, env)
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	bounded, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	if backend != "cpu" && a.recipe.id == LlamaCPP {
		reportStartupProgress(ctx, "loading_warming")
	} else {
		reportStartupProgress(ctx, "waiting_ready")
	}
	err = a.waitReady(bounded, p, base, port, ids...)
	if err == nil && backend != "cpu" {
		err = a.warm(ctx, bounded, base, id)
	}
	if err != nil {
		p.Kill()
		stop, done := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer done()
		_ = p.Wait(stop)
		return p, runtimeEndpoint{}, err
	}
	return p, a.recipe.endpoint(base, id, cleanup), nil
}

// warm runs the first request of a GPU speech model, which can take seconds.
func (a *ggmlAdapter) warm(ctx, bounded context.Context, base, id string) error {
	if a.recipe.id == WhisperCPP {
		reportStartupProgress(ctx, "warming_up")
		return warmWhisper(bounded, base)
	}
	if _, ok := a.recipe.speech[id]; !ok {
		return nil
	}
	reportStartupProgress(ctx, "warming_up")
	return a.recipe.warmLlama(bounded, base, id)
}
