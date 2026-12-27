// Realtime paces a raw little-endian, 16 kHz mono PCM16 file like a microphone.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
	"go.tnw.sh/freehand/realtime"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	url := flag.String("url", "", "API base including /v1")
	model := flag.String("model", "", "Model loaded by NeMo")
	path := flag.String("pcm", "", "16 kHz mono PCM16 file without a WAV header")
	allow := flag.Bool("allow-http", false, "Allow unencrypted HTTP")
	flag.Parse()
	if *url == "" || *model == "" || *path == "" {
		return errors.New("provide -url, -model and -pcm")
	}
	f, err := os.Open(*path)
	if err != nil {
		return errors.New("could not open PCM input")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size()%2 != 0 {
		return errors.New("expected a nonempty file of whole PCM16 samples")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cfg := realtime.Options{
		BaseURL: *url, AllowInsecureHTTP: *allow, AuthenticationMode: realtime.AuthenticationModeNone,
		CompatibilityProfile: compatibility.NeMoSpeechV1, ModelProfile: modelprofile.Nemotron35,
		Model: *model, Language: "auto",
	}
	text, err := transcribe(ctx, cfg, f)
	if err != nil {
		return err
	}
	fmt.Println(text)
	return nil
}

func transcribe(parent context.Context, cfg realtime.Options, r io.Reader) (string, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	session, err := realtime.Open(ctx, cfg, "", nil)
	if err != nil {
		return "", err
	}
	input := session.Input()
	err = feed(ctx, session, r)
	if err != nil {
		cancel()
	}
	// Join even when capture fails. A partial recording must never be delivered.
	input.Close()
	result := session.Wait()
	if err != nil {
		return "", err
	}
	return result.Text, result.Err
}

func feed(ctx context.Context, s *realtime.Session, r io.Reader) error {
	ticker := time.NewTicker(pcm.FrameMilliseconds * time.Millisecond)
	defer ticker.Stop()
	frame := make([]byte, pcm.FrameBytes)
	defer clear(frame)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.Failed():
			return nil // Wait returns the protocol error.
		case <-ticker.C:
		}
		n, err := io.ReadFull(r, frame)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return errors.New("PCM input failed")
		}
		if n%2 != 0 {
			return errors.New("incomplete PCM16 sample")
		}
		if n > 0 && !s.Input().WritePCM(frame[:n]) {
			return realtime.ErrAudioOverflow
		}
		if err != nil {
			return nil
		}
	}
}
