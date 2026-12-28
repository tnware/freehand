package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime"
)

type lookupBackends func(*managedruntime.Manager, managedruntime.ProviderRequest) (managedruntime.BinaryOptions, error)

// Discovery never supplies an inventory or directory, even on a host with
// installed models. Only backends needs a live manager for driver metadata.
func discover(command string, args []string, out, diag io.Writer, lookup lookupBackends) (code int) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(diag)
	var provider string
	if command != "providers" {
		flags.StringVar(&provider, "provider", "", "Runtime provider ID")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || command == "backends" && provider == "" {
		flags.Usage()
		return 2
	}
	m := managedruntime.NewManager(managedruntime.ManagerOptions{})
	defer func() {
		if err := m.Close(); err != nil {
			fmt.Fprintln(diag, err)
			code = 1
		}
	}()
	for _, p := range m.Providers() {
		if provider != "" && string(p.ID) != provider {
			continue
		}
		switch command {
		case "backends":
			if err := m.Initialize(context.Background()); err != nil {
				fmt.Fprintln(diag, err)
				return 1
			}
			options, err := lookup(m, managedruntime.ProviderRequest{Provider: p.ID})
			if err != nil {
				fmt.Fprintln(diag, err)
				return 1
			}
			if err := writeLine(out, options); err != nil {
				return 1
			}
		case "models":
			for _, model := range p.Models {
				if _, err := managedruntime.Qualify(p.ID, model.ID, compatibility.Transcription); err != nil {
					continue
				}
				if err := writeLine(out, entry{p.ID, model.ID, model.Name, p.Supported}); err != nil {
					return 1
				}
			}
		case "providers":
			if err := writeLine(out, entry{p.ID, "", p.Name, p.Supported}); err != nil {
				return 1
			}
		}
		if provider != "" {
			return 0
		}
	}
	if provider != "" {
		fmt.Fprintln(diag, "Unknown provider. Run freehand-transcribe providers.")
		return 2
	}
	return 0
}

type entry struct {
	Provider  managedruntime.ProviderID `json:"provider"`
	Model     string                    `json:"model,omitempty"`
	Name      string                    `json:"name"`
	Supported bool                      `json:"supported"`
}

func writeLine(out io.Writer, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return errors.New("cannot encode output")
	}
	if _, err = out.Write(append(line, '\n')); err != nil {
		return errors.New("cannot write output")
	}
	return nil
}
