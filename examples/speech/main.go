// Speech writes a single synthesized recording to a new file.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"go.tnw.sh/freehand/inference"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	url := flag.String("url", "", "Generic speech API base including /v1")
	model := flag.String("model", "", "Selected model")
	voice := flag.String("voice", "", "Provider voice ID")
	out := flag.String("out", "", "New output WAV path")
	allow := flag.Bool("allow-http", false, "Allow unencrypted HTTP")
	flag.Parse()
	if *url == "" || *model == "" || *voice == "" || *out == "" {
		return errors.New("provide -url, -model, -voice and -out")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := inference.New()
	defer client.CloseIdleConnections()
	audio, err := client.SynthesizeSpeech(ctx, inference.SpeechRequest{
		Endpoint: inference.Endpoint{BaseURL: *url, AllowInsecureHTTP: *allow},
		Model:    *model, Voice: *voice, Input: "Welcome to Freehand.",
	})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("provide a new writable output path")
	}
	_, err = f.Write(audio)
	return errors.Join(err, f.Close())
}
