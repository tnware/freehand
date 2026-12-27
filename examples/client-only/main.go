// Client-only demonstrates one explicit remote request without runtime management.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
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
	base := flag.String("url", "", "Selected API base URL, including /v1 where applicable")
	model := flag.String("model", "", "Explicit model selection")
	backend := flag.String("backend", "generic", "Explicit backend compatibility profile")
	behavior := flag.String("profile", "generic", "Explicit model behavior profile")
	audio := flag.String("audio", "", "Audio file to transcribe; omitted means metadata-only")
	allowHTTP := flag.Bool("allow-http", false, "Explicitly allow unencrypted HTTP to the selected endpoint")
	stream := flag.Bool("stream", false, "Request streaming transcription and report progress on stderr")
	flag.Parse()
	if *stream && *audio == "" {
		return errors.New("-stream requires -audio")
	}
	if *base == "" {
		return errors.New("provide -url for one selected endpoint")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	// This example uses an unauthenticated endpoint. An application supplies a
	// key from its credential provider in the same snapshot as these settings.
	const key = ""
	if *audio == "" {
		id := compatibility.ID(*backend)
		metadata := client.TestProfileMetadata(ctx, inference.ProfileMetadataRequest{
			Endpoint: inference.Endpoint{BaseURL: *base, AllowInsecureHTTP: *allowHTTP, APIKey: key},
			Model:    *model, CompatibilityProfile: id, Role: compatibility.Transcription,
			HealthPath: compatibility.TranscriptionHealthPath(id, ""),
		})
		if metadata.ErrorKind != "" {
			return fmt.Errorf("metadata request failed (%s)", metadata.ErrorKind)
		}
		fmt.Printf("Metadata available; %d model entries. No inference requested.\n", len(metadata.ModelIDs))
		return nil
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
	var callbacks inference.FileTranscriptionCallbacks
	if *stream {
		callbacks.Delta = func(delta string) { fmt.Fprintf(os.Stderr, "Received %d provisional bytes\n", len(delta)) }
		callbacks.StreamBuffered = func() { fmt.Fprintln(os.Stderr, "Server buffered the response") }
	}
	result, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{
		Endpoint:             inference.Endpoint{BaseURL: *base, AllowInsecureHTTP: *allowHTTP, APIKey: key},
		CompatibilityProfile: compatibility.ID(*backend), ModelProfile: modelprofile.ID(*behavior),
		Model: *model, Filename: filepath.Base(*audio), Size: info.Size(), Reader: file,
		Stream: *stream, Callbacks: callbacks,
	})
	if err != nil {
		// Client errors never include credentials, request data, or server text.
		return fmt.Errorf("transcribe: %w", err)
	}
	// Explicit command output, not a diagnostic log or clipboard operation.
	fmt.Println(result.Text)
	return nil
}
