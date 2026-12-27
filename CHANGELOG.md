# Changelog

## 0.1.0 (2026-12-27)


### Features

* expose managed runtime operation waits and preserve active endpoints ([ef01358](https://github.com/tnware/freehand/commit/ef013588bf382400990f0e8b5f4cecc938dc253e))
* extract Freehand speech clients and runtime management ([f008dc7](https://github.com/tnware/freehand/commit/f008dc7a487def33e18bcbfbcc892734cc6b4c4f))


### Bug Fixes

* accept synthesized WAVs with streamed size markers ([1a6c938](https://github.com/tnware/freehand/commit/1a6c9382eb03bf5b71e131d23a12f8c43d668e80))
* preserve file read timeouts and honor cancellation on buffered finals ([2057421](https://github.com/tnware/freehand/commit/205742174dd666dde845a7299b53897eeba7a3e3))
* preserve partial text and failure causes for interrupted requests ([1bfd9d1](https://github.com/tnware/freehand/commit/1bfd9d118e517182572c55a10c0c58f2f75428a2))
* release replay bodies when a redirect is denied ([a78855e](https://github.com/tnware/freehand/commit/a78855eaa49aca057679243dc213dbc3307df407))
* replay buffered requests after a stale pooled connection ([ed26bac](https://github.com/tnware/freehand/commit/ed26bac791d768c56c7f18d54fdc6f1b05566b2f))
* validate speech contracts and protect streamed audio and results ([749addd](https://github.com/tnware/freehand/commit/749addd97005c8a510aac4ab90a6e9beadf6b9e8))

## Changelog

## Unreleased

### Upgrading

- Build `realtime.Options` from the live settings for the selected model. Leave prompt, hotwords, temperature, temperature override, vocabulary, and vocabulary boost at their zero values in `TranscriptionOptions`. For Nemotron, use `Options.Nemotron` for recognition hints and `Options.TranscriptionOptions.NeMo` for live controls. For vLLM, leave the language empty or use `"auto"`. Call `Options.Validate` before starting capture.
- If your settings form reports errors by field, call `speechlanguage.Validate` before `modelprofile.ValidateTranscription`. Model validation now also rejects malformed language values.
- Remove `Accept` from custom headers. The client selects the response format for each operation.
- A zero synthesis speed now selects normal playback (1). Check that your speech server returns a complete, nonempty mono or stereo PCM16 WAV. The client rejects malformed or unsupported audio before returning it for playback. It still accepts WAVs from streaming encoders that mark their sizes as unknown (`0xffffffff`), and fills in the received sizes.
- If you branch on `inference.Error.Kind`, handle `timeout` and `cancelled` when a request ends while its response is still arriving. These cases previously reported `response`. An interrupted file stream still returns the partial text it accepted.
- Stop capture when `WritePCM` returns false, close the input, and check the result of `Wait`. Pool exhaustion fails the session with `realtime.ErrAudioOverflow` because the accepted prefix is incomplete. Never retry that buffer. See the [session lifecycle](realtime/README.md).

### Added

- `inference.Client.TranscribeWAV` for small recordings on a generic endpoint and `pcm.ValidatePCM16WAV` for checking buffered audio.
- `managedruntime.Manager.WaitOperation` and `WaitReady` for awaiting asynchronous work. Canceling the wait leaves the underlying operation running.
- Package guides, executable Go examples, and [sample programs](examples) for file streaming, realtime transcription, speech synthesis, cleanup, and local runtime setup.

### Fixed

- A NeMo final must contain a transcript string. An empty string still represents silence. Typed file streams reject additional transcript data after the final event.
- File uploads can process an early response while sending audio. HTTP request buffers stay valid until the transport closes them. Classified cancellation and deadline errors work with `errors.Is`.
- A server that rejects streaming before a large upload finishes now returns `FileStreamUnsupportedError`. A connection lost in the middle of an event no longer does, so a network failure cannot be mistaken for missing streaming support.
- Model listings and request validation now use the same definitions for each backend and operation.
- A failed removal of an unrelated model preserves the running endpoint. Fresh NeMo installation choices exclude legacy Windows Vulkan and Apple Silicon CPU builds. Existing installations remain recognizable.
