// Package inference provides an HTTP client for transcription, speaker
// diarization, speech synthesis, chat completion, and model and voice discovery.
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
// # Speaker labels and activity
//
// For a transcript with speaker labels, use [Client.TranscribeFile] with
// [FileTranscriptionRequest.Diarization] enabled and Stream left false.
// After a successful call, use [TranscriptionResult.Text] if
// [TranscriptionResult.Diarization] is nil. A plain transcript has no
// word timings to align later.
//
// For time ranges alone, [Client.DiarizeFile] makes a separate upload.
// Use [go.tnw.sh/freehand/diarization.Align] to combine the activity with
// timed words or segments you already have for the same recording.
//
// # Text cleanup
//
// Transcription never triggers [Client.ChatCompletion] automatically. The
// caller decides whether to clean up a transcript and how to recover if
// cleanup fails. Treat audio, prompts, transcripts, and credentials as private.
package inference
