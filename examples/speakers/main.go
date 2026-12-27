// Speakers prints who said what in a recording, using one local NeMo runtime.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/diarization"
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
	data := flag.String("data", "", "Dedicated absolute data directory for the runtime")
	model := flag.String("model", "", "Transcription model, parakeet-tdt or nemotron-3.5")
	diarizer := flag.String("diarizer", "", "Speaker model, nemotron-3-diarization or sortformer")
	setup := flag.Bool("setup", false, "Download the engine and both models, then exit")
	audio := flag.String("audio", "", "Recording to transcribe")
	flag.Parse()
	if !filepath.IsAbs(*data) || *model == "" || *diarizer == "" || *setup == (*audio != "") {
		return errors.New("provide an absolute -data, -model, -diarizer, and either -setup or -audio")
	}
	instance := managedruntime.Instance{
		ID: "speakers", Name: "Speakers", Provider: managedruntime.NeMoSpeechCPP,
		Model: *model, DiarizationModel: *diarizer, AutoStart: !*setup,
	}
	if err := managedruntime.ValidateInstance(instance); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	manager := managedruntime.NewManager(managedruntime.ManagerOptions{
		Directory: *data, Instances: []managedruntime.Instance{instance},
	})
	defer func() { result = errors.Join(result, manager.Close()) }()
	if err := manager.Initialize(ctx); err != nil {
		return err
	}
	if *setup {
		return install(ctx, manager, instance)
	}
	endpoint, err := manager.WaitReady(ctx, instance, compatibility.Transcription)
	if errors.Is(err, managedruntime.ErrNotReady) || errors.Is(err, managedruntime.ErrNotInstalled) {
		return errors.New("the runtime is not ready. Run -setup first with the same -data and models")
	}
	if err != nil {
		return err
	}
	return transcribe(ctx, endpoint, *audio)
}

// Every download is a separate, explicit request. Wait for each to finish.
func install(ctx context.Context, m *managedruntime.Manager, i managedruntime.Instance) error {
	steps := []struct {
		name  string
		start func() error
	}{
		{"Inspect", func() error { return nil }}, // Initialize started this one.
		{"Install engine", func() error { return m.Install(managedruntime.InstanceRequest{InstanceID: i.ID}) }},
	}
	for _, model := range []string{i.Model, i.DiarizationModel} {
		steps = append(steps, struct {
			name  string
			start func() error
		}{"Download " + model, func() error {
			return m.DownloadModel(managedruntime.ModelRequest{InstanceID: i.ID, Model: model})
		}})
	}
	for _, step := range steps {
		err := step.start()
		if err == nil {
			_, err = m.WaitOperation(ctx, i.ID, 0)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
		fmt.Fprintln(os.Stderr, step.name+": done")
	}
	return nil
}

func transcribe(ctx context.Context, endpoint managedruntime.ResolvedEndpoint, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return errors.New("could not open the recording")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("the recording must be a regular file")
	}
	client := inference.New()
	defer client.CloseIdleConnections()
	transcript, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint:             inference.Endpoint{BaseURL: endpoint.BaseURL, AllowInsecureHTTP: true},
		CompatibilityProfile: endpoint.Contract.CompatibilityProfile,
		ModelProfile:         endpoint.Contract.ModelProfile,
		Model:                endpoint.Model,
		Filename:             filepath.Base(path), Size: info.Size(), Reader: file,
		Diarization: true,
	})
	if err != nil {
		return fmt.Errorf("transcribe: %w", err)
	}
	if transcript.Diarization == nil {
		fmt.Fprintln(os.Stderr, "The server returned no usable speaker labels.")
		fmt.Println(transcript.Text)
		return nil
	}
	text, err := transcript.Diarization.Format(diarization.FormatOptions{View: diarization.Combined, Timestamps: true})
	if err != nil {
		return err
	}
	fmt.Println(text)
	return nil
}
