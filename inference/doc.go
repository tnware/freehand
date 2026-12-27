// Package inference provides an HTTP client for transcription, speech synthesis,
// chat completion, and model and voice discovery.
//
// Create a [Client] with [New] and reuse it across requests. Supply a context
// with a deadline and an [Endpoint] for each call. Keep request data immutable
// until the call returns. The client never follows redirects.
//
// Use [Client.TranscribeWAV] for a small recording on a generic server.
// [Client.Transcribe] adds backend and model profiles, language hints, and
// transcription controls. [Client.TranscribeFile] uploads from a reader and
// can report provisional text as the server processes the file. For live
// audio frames, see [go.tnw.sh/freehand/realtime].
//
// Transcription never triggers [Client.ChatCompletion] automatically. The
// caller decides whether to clean up a transcript and how to recover if
// cleanup fails. Treat audio, prompts, transcripts, and credentials as private.
package inference
