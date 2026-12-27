// Cleanup sends a synthetic English transcript to S1-mini on llama.cpp.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/inference"
	"go.tnw.sh/freehand/modelprofile"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	url := flag.String("url", "", "llama.cpp API base including /v1")
	model := flag.String("model", "", "Loaded S1-mini model")
	allow := flag.Bool("allow-http", false, "Allow unencrypted HTTP")
	flag.Parse()
	if *url == "" || *model == "" {
		return errors.New("provide -url and -model")
	}
	raw := "um please send the notes to sam tomorrow morning"
	// A real host passes its selected and detected languages before attempting cleanup.
	if err := modelprofile.ValidateLanguage(modelprofile.S1Mini, compatibility.PostProcessing, "en", nil); err != nil {
		return err
	}
	system, user, err := modelprofile.BuildS1MiniPrompts(raw, modelprofile.S1MiniOptions{
		Styling: "semi-formal", Structure: "prose", Context: "general",
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	result, err := client.ChatCompletion(ctx, inference.ChatRequest{
		Endpoint: inference.Endpoint{BaseURL: *url, AllowInsecureHTTP: *allow},
		Model:    *model, ModelProfile: modelprofile.S1Mini, CompatibilityProfile: compatibility.LlamaCPP,
		Options:      compatibility.CleanupOptions{DisableReasoning: true},
		SystemPrompt: system, UserPrompt: user,
	})
	if err != nil || result.Text == "" {
		fmt.Println(raw)
		return errors.New("cleanup failed, keeping the original transcript")
	}
	fmt.Println(result.Text)
	return nil
}
