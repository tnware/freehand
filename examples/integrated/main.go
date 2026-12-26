// Integrated transcribes a selected file using one already installed local model.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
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
	flag.Parse()
	if *data == "" || *provider == "" || *model == "" || *audio == "" {
		return errors.New("provide -data, -provider, -model, and -audio for one explicit transcription")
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

	host, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(host, 5*time.Minute)
	defer cancel()
	manager := managedruntime.NewManager(managedruntime.ManagerOptions{Directory: *data, Instances: []managedruntime.Instance{instance}})
	defer func() { result = errors.Join(result, manager.Close()) }()
	if err := manager.Initialize(ctx); err != nil {
		return errors.New("runtime manager initialization failed")
	}
	if err := manager.Start(managedruntime.InstanceRequest{InstanceID: instance.ID}); err != nil {
		return errors.New("runtime start was not admitted; this example requires an installed engine and model")
	}
	endpoint, err := awaitEndpoint(ctx, manager, instance)
	if err != nil {
		return err
	}
	client := inference.New()
	defer client.CloseIdleConnections()
	// Managed endpoints receive no remote credential or custom headers.
	transcript, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{Endpoint: inference.Endpoint{BaseURL: endpoint.BaseURL, AllowInsecureHTTP: true, APIKey: "", Headers: nil}, Model: endpoint.Model, Language: "", Filename: filepath.Base(*audio), Size: info.Size(), Reader: file, Stream: false, Callbacks: inference.FileTranscriptionCallbacks{}, CompatibilityProfile: endpoint.Contract.CompatibilityProfile, ModelProfile: endpoint.Contract.ModelProfile})
	if err != nil {
		return errors.New("transcription request failed")
	}
	fmt.Println(transcript.Text)
	return nil
}

func awaitEndpoint(ctx context.Context, manager *managedruntime.Manager, instance managedruntime.Instance) (managedruntime.ResolvedEndpoint, error) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if endpoint, err := manager.ResolveFor(instance, compatibility.Transcription); err == nil {
			return endpoint, nil
		}
		status := manager.GetInstances()[0].Status
		if status.Operation.Outcome == "failed" || status.Operation.Outcome == "cancelled" {
			return managedruntime.ResolvedEndpoint{}, errors.New("runtime startup did not complete successfully")
		}
		select {
		case <-ctx.Done():
			return managedruntime.ResolvedEndpoint{}, ctx.Err()
		case <-ticker.C:
		}
	}
}
