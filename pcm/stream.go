package pcm

import (
	"sync"
	"sync/atomic"
)

const (
	// SampleRate is the number of mono samples per second in a live stream.
	SampleRate = 16000
	// FrameMilliseconds is the duration of each frame, including final padding.
	FrameMilliseconds = 20
	// FrameSamples is the number of PCM16 samples in each frame.
	FrameSamples = SampleRate * FrameMilliseconds / 1000
	// FrameBytes is the size of each buffer received from [FramePipe.Frames].
	FrameBytes          = FrameSamples * 2
	streamFrameCapacity = 128
)

// FramePipe turns arbitrary callback buffers into fixed 20 ms PCM frames. All
// storage is allocated up front. One producer writes while one consumer drains
// and releases frames. The producer only copies bytes and uses non-blocking
// channel operations. Construct a pipe with [NewFramePipe] before use.
type FramePipe struct {
	free      chan []byte
	ready     chan []byte
	current   []byte
	used      int
	closed    atomic.Bool
	exhausted atomic.Bool
	once      sync.Once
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

// Exhausted reports whether the pool ever ran out of frames during a write.
// Releasing frames restores capacity but does not reset this flag.
func (p *FramePipe) Exhausted() bool { return p.exhausted.Load() }

// WritePCM copies input without retaining it. False means the pipe is closed
// or exhausted. Cancel the recording on exhaustion. Retrying the buffer can
// duplicate audio because a prefix may already be queued.
func (p *FramePipe) WritePCM(input []byte) bool {
	if p.closed.Load() {
		return false
	}
	for len(input) > 0 {
		if p.current == nil {
			select {
			case p.current = <-p.free:
			default:
				p.exhausted.Store(true)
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
			p.exhausted.Store(true)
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
// must stop before calling Close. Consumers must continue draining and
// releasing frames until [FramePipe.Frames] closes, even on cancellation.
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
