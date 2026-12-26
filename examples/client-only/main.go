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
	flag.Parse()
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
		metadata := client.TestMetadata(ctx, inference.MetadataRequest{Endpoint: inference.Endpoint{BaseURL: *base, AllowInsecureHTTP: *allowHTTP, APIKey: key, Headers: nil}, HealthPath: "", Model: *model})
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
	result, err := client.TranscribeFile(ctx, inference.FileTranscriptionRequest{Endpoint: inference.Endpoint{BaseURL: *base, AllowInsecureHTTP: *allowHTTP, APIKey: key, Headers: nil}, Model: *model, Language: "", Filename: filepath.Base(*audio), Size: info.Size(), Reader: file, Stream: false, Callbacks: inference.FileTranscriptionCallbacks{}, CompatibilityProfile: compatibility.ID(*backend), ModelProfile: modelprofile.ID(*behavior)})
	if err != nil {
		return errors.New("transcription request failed")
	}
	// Explicit command output, not a diagnostic log or clipboard operation.
	fmt.Println(result.Text)
	return nil
}
