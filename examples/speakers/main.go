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

	"go.tnw.sh/freehand/diarization"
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
	data := flag.String("data", "", "Dedicated absolute data directory for the runtime")
	model := flag.String("model", "", "Transcription model, parakeet-tdt or nemotron-3.5")
	diarizer := flag.String("diarizer", "", "Speaker model, nemotron-3-diarization or sortformer")
	setup := flag.Bool("setup", false, "Download the engine and both models, then exit")
	audio := flag.String("audio", "", "Recording to transcribe")
	flag.Parse()
	if !filepath.IsAbs(*data) || *model == "" || *diarizer == "" || *setup == (*audio != "") {
		return errors.New("provide an absolute -data, -model, -diarizer, and either -setup or -audio")
	}
	opts := local.Options{Directory: *data, InstanceID: "speakers", Provider: managedruntime.NeMoSpeechCPP, Model: *model, DiarizationModel: *diarizer}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if *setup {
		installer := local.Installer{Completed: func(op managedruntime.Operation) {
			switch op.Kind {
			case "startup":
				fmt.Fprintln(os.Stderr, "Inspected installation")
			case "install":
				fmt.Fprintln(os.Stderr, "Engine ready")
			case "download":
				fmt.Fprintln(os.Stderr, "Model ready", op.Model)
			}
		}}
		return installer.Install(ctx, opts)
	}
	engine, err := local.Open(ctx, opts)
	if errors.Is(err, managedruntime.ErrNotReady) || errors.Is(err, managedruntime.ErrNotInstalled) {
		return errors.New("the runtime is not ready. Run -setup first with the same -data and models")
	}
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, engine.Close()) }()
	transcript, err := engine.TranscribeFileWithOptions(ctx, *audio, local.FileOptions{Diarization: true})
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
