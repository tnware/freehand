# Changelog

## [0.6.0](https://github.com/tnware/freehand/compare/v0.5.0...v0.6.0) (2026-12-28)


### ⚠ BREAKING CHANGES

* add local realtime dictation and let hosts set installation limits ([#26](https://github.com/tnware/freehand/issues/26))

### Features

* add local realtime dictation and let hosts set installation limits ([#26](https://github.com/tnware/freehand/issues/26)) ([0638959](https://github.com/tnware/freehand/commit/06389597b8c99c04aff06268ae4ae89b3be5443f))

## [0.5.0](https://github.com/tnware/freehand/compare/v0.4.1...v0.5.0) (2026-12-28)


### Features

* simplify local speech setup, transcription and synthesis ([#24](https://github.com/tnware/freehand/issues/24)) ([f841ad6](https://github.com/tnware/freehand/commit/f841ad67677e721810369a6fb453c261ebf57c09))

## [0.4.1](https://github.com/tnware/freehand/compare/v0.4.0...v0.4.1) (2026-12-28)


### Bug Fixes

* speak with the Magpie voice that was chosen ([#22](https://github.com/tnware/freehand/issues/22)) ([ef1e993](https://github.com/tnware/freehand/commit/ef1e9937c0d1ac8b7580f968407adbe82083fdbb))

## [0.4.0](https://github.com/tnware/freehand/compare/v0.3.0...v0.4.0) (2026-12-27)


### Features

* add constants for error kinds ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* say why realtime sessions fail and tidy the runtime API ([#19](https://github.com/tnware/freehand/issues/19)) ([a8ffe07](https://github.com/tnware/freehand/commit/a8ffe074c88d02532d2b9784e1eb7858172c82e1))


### Bug Fixes

* **inference:** list transcription models for the NeMo realtime role ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* **inference:** report server errors in legacy transcription streams ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* **inference:** report unreadable audio files as invalid files ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* **managedruntime:** clear leftovers from interrupted installs and downloads ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* **managedruntime:** never delete files through a link during a catalog refresh ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* **managedruntime:** read every file again when the checksum record is locked ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* **managedruntime:** replace damaged models when they are downloaded again ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* **managedruntime:** stop the engine after Ctrl+C on macOS ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* preserve diarization timelines and keep opening punctuation with the next speaker ([#16](https://github.com/tnware/freehand/issues/16)) ([15d222e](https://github.com/tnware/freehand/commit/15d222e4be78af94881c8c426b11bac9d84492e7))
* **realtime:** keep trailing letters in Qwen previews ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))
* reject API keys with surrounding spaces ([15f351d](https://github.com/tnware/freehand/commit/15f351db94e1b15ca731aad287ecf3298057e369))

## [0.3.0](https://github.com/tnware/freehand/compare/v0.2.0...v0.3.0) (2026-12-27)


### Features

* add speaker diarization and attribution for audio files ([#13](https://github.com/tnware/freehand/issues/13)) ([913d55b](https://github.com/tnware/freehand/commit/913d55bd4432bf34a7eb31f0a1c3629e578e8a0c))


### Bug Fixes

* **managedruntime:** explain failed downloads and engine choices plainly ([0dc91b8](https://github.com/tnware/freehand/commit/0dc91b8bdd4ee5faa3a225b3ba98e971f42236bc))

## [0.2.0](https://github.com/tnware/freehand/compare/v0.1.0...v0.2.0) (2026-12-27)


### Features

* **managedruntime:** offer Vulkan for AMD and Intel graphics ([9755ac9](https://github.com/tnware/freehand/commit/9755ac9de6df2f77a9b3dd7527fc28a07c4d62c3))
* **managedruntime:** run Qwen3-ASR and Voxtral with llama.cpp ([9755ac9](https://github.com/tnware/freehand/commit/9755ac9de6df2f77a9b3dd7527fc28a07c4d62c3))
* **managedruntime:** update llama.cpp to b13171 and whisper.cpp to v1.9.6 ([2ba4711](https://github.com/tnware/freehand/commit/2ba471103845aa443e003606e0cffc26e624b4e4))
* **managedruntime:** update NeMo-Speech.cpp to v0.4.0 ([35c9165](https://github.com/tnware/freehand/commit/35c9165c1b9b3fd0e8aaa9491799643829e385f5))
* support independent local runtime hosts and batch transcription ([#5](https://github.com/tnware/freehand/issues/5)) ([5c4d59b](https://github.com/tnware/freehand/commit/5c4d59b487209308966c933cf8d6b55f03433b4f))
* transcribe with llama.cpp ([1d22fe8](https://github.com/tnware/freehand/commit/1d22fe805b735f4aef5468b8884010ff41c8ea29))


### Bug Fixes

* **managedruntime:** give NeMo a short folder path on Windows ([8eda719](https://github.com/tnware/freehand/commit/8eda71977d44e8cdf1dddb9633b32b89b8582763))
* **managedruntime:** limit progress updates while installing an engine ([5095691](https://github.com/tnware/freehand/commit/509569124f9869c692a011cac7fe4c82954e055b))


### Performance Improvements

* **managedruntime:** stop rereading unchanged files at every start ([d6a8b79](https://github.com/tnware/freehand/commit/d6a8b79d268e8008bbc6793d8ff608d9d4e253dc))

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
