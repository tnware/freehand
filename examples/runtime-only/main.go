// Runtime-only owns an installed runtime without importing an inference client.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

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
	flag.Parse()

	var instances []managedruntime.Instance
	if *start {
		if *data == "" || *provider == "" || *model == "" {
			return errors.New("starting requires -data, -provider, and -model")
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
	if !*start {
		for _, provider := range manager.GetProviders() {
			fmt.Printf("%s: supported=%t, catalog entries=%d\n", provider.Name, provider.Supported, len(provider.Models))
		}
		return nil
	}
	if err := manager.Start(managedruntime.InstanceRequest{InstanceID: *id}); err != nil {
		return errors.New("runtime start was not admitted; inspect installation and host requirements")
	}
	lastState := ""
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-updates:
			status := manager.GetInstances()[0].Status
			if status.Operation.Outcome == "failed" || status.Operation.Outcome == "cancelled" {
				return errors.New("runtime operation did not complete successfully")
			}
			if status.State != lastState {
				fmt.Printf("Runtime state: %s\n", status.State)
				lastState = status.State
			}
		}
	}
}
