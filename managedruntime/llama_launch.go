package managedruntime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime/internal/artifact"
	"go.tnw.sh/freehand/pcm"
)

// llama.cpp serves one model given with -m. For several it starts one child per
// preset entry and forwards each request to the model it names. The launch job
// owns those children too. See testdata/ggml-startup-source.md.

const llamaTextContext = 4096

func (g ggmlProvider) contextSize(id string) int {
	if m, ok := g.speech[id]; ok {
		return m.contextSize
	}
	return llamaTextContext
}

// Normal (non-trace/debug) logs go only to the existing private bounded
// stdout/stderr capture. No --log-file/--log-prompts-dir: the upstream file sink
// defaults to null, and ggmlEnvironment excludes logging/config overrides.
func llamaArguments(backend string) []string {
	args := []string{"--reasoning", "off", "--parallel", "1", "--offline", "--no-ui", "--no-agent", "--no-ui-mcp-proxy", "--log-verbosity", "3", "--log-colors", "on"}
	switch backend {
	case "cpu":
		return append(args, "--no-warmup", "--gpu-layers", "0", "--no-op-offload")
	case "metal":
		return append(args, "--gpu-layers", "auto", "--device", "Metal", "--split-mode", "none")
	case "vulkan":
		// A computer can list its integrated graphics first. Without --device,
		// llama.cpp prefers a dedicated card.
		return append(args, "--gpu-layers", "auto", "--split-mode", "none")
	}
	return append(args, "--gpu-layers", "auto", "--device", "CUDA0", "--split-mode", "none", "--main-gpu", "0")
}

func llamaPresetPath(root string) string { return filepath.Join(root, "router", "models.ini") }

// The preset format has no quoting, and # or ; start a comment. Paths relative
// to the server's working directory never contain the user's folder names.
func (g ggmlProvider) writeLlamaPreset(root, directory string, ids []string) error {
	// Command-line options overwrite these.
	var preset strings.Builder
	preset.WriteString("version = 1\n")
	relative := func(s modelSpec) (string, error) {
		path, err := filepath.Rel(directory, s.path(root))
		return filepath.ToSlash(path), err
	}
	for _, id := range ids {
		model, err := relative(g.specs[id])
		if err != nil {
			return err
		}
		fmt.Fprintf(&preset, "\n[%s]\nmodel = %s\n", id, model)
		if m, ok := g.speech[id]; ok {
			encoder, err := relative(m.encoder)
			if err != nil {
				return err
			}
			fmt.Fprintf(&preset, "mmproj = %s\n", encoder)
		}
		fmt.Fprintf(&preset, "ctx-size = %d\nload-on-startup = true\n", g.contextSize(id))
	}
	if err := artifact.CheckRoot(root); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(root, "router")); err != nil {
		return err
	}
	if err := os.MkdirAll(llamaCache(root), 0700); err != nil {
		return err
	}
	return os.WriteFile(llamaPresetPath(root), []byte(preset.String()), 0600)
}

func llamaCache(root string) string { return filepath.Join(root, "router", "cache") }

// llamaModelsReady requires exactly the selected models, all of them loaded. A
// server with one model reports no status, because it listens after loading.
func llamaModelsReady(ctx context.Context, client *http.Client, base string, ids []string) (bool, error) {
	var models struct {
		Data []struct {
			ID     string
			Status *struct {
				Value  string
				Failed bool
			}
		}
	}
	if metadataJSON(ctx, client, base+"/v1/models", &models) != nil || len(models.Data) != len(ids) {
		return false, nil
	}
	ready := true
	missing := slices.Clone(ids)
	for _, model := range models.Data {
		i := slices.Index(missing, model.ID)
		if i < 0 {
			return false, nil
		}
		missing = slices.Delete(missing, i, i+1)
		if model.Status == nil {
			ready = ready && len(ids) == 1
			continue
		}
		if model.Status.Failed {
			return false, errors.New("llama.cpp could not load a selected model; close other apps that use the graphics card or choose a smaller one")
		}
		ready = ready && model.Status.Value == "loaded"
	}
	return ready, nil
}

func (g ggmlProvider) endpoint(origin, model, cleanup string) runtimeEndpoint {
	base := origin
	if g.id == LlamaCPP {
		base += "/v1"
	}
	profile, _ := g.behavior(model)
	return runtimeEndpoint{Enabled: true, BaseURL: base, Model: model, CleanupModel: cleanup, Profile: string(profile)}
}

// warmLlama is startup work, never a health probe. llama.cpp warms the text
// layers and the audio encoder separately, but Vulkan still compiles code during
// the first real request. One second of silence exercises it. Output is discarded.
func (g ggmlProvider) warmLlama(ctx context.Context, base, id string) error {
	if _, role := g.behavior(id); role == compatibility.Realtime {
		return warmLlamaRealtime(ctx, base, id)
	}
	return warmTranscription(ctx, base, "/v1/audio/transcriptions", [][2]string{{"model", id}, {"response_format", "json"}})
}

func warmLlamaRealtime(ctx context.Context, base, id string) error {
	if !warmupOrigin(base) {
		return errWarmup
	}
	client := loopbackClient()
	client.Timeout = 0 // The startup context owns the deadline.
	defer client.CloseIdleConnections()
	failed := func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errWarmup
	}
	conn, _, err := websocket.Dial(ctx, base+"/v1/realtime?model="+url.QueryEscape(id), &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return failed()
	}
	defer conn.CloseNow()
	for _, message := range []string{
		fmt.Sprintf(`{"type":"session.update","session":{"type":"transcription","audio":{"input":{"format":{"type":"audio/pcm","rate":%d}}}}}`, pcm.SampleRate),
		`{"type":"input_audio_buffer.append","audio":"` + base64.StdEncoding.EncodeToString(warmupSamples()) + `"}`,
		`{"type":"input_audio_buffer.commit","final":true}`,
	} {
		if conn.Write(ctx, websocket.MessageText, []byte(message)) != nil {
			return failed()
		}
	}
	for {
		_, data, err := conn.Read(ctx)
		var event struct{ Type string }
		if err != nil || json.Unmarshal(data, &event) != nil || event.Type == "error" {
			return failed()
		}
		if event.Type == "conversation.item.input_audio_transcription.completed" {
			return nil
		}
	}
}
