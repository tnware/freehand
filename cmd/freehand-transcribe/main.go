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

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/local"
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

func defaultDataDir() string {
	root, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(root) {
		return ""
	}
	return filepath.Join(root, "freehand-transcribe")
}

func execute(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "providers", "models", "backends":
			return discover(args[0], args[1:], stdout, stderr, (*managedruntime.Manager).BinaryOptions)
		}
	}
	flags := flag.NewFlagSet("freehand-transcribe", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: freehand-transcribe [-data DIR] [-provider ID] -model ID [-setup [-cache DIR] [-backend ID] | AUDIO ...]")
		fmt.Fprintln(stderr, "       freehand-transcribe providers | models [-provider ID] | backends -provider ID")
		flags.PrintDefaults()
	}
	data := flags.String("data", "", "Absolute installation directory (default: freehand-transcribe under the user cache)")
	provider := flags.String("provider", "", "Provider ID (optional for a unique file model ID)")
	model := flags.String("model", "", "Qualified catalog model ID")
	id := flags.String("instance", "", "Installation ID (defaults to the provider ID)")
	setup := flags.Bool("setup", false, "Install the engine and selected model, then exit")
	var backend string
	flags.Func("backend", "Setup only, choose a binary from backends", func(value string) error {
		if !managedruntime.KnownBackend(value) {
			return errors.New("unknown backend. Run freehand-transcribe backends -provider ID")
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
	if *timeout <= 0 || *setup == hasFiles || ((cache != "" || backend != "") && !*setup) {
		flags.Usage()
		return 2
	}
	// Explicit empty arguments (for example, from an unset shell variable)
	// must never redirect setup to another installation.
	var empty bool
	flags.Visit(func(f *flag.Flag) {
		if (f.Name == "data" || f.Name == "provider" || f.Name == "instance") && f.Value.String() == "" {
			empty = true
		}
	})
	if empty || *model == "" {
		flags.Usage()
		return 2
	}
	if *data == "" {
		*data = defaultDataDir()
		if *data == "" {
			fmt.Fprintln(stderr, "No user cache directory. Set -data to an absolute path.")
			return 2
		}
	}
	options := local.Options{Directory: *data, InstanceID: *id, Provider: managedruntime.ProviderID(*provider), Model: *model}
	manager := managedruntime.NewManager(managedruntime.ManagerOptions{})
	catalog := manager.Providers()
	_ = manager.Close()
	if options.Provider == "" {
		options.Provider = uniqueProvider(catalog, *model)
	}
	if err := options.Validate(); err != nil {
		fmt.Fprintln(stderr, "Check -data, -instance and -model. Choose a provider and one of its file models.")
		for _, p := range catalog {
			fmt.Fprintf(stderr, "%s:", p.ID)
			for _, m := range fileModels(p) {
				fmt.Fprint(stderr, " ", m.Model)
			}
			fmt.Fprintln(stderr)
		}
		return 2
	}
	installer := local.Installer{Backend: backend}
	if cache != "" {
		installer.OpenArtifact = func(ctx context.Context, pin managedruntime.ArtifactRequest) (io.ReadCloser, error) {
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
	if err := run(ctx, options, installer, flags.Args(), stdout); err != nil {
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
		case errors.Is(err, managedruntime.ErrUnsupported) && backend != "":
			fmt.Fprintln(stderr, "The selected backend is unavailable for this provider on this platform.")
		case errors.Is(err, managedruntime.ErrUnsupported):
			fmt.Fprintln(stderr, managedruntime.ErrUnsupported)
		case errors.Is(err, managedruntime.ErrInstallationInUse):
			fmt.Fprintln(stderr, managedruntime.ErrInstallationInUse)
		case errors.Is(err, managedruntime.ErrNotReady), errors.Is(err, managedruntime.ErrNotInstalled):
			fmt.Fprintln(stderr, "Runtime unavailable. Check the selection and run -setup before transcription.")
		case cacheMissed:
			fmt.Fprintln(stderr, missing)
		default:
			fmt.Fprintln(stderr, err)
		}
		if backend != "" && ctx.Err() == nil {
			fmt.Fprintln(stderr, "To check backend choices, run freehand-transcribe backends -provider", options.Provider)
		}
		return 1
	}
	return 0
}

func run(ctx context.Context, options local.Options, installer local.Installer, files []string, out io.Writer) (result error) {
	if len(files) == 0 {
		return installer.Install(ctx, options)
	}
	engine, err := local.Open(ctx, options)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, engine.Close()) }()
	return batch(ctx, engine.TranscribeFile, files, out)
}

func batch(ctx context.Context, transcribe func(context.Context, string) (inference.TranscriptionResult, error), files []string, out io.Writer) error {
	for n, name := range files {
		res, err := transcribe(ctx, name)
		if err != nil {
			return fmt.Errorf("input %d: %w", n+1, err)
		}
		if err := writeLine(out, struct {
			File string `json:"file"`
			Text string `json:"text"`
		}{name, res.Text}); err != nil {
			return err
		}
	}
	return nil
}
