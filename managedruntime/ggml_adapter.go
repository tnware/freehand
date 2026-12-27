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
	launch        func(context.Context, string, []string, string, []string) (processHandle, error)
	listenerOwner func(int, int) (bool, error)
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
		s := a.recipe.specs[models[i].ID]
		models[i].Installed = s.check(ctx, a.root) == nil
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
	}
	return installed.backend, models, nil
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
	if backend == "cuda" {
		if err := a.admitCUDA(ctx); err != nil {
			return "", err
		}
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
	s, ok := a.recipe.specs[id]
	if !ok {
		return errors.New("Choose a qualified runtime model.")
	}
	if _, err := a.installation(ctx); err != nil {
		return err
	}
	open := a.source
	if open == nil {
		client := modelClient()
		defer client.CloseIdleConnections()
		open = artifact.HTTPSource(client)
	}
	return acquireModel(ctx, a.root, s, open, progress)
}
func (a *ggmlAdapter) RemoveModel(ctx context.Context, id string) error {
	s, ok := a.recipe.specs[id]
	if !ok {
		return errors.New("Choose a qualified runtime model.")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := artifact.CheckRoot(a.root); err != nil {
		return err
	}
	// Whisper variants share a revision directory; never delete their siblings.
	err := os.Remove(s.path(a.root))
	if os.IsNotExist(err) {
		return nil
	}
	return err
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
func (g ggmlProvider) arguments(model string, s modelSpec, root string, port int) []string {
	args := []string{"-m", s.path(root), "--host", "127.0.0.1", "--port", strconv.Itoa(port)}
	if g.id == LlamaCPP {
		// Normal (non-trace/debug) logs go only to the existing private
		// bounded stdout/stderr capture. No --log-file/--log-prompts-dir: the
		// upstream file sink defaults to null, and ggmlEnvironment excludes
		// logging/config overrides. See testdata/ggml-startup-source.md.
		return append(args, "--alias", model, "--reasoning", "off", "--no-warmup", "--parallel", "1", "--ctx-size", "4096", "--gpu-layers", "0", "--no-op-offload", "--offline", "--no-ui", "--no-agent", "--no-ui-mcp-proxy", "--log-verbosity", "3", "--log-colors", "on")
	}
	return append(args, "--no-gpu", "--no-flash-attn")
}
func (g ggmlProvider) endpoint(origin, model string) runtimeEndpoint {
	base := origin
	if g.id == LlamaCPP {
		base += "/v1"
	}
	return runtimeEndpoint{Enabled: true, BaseURL: base, Model: model, Profile: string(g.profile)}
}
func (a *ggmlAdapter) waitReady(ctx context.Context, p processHandle, base string, port int, model string) error {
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
				var models struct{ Data []struct{ ID string } }
				identity = metadataJSON(ctx, client, base+"/v1/models", &models) == nil && len(models.Data) == 1 && models.Data[0].ID == model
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
	s, ok := a.recipe.specs[id]
	if !ok {
		return nil, runtimeEndpoint{}, errors.New("Choose a qualified runtime model.")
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
	reportStartupProgress(ctx, "verifying_model")
	if err := s.check(ctx, a.root); err != nil {
		return nil, runtimeEndpoint{}, err
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if backend == "cuda" {
		if err := a.admitCUDA(ctx); err != nil {
			return nil, runtimeEndpoint{}, err
		}
	}
	args, err := a.recipe.backendArguments(id, s, a.root, port, backend)
	if err != nil {
		return nil, runtimeEndpoint{}, err
	}
	env := ggmlEnvironment(os.Environ())
	if backend == "cuda" {
		env = append(env, "CUDA_VISIBLE_DEVICES=0")
	}
	reportStartupProgress(ctx, "launching")
	p, err := a.launch(runtimeProcessContext(ctx), installed.executable, args, filepath.Dir(installed.executable), env)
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
	err = a.waitReady(bounded, p, base, port, id)
	if err == nil && backend == "cuda" && a.recipe.id == WhisperCPP {
		reportStartupProgress(ctx, "warming_up")
		err = warmWhisper(bounded, base)
	}
	if err != nil {
		p.Kill()
		stop, done := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer done()
		_ = p.Wait(stop)
		return p, runtimeEndpoint{}, err
	}
	return p, a.recipe.endpoint(base, id), nil
}
