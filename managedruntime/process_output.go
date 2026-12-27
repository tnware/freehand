package managedruntime

import (
	"errors"
	"strings"
	"time"
)

// OutputRequest selects a runtime's private output. Set After to zero for the
// first read, then use Next from the previous [OutputSnapshot].
type OutputRequest struct {
	// InstanceID selects the instance.
	InstanceID string `json:"instanceID"`
	// After is the position to read from.
	After uint64 `json:"after"`
}

// OutputChunk contains display text from stdout or stderr. Timestamp is in
// Unix milliseconds. A chunk may contain a partial line or several lines.
type OutputChunk struct {
	// Sequence increases with every chunk from an instance.
	Sequence uint64 `json:"sequence"`
	// Timestamp is when the text arrived.
	Timestamp int64 `json:"timestamp"`
	// Stream is "stdout" or "stderr".
	Stream string `json:"stream"`
	// Text is the output with terminal control codes removed.
	Text string `json:"text"`
}

// OutputSnapshot holds the retained output after the requested cursor.
// When Truncated is true, discard previously displayed text before appending
// Chunks. Treat Next as an opaque cursor scoped to the instance.
type OutputSnapshot struct {
	// Enabled means the host has allowed reads.
	Enabled bool `json:"enabled"`
	// Chunks is the new output, oldest first.
	Chunks []OutputChunk `json:"chunks"`
	// Next is the position for the next read.
	Next uint64 `json:"next"`
	// Truncated means earlier output is no longer available.
	Truncated bool `json:"truncated"`
}
type processOutput struct {
	enabled bool
	chunks  []OutputChunk
	bytes   int
	next    uint64
	floor   uint64
	// Decoder state is per stream and survives writes until clear/next launch.
	decoder [2]processDisplayDecoder
}

func (b *processOutput) clear() {
	b.chunks = nil
	b.bytes = 0
	// Reserve a reset cursor even if the viewer consumed every prior chunk.
	// The next read must invalidate its old text before new output arrives.
	b.next++
	b.floor = b.next
	b.decoder = [2]processDisplayDecoder{}
}

// outputAccess never uses operation admission: viewers work during startup.
// Lock order remains manager -> worker; no output enters status or callbacks.
func (m *Manager) outputAccess(id string, f func(*worker)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.initErr != nil {
		return ErrNotReady
	}
	w := m.workers[id]
	if w == nil {
		return errors.New("choose an existing managed runtime instance")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return ErrNotReady
	}
	f(w)
	return nil
}

// EnableProcessOutput authorizes reads of the bounded private runtime tail.
// Output may contain sensitive text and paths; this is not redaction.
func (m *Manager) EnableProcessOutput(r InstanceRequest) error {
	return m.outputAccess(r.InstanceID, func(w *worker) { w.output.enabled = true })
}

// DisableProcessOutput revokes reads but retains the bounded private tail.
func (m *Manager) DisableProcessOutput(r InstanceRequest) error {
	return m.outputAccess(r.InstanceID, func(w *worker) { w.output.enabled = false })
}

// ClearProcessOutput discards retained text and resets the cursor without
// changing read access. New output can accumulate immediately.
func (m *Manager) ClearProcessOutput(r InstanceRequest) error {
	return m.outputAccess(r.InstanceID, func(w *worker) { w.output.clear() })
}

// ReadProcessOutput returns a bounded snapshot, including during startup.
// When access is disabled, Enabled is false and no text is returned. Call
// [Manager.EnableProcessOutput] before reading sensitive output.
func (m *Manager) ReadProcessOutput(r OutputRequest) (OutputSnapshot, error) {
	out := OutputSnapshot{Chunks: []OutputChunk{}}
	err := m.outputAccess(r.InstanceID, func(w *worker) {
		b := &w.output
		out.Enabled = b.enabled
		out.Next = b.next
		out.Truncated = r.After < b.floor || r.After > b.next
		if !b.enabled {
			return
		}
		for _, c := range b.chunks {
			if c.Sequence > r.After || r.After > b.next {
				out.Chunks = append(out.Chunks, c)
			}
		}
	})
	return out, err
}
func (w *worker) appendProcessOutput(launch uint64, stream string, p []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || launch != w.outputLaunch {
		return
	}
	b := &w.output
	index := 0
	if stream == "stderr" {
		index = 1
	} else if stream != "stdout" {
		return
	}
	for len(p) > 0 {
		n := len(p)
		if n > 4096 {
			n = 4096
		}
		text := b.decoder[index].write(p[:n])
		p = p[n:]
		if text == "" {
			continue
		}
		// Invalid UTF-8 replacement and completed pending CSI may expand input.
		// Evict only whole chunks, each containing complete display tokens.
		for len(text) > 0 {
			size := processDisplayChunkSize(text, 4096)
			part := strings.Clone(text[:size])
			text = text[size:]
			b.next++
			for len(b.chunks) > 0 && (b.bytes+len(part) > outputLimit || len(b.chunks) >= 1024) {
				b.bytes -= len(b.chunks[0].Text)
				b.floor = b.chunks[0].Sequence
				copy(b.chunks, b.chunks[1:])
				b.chunks[len(b.chunks)-1] = OutputChunk{}
				b.chunks = b.chunks[:len(b.chunks)-1]
			}
			b.chunks = append(b.chunks, OutputChunk{Sequence: b.next, Timestamp: time.Now().UnixMilli(), Stream: stream, Text: part})
			b.bytes += len(part)
		}
	}
}
