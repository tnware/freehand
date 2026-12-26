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

const MaxTranscriptBytes = 256 * 1024
const finalizeTimeout = 30 * time.Second

// Update is a complete presentation snapshot. Committed turns precede the
// current provisional turn. A final replaces that turn's provisional text.
type Update struct {
	// Finalized marks a completed NeMo turn. EventID is empty for legacy
	// finals that cannot be identified across retransmissions. Neither
	// field is set on provisional updates or vLLM previews.
	Finalized bool
	EventID   string
	Final     string
	Partial   string
	Turn      uint64
}

// Result contains authoritative final text only. An Err means no deliverable text.
type Result struct {
	Text              string
	Language          string
	Languages         []string
	AudioMilliseconds int64
	Err               error
}

// Session owns one configured realtime connection and a bounded PCM16 input
// pipe. The host owns the input producer: stop it and close Input() on success,
// cancellation, or Failed. Canceling the parent context stops network work;
// Wait completes only after the producer has closed and queued audio is drained.
// Done and Failed expose receive-only notifications.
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

// AudioInput is the producer side of a session. Stop the producer before Close.
// A false WritePCM means input was rejected or exhausted; do not retry a prefix.
// Close requests finalization after queued audio is consumed.
type AudioInput interface {
	WritePCM([]byte) bool
	Close()
}

type audioInput struct{ pipe *pcm.FramePipe }

func (a audioInput) WritePCM(input []byte) bool { return a.pipe.WritePCM(input) }
func (a audioInput) Close()                     { a.pipe.Close() }

// Input exposes only the producer capability, never the session's frame reader.
func (s *Session) Input() AudioInput { return audioInput{pipe: s.pipe} }

// Done is closed after workers have stopped and the producer's input is drained.
func (s *Session) Done() <-chan struct{} { return s.done }

// Failed is closed when the host must stop its input producer after a failure.
func (s *Session) Failed() <-chan struct{} { return s.failed }

// AbortBeforeCapture cancels and joins a session whose producer never started.
func (s *Session) AbortBeforeCapture() { s.cancel(); s.pipe.Close(); <-s.done }

// Wait joins workers and returns final text or a bounded, non-content-bearing error.
func (s *Session) Wait() Result { <-s.done; return s.result }

func (s *Session) writeAudio(ctx context.Context, frame []byte) error {
	if s.backend == compatibility.VLLM {
		return s.writeVLLMAudio(ctx, frame)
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
		if s.backend == compatibility.VLLM {
			result = s.readVLLM(credentialGuard(key), publish)
		} else {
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
	timer := time.AfterFunc(finalizeTimeout, s.cancel)
	defer timer.Stop()
	if s.ctx.Err() == nil && writeErr == nil {
		s.committed.Store(true)
		commit := []byte(`{"type":"input_audio_buffer.commit"}`)
		if s.backend == compatibility.VLLM {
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
		s.result.Err = writeErr
	}
	s.result.AudioMilliseconds = bytes * 1000 / (pcm.SampleRate * 2)
}
