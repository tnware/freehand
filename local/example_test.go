package local_test

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/local"
	"go.tnw.sh/freehand/managedruntime"
	"go.tnw.sh/freehand/realtime"
)

// This executable example is compiled only. It requires a selected installation.
func ExampleOpen() {
	// Put this dispatch first in main, before parsing flags.
	if code, handled := managedruntime.RunSupervisor(os.Args); handled {
		os.Exit(code)
	}
	if len(os.Args) != 3 {
		return
	}
	result, err := transcribe(context.Background(), os.Args[1], os.Args[2], os.Args[2] == "-setup")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	if os.Args[2] != "-setup" {
		fmt.Println(result.Text)
	}
}

func transcribe(ctx context.Context, dir, path string, setup bool) (result inference.TranscriptionResult, err error) {
	opts := local.Options{Directory: dir, Provider: managedruntime.NeMoSpeechCPP, Model: "parakeet-tdt"}
	if setup {
		return result, local.Install(ctx, opts)
	}
	engine, err := local.Open(ctx, opts)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, engine.Close()) }()
	return engine.TranscribeFile(ctx, path)
}

// Start a recording on an installed realtime model. The application provides
// the microphone and stops producing frames before closing the input.
func ExampleEngine_OpenRealtime() {
	record := func(ctx context.Context, engine *local.Engine, frames <-chan []byte, publish func(realtime.Update)) (string, error) {
		session, err := engine.OpenRealtime(ctx, local.RealtimeOptions{}, publish)
		if err != nil {
			return "", err
		}
		input := session.Input()
	capture:
		for {
			select {
			case <-ctx.Done():
				break capture
			case <-session.Failed():
				break capture
			case frame, ok := <-frames:
				// Frames contain mono PCM16 at 16 kHz.
				if !ok || !input.WritePCM(frame) {
					break capture
				}
			}
		}
		input.Close()
		result := session.Wait()
		return result.Text, result.Err
	}
	_ = record
}
