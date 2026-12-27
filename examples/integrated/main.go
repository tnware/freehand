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

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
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
	instance := managedruntime.Instance{ID: *id, Name: "Example runtime", Provider: managedruntime.ProviderID(*provider), Model: *model}
	if err := managedruntime.ValidateInstance(instance); err != nil {
		return errors.New("runtime selection is not qualified")
	}
	if _, err := managedruntime.Qualify(instance.Provider, instance.Model, compatibility.Transcription); err != nil {
		return errors.New("selected model does not support transcription")
	}
	file, err := os.Open(*audio)
	if err != nil {
		return errors.New("could not open the selected audio file")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("selected audio must be a regular file")
	}

	var want string
	if *expect != "" {
		if info.Size() <= 0 || info.Size() > 8<<20 {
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
	manager := managedruntime.NewManager(managedruntime.ManagerOptions{Directory: *data, Instances: []managedruntime.Instance{instance}})
	defer func() { result = errors.Join(result, manager.Close()) }()
	if err := manager.Initialize(ctx); err != nil {
		return errors.New("runtime manager initialization failed")
	}
	if _, err := manager.WaitOperation(ctx, instance.ID, 0); err != nil {
		return fmt.Errorf("inspect runtime: %w", err)
	}
	if err := manager.Start(managedruntime.InstanceRequest{InstanceID: instance.ID}); err != nil {
		return errors.New("runtime start was not admitted; this example requires an installed engine and model")
	}
	endpoint, err := manager.WaitReady(ctx, instance, compatibility.Transcription)
	if errors.Is(err, managedruntime.ErrNotInstalled) {
		return errors.New("the engine or model is not installed. Use the same -data, -instance, -provider and -model as during setup")
	}
	if err != nil {
		return err
	}
	client := inference.New()
	defer client.CloseIdleConnections()
	// Managed endpoints receive no remote credential or custom headers.
	transcript, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint: inference.Endpoint{BaseURL: endpoint.BaseURL, AllowInsecureHTTP: true},
		Model:    endpoint.Model, Filename: filepath.Base(*audio), Size: info.Size(), Reader: file,
		CompatibilityProfile: endpoint.Contract.CompatibilityProfile,
		ModelProfile:         endpoint.Contract.ModelProfile,
	})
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
