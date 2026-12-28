// Package freehand is a guide to transcription, speaker diarization, speech
// synthesis, text cleanup, and local runtime management. Import the packages
// you need. The root has no initialization or client of its own.
//
// # Choosing a client
//
// Use [go.tnw.sh/freehand/inference] for a complete recording, text cleanup,
// or speech synthesis. Client.TranscribeWAV takes a small in-memory WAV.
// Client.TranscribeFile reads from an io.Reader and can report partial text
// while a server processes the file. A nil error means the text is complete.
//
// For live capture, use [go.tnw.sh/freehand/realtime]. Supply mono 16 kHz
// PCM16 frames, stop the producer before finishing the session, and wait for
// the final result before delivering text. [go.tnw.sh/freehand/pcm] provides
// framing and WAV helpers. The application owns capture and playback.
//
// # Identifying speakers in a recording
//
// To request a transcript with speaker labels, enable Diarization on
// FileTranscriptionRequest and leave streaming off. For speaker activity
// alone, use Client.DiarizeFile. Each call uploads the recording once.
//
// Use [go.tnw.sh/freehand/diarization] to work offline. Group builds turns
// from labeled words or segments. Align matches timed words or segments to
// separate speaker activity from the same recording.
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
// For a single installation, [go.tnw.sh/freehand/local] provides explicit
// setup, file transcription, speaker labels, live dictation and synthesis.
// For multiple instances, [go.tnw.sh/freehand/managedruntime] can install
// supported engines, acquire models, and start and stop instances. Use the
// local package to prepare speech and realtime requests for those instances.
// Both require managedruntime.RunSupervisor at the start of main, before parsing flags.
// Applications connecting to an existing endpoint can skip runtime management.
//
// The host controls consent, credentials, deadlines, storage, and what to do
// with a result. Transcription does not automatically send text for cleanup.
package freehand
