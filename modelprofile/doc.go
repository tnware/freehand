// Package modelprofile describes how a model behaves for a particular
// operation and server protocol. A profile ID such as [Qwen3ASR] selects
// rules in this library. The model name sent to the server is a separate
// value chosen by the deployment.
//
// Use [Profiles] to list the choices for one backend and role. Use [Resolve]
// to check a selection and inspect the capabilities that both the server and
// model support. Resolve each role separately. A file transcription option
// may be unavailable during a live session.
//
// # Checking settings
//
// [PrepareTranscription], [PrepareSpeech], and [PrepareCleanup] apply the
// same option checks as the HTTP clients without sending a request. For
// realtime sessions use Options.Validate in [go.tnw.sh/freehand/realtime].
// None of these checks contacts a server or verifies an installed model.
//
// # Optional cleanup
//
// To use [S1Mini], check the input language with [ValidateLanguage], then
// call [BuildS1MiniPrompts] and send the resulting messages in a separate
// chat request. S1-mini assumes English when the language is unknown.
// The host decides whether to run cleanup and how to recover on failure.
package modelprofile
