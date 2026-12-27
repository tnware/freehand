# Changelog

## 0.1.0 (2026-12-27)

This is the first standalone release of `go.tnw.sh/freehand`. Go applications can use the speech clients with an existing server or manage a local runtime. ([f008dc7](https://github.com/tnware/freehand/commit/f008dc7a487def33e18bcbfbcc892734cc6b4c4f))

### Features

- Transcribe recordings and files, stream live audio, synthesize speech, and run optional text cleanup. Use `inference.Client.TranscribeWAV` for small recordings on a generic endpoint and `pcm.ValidatePCM16WAV` to check buffered audio.
- Wait for a specific runtime operation with `managedruntime.Manager.WaitOperation` or resolve a running instance with `Manager.WaitReady`. Canceling the wait leaves the underlying operation running. ([ef01358](https://github.com/tnware/freehand/commit/ef013588bf382400990f0e8b5f4cecc938dc253e))
- Package guides, executable Go examples, and [sample programs](examples) cover file streaming, realtime transcription, speech synthesis, cleanup, and local runtime setup.

### Upgrading

If you pinned an earlier commit, check these settings and error handlers before updating.

- **Realtime settings.** Build `realtime.Options` from live settings. Leave prompt, hotwords, temperature, temperature override, vocabulary, and vocabulary boost at their zero values in `TranscriptionOptions`. For Nemotron, use `Options.Nemotron` for recognition hints and `Options.TranscriptionOptions.NeMo` for live controls. For vLLM, leave the language empty or use `"auto"`. Call `Options.Validate` before starting capture.
- **Capture failures.** If `WritePCM` returns false, stop capture, close the input, and check the result of `Wait`. Never retry that buffer because part of it may already be queued. Pool exhaustion fails the session with `realtime.ErrAudioOverflow`. See the [session lifecycle](realtime/README.md).
- **Language validation.** If your settings form reports errors by field, call `speechlanguage.Validate` before `modelprofile.ValidateTranscription`. Model validation now also rejects malformed language values.
- **Custom headers.** Remove `Accept` from custom headers. The client selects the response format for each operation.
- **Speech synthesis.** A speed of zero now selects normal playback (1). The server must return a complete, nonempty mono or stereo PCM16 WAV. For streaming encoders that mark sizes as unknown (`0xffffffff`), the client fills in the received sizes before validating the audio. ([1a6c938](https://github.com/tnware/freehand/commit/1a6c9382eb03bf5b71e131d23a12f8c43d668e80))
- **Error handling.** If you branch on `inference.Error.Kind`, handle `timeout` and `cancelled` when a response is interrupted. These cases previously reported `response`. You can also use `errors.Is` with `context.DeadlineExceeded` and `context.Canceled`. ([2057421](https://github.com/tnware/freehand/commit/205742174dd666dde845a7299b53897eeba7a3e3))

### Bug Fixes

- Model listings and request validation now use the same definitions for each backend and operation. NeMo final events must contain a transcript string, which can be empty for silence. Typed file streams reject additional transcript data after the final event. ([749addd](https://github.com/tnware/freehand/commit/749addd97005c8a510aac4ab90a6e9beadf6b9e8))
- File uploads can process early responses. An explicit rejection of the stream parameter returns `FileStreamUnsupportedError`. A connection lost mid-event leaves accepted text available for recovery without marking streaming as unsupported. Treat that text as provisional. ([1bfd9d1](https://github.com/tnware/freehand/commit/1bfd9d118e517182572c55a10c0c58f2f75428a2))
- Go can retry a buffered request when a stale connection fails before any bytes are sent. Request buffers are cleared after the last reader closes, including when the client denies a redirect. ([ed26bac](https://github.com/tnware/freehand/commit/ed26bac791d768c56c7f18d54fdc6f1b05566b2f), [a78855e](https://github.com/tnware/freehand/commit/a78855eaa49aca057679243dc213dbc3307df407))
- A failed removal of an unrelated model preserves the running endpoint. Fresh NeMo installations exclude legacy Windows Vulkan and Apple Silicon CPU builds. Existing installations remain recognizable.
