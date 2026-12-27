// Package freehand is a guide to the speech clients and local runtime manager
// in this module. Import the packages you need. The root has no initialization
// or client of its own.
//
// # Choosing a client
//
// Use [go.tnw.sh/freehand/inference] for a complete recording, text cleanup,
// or speech synthesis. Client.TranscribeWAV takes a small in-memory WAV.
// Client.TranscribeFile reads from an io.Reader and can report partial text
// while a server processes the file. Keep the returned result only on success.
//
// For live capture, use [go.tnw.sh/freehand/realtime]. Supply mono 16 kHz
// PCM16 frames, stop the producer before finishing the session, and wait for
// the final result before delivering text. [go.tnw.sh/freehand/pcm] provides
// framing and WAV helpers. The application owns capture and playback.
//
// # Choosing a server and model
//
// Select a server protocol with [go.tnw.sh/freehand/compatibility] and model
// behavior with [go.tnw.sh/freehand/modelprofile]. Resolve them for the
// operation you intend to perform. For example, Qwen3-ASR on vLLM accepts a
// language hint for files and detects the language automatically for live
// audio. [go.tnw.sh/freehand/speechlanguage] defines shared language values.
// A server's model list alone cannot establish which controls work.
//
// # Running locally
//
// If the application owns the server process, [go.tnw.sh/freehand/managedruntime]
// can install supported engines, acquire models, and start and stop instances.
// Call managedruntime.RunSupervisor at the start of main, before parsing flags.
// Applications connecting to an existing endpoint can skip runtime management.
//
// The host controls consent, credentials, deadlines, storage, and what to do
// with a result. Transcription does not automatically send text for cleanup.
package freehand
