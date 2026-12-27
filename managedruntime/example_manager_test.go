package managedruntime_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime"
)

// Set up whisper.cpp and one model, start it, and resolve its endpoint. This
// downloads files, so the documentation shows the code without running it.
func ExampleManager() {
	// This must come first in main. On macOS it supervises child processes.
	if code, handled := managedruntime.RunSupervisor(os.Args); handled {
		os.Exit(code)
	}
	if err := transcribeLocally(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func transcribeLocally() (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	instance := managedruntime.Instance{
		ID: "whisper", Name: "Whisper", Provider: managedruntime.WhisperCPP, Model: "tiny.en",
	}
	manager := managedruntime.NewManager(managedruntime.ManagerOptions{
		Directory: filepath.Join(cache, "my-app"),
		Instances: []managedruntime.Instance{instance},
	})
	defer func() { err = errors.Join(err, manager.Close()) }()

	// Each method returns once its work is accepted. Wait for one step to
	// finish before starting the next.
	request := managedruntime.InstanceRequest{InstanceID: instance.ID}
	for _, step := range []func() error{
		func() error { return manager.Initialize(ctx) },
		func() error { return manager.Install(request) },
		func() error {
			return manager.DownloadModel(managedruntime.ModelRequest{InstanceID: instance.ID, Model: instance.Model})
		},
		func() error { return manager.Start(request) },
	} {
		if err := step(); err != nil {
			return err
		}
		if _, err := manager.WaitOperation(ctx, instance.ID, 0); err != nil {
			return err
		}
	}

	endpoint, err := manager.ResolveFor(instance, compatibility.Transcription)
	if err != nil {
		return err
	}
	// Pass these values to an inference client. The server stops on Close.
	fmt.Println(endpoint.BaseURL, endpoint.Model, endpoint.Contract.CompatibilityProfile)
	return nil
}
