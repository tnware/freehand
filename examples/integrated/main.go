// Integrated transcribes a selected file using one already installed local model.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"go.tnw.sh/freehand/local"
	"go.tnw.sh/freehand/managedruntime"
)

func main() {
	if code, handled := managedruntime.RunSupervisor(os.Args); handled {
		os.Exit(code)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (result error) {
	data := flag.String("data", "", "Dedicated application-data directory containing the installed runtime")
	id := flag.String("instance", "example-runtime", "Previously configured runtime instance ID")
	provider := flag.String("provider", "", "Explicit transcription provider ID")
	model := flag.String("model", "", "Explicit installed catalog model ID")
	audio := flag.String("audio", "", "Selected audio file to transcribe")
	expect := flag.String("expect-file", "", "Qualify a short fixture against a UTF-8 transcript without printing either")
	flag.Parse()
	if !filepath.IsAbs(*data) || *provider == "" || *model == "" || *audio == "" {
		return errors.New("provide an absolute -data, -provider, -model, and -audio for one explicit transcription")
	}
	options := local.Options{Directory: *data, InstanceID: *id, Provider: managedruntime.ProviderID(*provider), Model: *model}
	info, err := os.Stat(*audio)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("selected audio must be a nonempty regular file")
	}
	var fileOptions local.FileOptions
	var want string
	if *expect != "" {
		fileOptions.MaxBytes = 8 << 20
		if info.Size() > fileOptions.MaxBytes {
			return errors.New("qualification requires a nonempty recording up to 8 MiB")
		}
		f, err := os.Open(*expect)
		if err != nil {
			return errors.New("could not open the expected transcript")
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 65537))
		want = strings.TrimSpace(string(b))
		if err != nil || len(b) > 65536 || want == "" {
			return errors.New("expected a nonempty reference transcript up to 64 KiB")
		}
	}
	host, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(host, 5*time.Minute)
	defer cancel()
	engine, err := local.Open(ctx, options)
	if errors.Is(err, managedruntime.ErrNotInstalled) {
		return errors.New("the engine or model is not installed. Use the same -data, -instance, -provider and -model as during setup")
	}
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, engine.Close()) }()
	transcript, err := engine.TranscribeFileWithOptions(ctx, *audio, fileOptions)
	if err != nil {
		return fmt.Errorf("transcribe: %w", err)
	}
	if *expect != "" {
		if strings.TrimSpace(transcript.Text) != want {
			return errors.New("transcript differed from the reference")
		}
		fmt.Println("Transcription matched the reference")
		return nil
	}
	fmt.Println(transcript.Text)
	return nil
}
