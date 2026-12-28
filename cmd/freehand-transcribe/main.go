// Command freehand-transcribe transcribes a batch of files with one local
// runtime. Only -setup may acquire files. Results are JSON Lines on stdout.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/managedruntime"
)

func main() {
	if code, handled := managedruntime.RunSupervisor(os.Args); handled {
		os.Exit(code)
	}
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

type cacheMiss struct {
	pin managedruntime.ArtifactRequest
}

func (e *cacheMiss) Error() string {
	msg := fmt.Sprintf("Missing %s in the offline cache. Expected SHA-256 %s (%d bytes).", e.pin.Filename, e.pin.SHA256, e.pin.SizeBytes)
	if e.pin.URL != "" {
		msg += " Official source " + e.pin.URL
	}
	return msg
}

func runtimeFileFailure(err error) bool {
	if !errors.Is(err, managedruntime.ErrOperationFailed) {
		return false
	}
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	fileErr, ok := errors.AsType[*os.PathError](err)
	return ok && (fileErr.Op == "write" || fileErr.Op == "mkdir" || fileErr.Op == "open")
}

func execute(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "providers", "models", "backends":
			return discover(args[0], args[1:], stdout, stderr)
		}
	}
	flags := flag.NewFlagSet("freehand-transcribe", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: freehand-transcribe -data DIR -provider ID -model ID [-setup [-cache DIR] [-backend ID] | AUDIO ...]")
		fmt.Fprintln(stderr, "       freehand-transcribe providers | models [-provider ID] | backends -provider ID")
		flags.PrintDefaults()
	}
	data := flags.String("data", "", "Absolute data directory for exclusive use by this command")
	provider := flags.String("provider", "", "Transcription provider (whisper-cpp, nemo-speech-cpp or llama-cpp)")
	model := flags.String("model", "", "Qualified catalog model ID")
	id := flags.String("instance", "", "Installation ID (defaults to the provider ID)")
	setup := flags.Bool("setup", false, "Install the engine and selected model, then exit")
	var backend string
	flags.Func("backend", "Setup only, choose a binary from backends", func(value string) error {
		if value == "" {
			return errors.New("backend is empty")
		}
		backend = value
		return nil
	})
	var cache string
	flags.Func("cache", "Offline setup only, read files named by SHA-256 from this `directory`", func(dir string) error {
		if dir == "" {
			return errors.New("offline cache directory is empty")
		}
		cache = dir
		return nil
	})
	timeout := flags.Duration("timeout", time.Hour, "Time limit for the entire command")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	hasFiles := flags.NArg() > 0
	if !filepath.IsAbs(*data) || *timeout <= 0 || *setup == hasFiles || ((cache != "" || backend != "") && !*setup) {
		flags.Usage()
		return 2
	}
	if *id == "" {
		*id = *provider
	}
	i := managedruntime.Instance{
		ID: *id, Name: *provider, Provider: managedruntime.ProviderID(*provider),
		Model: *model, AutoStart: !*setup,
	}
	if _, err := managedruntime.Qualify(i.Provider, i.Model, compatibility.Transcription); err != nil || managedruntime.ValidateInstance(i) != nil {
		fmt.Fprintln(stderr, "Choose a valid instance, provider and file model. Run freehand-transcribe models.")
		return 2
	}
	options := managedruntime.ManagerOptions{Directory: *data, Instances: []managedruntime.Instance{i}}
	if cache != "" {
		options.OpenArtifact = func(ctx context.Context, pin managedruntime.ArtifactRequest) (io.ReadCloser, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			f, err := os.OpenInRoot(cache, pin.SHA256)
			if errors.Is(err, os.ErrNotExist) {
				return nil, &cacheMiss{pin}
			}
			return f, err
		}
	}
	host, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(host, *timeout)
	defer cancel()
	if err := run(ctx, options, i, backend, flags.Args(), stdout); err != nil {
		missing, cacheMissed := errors.AsType[*cacheMiss](err)
		_, dnsFailed := errors.AsType[*net.DNSError](err)
		switch {
		case ctx.Err() != nil:
			fmt.Fprintln(stderr, ctx.Err())
		case errors.Is(err, managedruntime.ErrSupervisorRequired):
			fmt.Fprintln(stderr, managedruntime.ErrSupervisorRequired)
		case errors.Is(err, managedruntime.ErrUnsafePath):
			fmt.Fprintln(stderr, managedruntime.ErrUnsafePath)
		case errors.Is(err, managedruntime.ErrIntegrity):
			fmt.Fprintln(stderr, "Artifact verification failed. Check the source files. For a damaged installation, run -setup with a fresh -data directory.")
		case dnsFailed:
			fmt.Fprintln(stderr, "Cannot resolve the server name. Check DNS or supply an offline cache.")
		case runtimeFileFailure(err):
			fmt.Fprintln(stderr, "Cannot access runtime files. Check the data and cache paths, permissions and free space.")
		case errors.Is(err, managedruntime.ErrDownload):
			fmt.Fprintln(stderr, "The download server rejected the request. Check connectivity or supply an offline cache.")
		case errors.Is(err, managedruntime.ErrUnsupported):
			fmt.Fprintln(stderr, managedruntime.ErrUnsupported)
		case errors.Is(err, managedruntime.ErrNotReady):
			fmt.Fprintln(stderr, "Runtime unavailable. Check the selection and run -setup before transcription.")
		case cacheMissed:
			fmt.Fprintln(stderr, missing)
		default:
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	return 0
}

func run(ctx context.Context, options managedruntime.ManagerOptions, i managedruntime.Instance, backend string, files []string, out io.Writer) (result error) {
	manager := managedruntime.NewManager(options)
	defer func() { result = errors.Join(result, manager.Close()) }()
	if err := manager.Initialize(ctx); err != nil {
		return err
	}
	if len(files) == 0 {
		return setup(ctx, manager, i, backend)
	}
	if _, err := manager.WaitReady(ctx, i, compatibility.Transcription); err != nil {
		return err
	}
	client := inference.New()
	defer client.CloseIdleConnections()
	for n, name := range files {
		ep, err := manager.ResolveFor(i, compatibility.Transcription)
		if err != nil {
			return err
		}
		if err := transcribe(ctx, client, ep, name, out); err != nil {
			return fmt.Errorf("input %d: %w", n+1, err)
		}
	}
	return nil
}

func setup(ctx context.Context, m *managedruntime.Manager, i managedruntime.Instance, backend string) error {
	wait := func() error {
		_, err := m.WaitOperation(ctx, i.ID, 0)
		return err
	}
	// Install repairs a damaged engine.
	if err := wait(); err != nil && !errors.Is(err, managedruntime.ErrIntegrity) {
		return fmt.Errorf("inspect: %w", err)
	}
	var err error
	if backend == "" {
		err = m.Install(managedruntime.InstanceRequest{InstanceID: i.ID})
	} else {
		err = m.InstallBackend(managedruntime.BackendRequest{InstanceID: i.ID, Backend: backend})
	}
	if err != nil {
		return err
	}
	if err := wait(); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	if err := m.DownloadModel(managedruntime.ModelRequest{InstanceID: i.ID, Model: i.Model}); err != nil {
		return err
	}
	if err := wait(); err != nil {
		return fmt.Errorf("download model: %w", err)
	}
	return nil
}

func transcribe(ctx context.Context, client *inference.Client, ep managedruntime.ResolvedEndpoint, name string, out io.Writer) error {
	f, err := os.Open(name)
	if err != nil {
		return errors.New("cannot open audio file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("expected a nonempty regular audio file")
	}
	res, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint:             inference.Endpoint{BaseURL: ep.BaseURL, AllowInsecureHTTP: true},
		Model:                ep.Model,
		CompatibilityProfile: ep.Contract.CompatibilityProfile,
		ModelProfile:         ep.Contract.ModelProfile,
		Reader:               f, Size: info.Size(), Filename: filepath.Base(name),
	})
	if err != nil {
		return err
	}
	return writeLine(out, struct {
		File string `json:"file"`
		Text string `json:"text"`
	}{name, res.Text})
}
