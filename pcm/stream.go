package pcm

import (
	"sync"
	"sync/atomic"
)

const (
	// SampleRate is the PCM16 mono rate used by the qualified realtime protocols.
	SampleRate          = 16000
	FrameMilliseconds   = 20
	FrameSamples        = SampleRate * FrameMilliseconds / 1000
	FrameBytes          = FrameSamples * 2
	streamFrameCapacity = 128
)

// FramePipe turns arbitrary callback buffers into fixed 20 ms PCM frames. All
// storage is allocated up front. One producer writes while one consumer drains
// and releases frames. The producer only copies bytes and uses non-blocking
// channel operations. Construct a pipe with NewFramePipe; its zero value is invalid.
type FramePipe struct {
	free    chan []byte
	ready   chan []byte
	current []byte
	used    int
	closed  atomic.Bool
	once    sync.Once
}

// NewFramePipe allocates a bounded pool of 128 frames (2.56 seconds).
func NewFramePipe() *FramePipe {
	p := &FramePipe{
		free:  make(chan []byte, streamFrameCapacity),
		ready: make(chan []byte, streamFrameCapacity),
	}
	for range streamFrameCapacity {
		p.free <- make([]byte, FrameBytes)
	}
	return p
}

// Frames yields borrowed frames. Release each frame exactly once after use.
func (p *FramePipe) Frames() <-chan []byte { return p.ready }

// WritePCM copies input without retaining it. False means the pipe is closed or
// exhausted; an input prefix may already be queued. The host must cancel on
// exhaustion rather than retrying the same input and duplicating audio.
func (p *FramePipe) WritePCM(input []byte) bool {
	if p.closed.Load() {
		return false
	}
	for len(input) > 0 {
		if p.current == nil {
			select {
			case p.current = <-p.free:
			default:
				return false
			}
			p.used = 0
		}
		n := copy(p.current[p.used:], input)
		p.used += n
		input = input[n:]
		if p.used != len(p.current) {
			continue
		}
		select {
		case p.ready <- p.current:
			p.current = nil
			p.used = 0
		default:
			return false
		}
	}
	return true
}

// Release zeroes a complete frame from Frames before returning it to the pool.
// The caller must not access the frame after Release or release a foreign slice.
func (p *FramePipe) Release(frame []byte) {
	clear(frame)
	select {
	case p.free <- frame[:FrameBytes]:
	default:
		// Every released frame originated in this pool. A full free queue means
		// the pipe has already been closed and all storage has been returned.
	}
}

// Close ends input and pads an incomplete final frame with silence. The producer
// must stop before calling Close: Close must not race WritePCM. Consumers must
// continue draining and releasing frames until Frames closes, even on cancellation.
func (p *FramePipe) Close() {
	p.once.Do(func() {
		p.closed.Store(true)
		if p.current != nil && p.used > 0 {
			clear(p.current[p.used:])
			p.ready <- p.current
			p.current = nil
			p.used = 0
		}
		close(p.ready)
	})
}
