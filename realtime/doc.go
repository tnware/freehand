// Package realtime transcribes live PCM16 audio over NeMo-Speech.cpp, vLLM, and
// llama.cpp WebSocket connections. The application supplies audio and controls
// capture.
//
// # Starting a recording
//
// Choose the server and model profiles in [Options] and call [Open] before
// starting capture. The parent context governs the entire recording. If
// capture cannot start, call [Session.AbortBeforeCapture] to release the
// connection and wait for the session to finish.
//
// Feed [Session.Input] from one producer. Supply raw little-endian PCM16
// at 16 kHz, mono, without a WAV header. Stop capture if WritePCM returns
// false, [Session.Failed] closes, or the parent context is canceled.
//
// # Finishing a recording
//
// For a normal stop, stop the producer, close its [AudioInput], then call
// [Session.Wait]. To abandon a recording, cancel the parent context first
// and follow the same shutdown steps. The session drains queued audio even
// on failure, so waiting before closing the input can block indefinitely.
//
// Display each [Update] as a replacement for the previous snapshot. NeMo can
// finalize individual turns during capture. vLLM and llama.cpp previews remain
// provisional until recording stops. Use a successful [Result] for the complete
// transcript.
package realtime
