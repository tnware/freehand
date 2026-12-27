package realtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/pcm"
)

// ErrAudioOverflow means the input pool ran out of frames. A partial recording
// cannot produce a successful result.
var ErrAudioOverflow = errors.New("realtime audio input overflowed")

// MaxTranscriptBytes bounds transcript growth in each session, including previews.
const MaxTranscriptBytes = 256 * 1024
const finalizeTimeout = 30 * time.Second

// Update is a complete presentation snapshot. Committed turns precede the
// current provisional turn. A final replaces that turn's provisional text.
type Update struct {
	// Finalized marks a completed NeMo turn. EventID is empty for legacy
	// finals that cannot be identified across retransmissions. Neither
	// field is set on provisional updates or vLLM and llama.cpp previews.
	Finalized bool
	EventID   string
	// Final is the cumulative text of completed turns.
	Final string
	// Partial is the provisional text following Final.
	Partial string
	// Turn starts at one and advances when a final replaces a preview.
	// Use EventID to identify a completed NeMo turn.
	Turn uint64
}

// Result contains the complete transcript when Err is nil. A successful
// recording of silence can have empty Text. Discard the text on error.
type Result struct {
	Text string
	// Language is the language code parsed from Qwen output, "multilingual"
	// for mixed output, or empty when no recognized header was present.
	Language string
	// Languages holds the distinct locales detected across NeMo turns.
	// The marker "mul" indicates unknown or excess language evidence.
	Languages []string
	// AudioMilliseconds is the duration of audio sent, including final padding.
	AudioMilliseconds int64
	Err               error
}

// Session owns the connection and audio queue for one recording. Obtain a
// session from [Open] or [Client.Open]. The caller owns the input producer.
type Session struct {
	committed    atomic.Bool
	conn         *websocket.Conn
	ctx          context.Context
	cancel       context.CancelFunc
	pipe         *pcm.FramePipe
	failed       chan struct{}
	done         chan struct{}
	result       Result
	backend      compatibility.ID
	modelProfile modelprofile.ID
}

// AudioInput accepts audio from one producer for the lifetime of a session.
type AudioInput interface {
	// WritePCM copies raw 16 kHz mono PCM16 into the bounded queue.
	// On false, stop capture and close the input. Never retry the buffer
	// because a prefix may already be queued. Pool exhaustion fails the
	// session with [ErrAudioOverflow].
	WritePCM([]byte) bool
	// Close pads the last frame with silence and requests finalization
	// after queued audio drains. Stop the producer before calling Close.
	Close()
}

type audioInput struct{ pipe *pcm.FramePipe }

func (a audioInput) WritePCM(input []byte) bool { return a.pipe.WritePCM(input) }
func (a audioInput) Close()                     { a.pipe.Close() }

// Input returns the same producer queue on every call.
func (s *Session) Input() AudioInput { return audioInput{pipe: s.pipe} }

// Done is closed after workers have stopped and the producer's input is drained.
func (s *Session) Done() <-chan struct{} { return s.done }

// Failed closes on a session error so the caller can stop the producer
// and close the input. It remains open on success. Use [Session.Done] to
// observe completion in either case.
func (s *Session) Failed() <-chan struct{} { return s.failed }

// AbortBeforeCapture cancels and joins a session whose producer never started.
func (s *Session) AbortBeforeCapture() { s.cancel(); s.pipe.Close(); <-s.done }

// Wait returns the final result after the caller closes the input and the
// session finishes. It blocks until then, even after cancellation.
func (s *Session) Wait() Result { <-s.done; return s.result }

func (s *Session) writeAudio(ctx context.Context, frame []byte) error {
	if s.backend == compatibility.VLLM || s.backend == compatibility.LlamaCPP {
		return s.writeBase64Audio(ctx, frame)
	}
	return s.conn.Write(ctx, websocket.MessageBinary, frame)
}

func (s *Session) run(key string, publish func(Update), onFailure func()) {
	defer close(s.done)
	defer s.cancel()
	defer s.conn.CloseNow()
	readDone := make(chan Result, 1)
	fail := sync.OnceFunc(func() {
		if onFailure != nil {
			onFailure()
		}
		close(s.failed)
		s.cancel()
	})
	// Retain the request credential only in the response reader, so reflected
	// credentials cannot become captions, deliverable text, or history.
	go func(key string) {
		var result Result
		switch s.backend {
		case compatibility.VLLM:
			result = s.readVLLM(credentialGuard(key), publish)
		case compatibility.LlamaCPP:
			result = s.readLlama(credentialGuard(key), publish)
		default:
			result = s.readNeMo(credentialGuard(key), publish)
		}
		if result.Err != nil {
			fail()
		}
		readDone <- result
	}(key)
	key = ""
	bytes := int64(0)
	var writeErr error
	// Always drain after cancellation until the native producer closes. This
	// releases pooled audio and prevents a full pipe blocking capture shutdown.
	for frame := range s.pipe.Frames() {
		if s.pipe.Exhausted() && writeErr == nil {
			writeErr = ErrAudioOverflow
			fail()
		}
		if s.ctx.Err() == nil && writeErr == nil {
			writeCtx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
			if err := s.writeAudio(writeCtx, frame); err != nil {
				writeErr = errors.New("realtime audio could not be sent")
				fail()
			} else {
				bytes += int64(len(frame))
			}
			cancel()
		}
		s.pipe.Release(frame)
	}
	// Exhaustion can race the last write. The producer has stopped at this point.
	if s.pipe.Exhausted() {
		writeErr = ErrAudioOverflow
		fail()
	}
	timer := time.AfterFunc(finalizeTimeout, s.cancel)
	defer timer.Stop()
	if s.ctx.Err() == nil && writeErr == nil {
		s.committed.Store(true)
		commit := []byte(`{"type":"input_audio_buffer.commit"}`)
		if s.backend == compatibility.VLLM || s.backend == compatibility.LlamaCPP {
			commit = []byte(`{"type":"input_audio_buffer.commit","final":true}`)
		}
		if err := s.conn.Write(s.ctx, websocket.MessageText, commit); err != nil {
			writeErr = errors.New("realtime completion could not be requested")
			fail()
		}
	}
	s.result = <-readDone
	// A rejected response cancels an in-flight writer. Preserve that security
	// classification instead of replacing it with the consequential send error.
	if _, reflected := errors.AsType[credentialReflectionError](s.result.Err); writeErr != nil && !reflected {
		s.result = Result{Err: writeErr}
	}
	s.result.AudioMilliseconds = bytes * 1000 / (pcm.SampleRate * 2)
}
