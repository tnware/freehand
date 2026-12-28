// Runtime-only owns an installed runtime without importing an inference client.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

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
	provider := flag.String("provider", "", "Explicit provider ID")
	model := flag.String("model", "", "Explicit installed catalog model ID")
	start := flag.Bool("start", false, "Start the selected installed model; never downloads")
	install := flag.Bool("install", false, "Explicitly install the selected provider's runtime")
	download := flag.Bool("download", false, "Explicitly download the single selected model")
	flag.Parse()

	var instances []managedruntime.Instance
	if *start || *install || *download {
		if !filepath.IsAbs(*data) || *provider == "" || *model == "" {
			return errors.New("setup and startup require an absolute -data, -provider, and -model")
		}
		instances = []managedruntime.Instance{{ID: *id, Name: "Example runtime", Provider: managedruntime.ProviderID(*provider), Model: *model}}
		if err := managedruntime.ValidateInstances(instances); err != nil {
			return errors.New("runtime selection is not qualified")
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	updates := make(chan struct{}, 1)
	manager := managedruntime.NewManager(managedruntime.ManagerOptions{
		Directory: *data, Instances: instances,
		Changed: func(managedruntime.InstanceStatus) {
			select {
			case updates <- struct{}{}:
			default:
			}
		},
	})
	defer func() { result = errors.Join(result, manager.Close()) }()
	if err := manager.Initialize(ctx); err != nil {
		return errors.New("runtime manager initialization failed")
	}
	if len(instances) == 0 {
		for _, provider := range manager.Providers() {
			fmt.Printf("%s (%s), supported=%t\n", provider.ID, provider.Name, provider.Supported)
			for _, model := range provider.Models {
				fmt.Printf("  %s", model.ID)
				for _, contract := range model.Contracts {
					fmt.Printf(" %s", contract.Role)
				}
				fmt.Println()
			}
		}
		return nil
	}
	if _, err := manager.WaitOperation(ctx, *id, 0); err != nil {
		return fmt.Errorf("inspect runtime: %w", err)
	}
	if *install {
		if err := manager.Install(managedruntime.InstanceRequest{InstanceID: *id}); err != nil {
			return err
		}
		if _, err := manager.WaitOperation(ctx, *id, 0); err != nil {
			return fmt.Errorf("install runtime: %w", err)
		}
		fmt.Println("Runtime installed")
	}
	if *download {
		if err := manager.DownloadModel(managedruntime.ModelRequest{InstanceID: *id, Model: *model}); err != nil {
			return err
		}
		if _, err := manager.WaitOperation(ctx, *id, 0); err != nil {
			return fmt.Errorf("download model: %w", err)
		}
		fmt.Println("Model installed")
	}
	if !*start {
		return nil
	}
	if err := manager.Start(managedruntime.InstanceRequest{InstanceID: *id}); err != nil {
		return errors.New("runtime start was not admitted; inspect installation and host requirements")
	}
	if _, err := manager.WaitOperation(ctx, *id, 0); err != nil {
		return fmt.Errorf("start runtime: %w", err)
	}
	lastState := ""
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-updates:
			status := manager.Instances()[0].Status
			if status.State != "running" {
				return errors.New("runtime operation did not complete successfully")
			}
			if status.State != lastState {
				fmt.Printf("Runtime state: %s\n", status.State)
				lastState = status.State
			}
		}
	}
}
