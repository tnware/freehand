package local_test

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/local"
	"go.tnw.sh/freehand/managedruntime"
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
