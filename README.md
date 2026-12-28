# Freehand for Go

Transcribe audio, label speakers, stream microphone frames, synthesize speech, or clean up text from Go. Connect to a compatible server or manage a supported local runtime. The [Freehand desktop app](https://github.com/tnware/freehand-stt) is a separate project.

The module is `go.tnw.sh/freehand` and requires Go 1.27. Its API is under development. Pin a [tagged version](https://github.com/tnware/freehand/releases) or a specific commit for unreleased changes.

## Try it without a speech server

From a checkout, run the examples for speaker labels, files, cleanup, speech, and live audio. They use synthetic data and local HTTP fixtures. No credentials, recordings, or model downloads are needed.

```sh
go test -v -run '^Example' ./diarization ./inference ./realtime
```

Start with [a labeled transcript](inference/example_transcribe_file_test.go) for a single upload or [speaker activity](inference/example_diarize_file_test.go) for time ranges alone. If you already have timed words, see [how to align them with speaker activity](diarization/example_align_test.go).

## API documentation

Browse the [published Go documentation](https://pkg.go.dev/go.tnw.sh/freehand) or run this in the checkout to see local edits and executable examples in your browser.

```sh
go doc -http ./diarization
```

Go starts a local documentation server and may download the renderer on first use. Stop it with Ctrl+C. Use `go doc -http .` for the module guide or `go doc -http ./inference Client.TranscribeFile` for a specific method. Omit `-http` for terminal output.

## Packages

| Package | Responsibility |
| --- | --- |
| [`inference`](https://pkg.go.dev/go.tnw.sh/freehand/inference) | Transcribe files, request speaker activity, synthesize speech, send chat requests, or discover models and voices. |
| [`diarization`](https://pkg.go.dev/go.tnw.sh/freehand/diarization) | Align timed transcripts with speaker activity, correct turns, and format the result offline. |
| [`realtime`](https://pkg.go.dev/go.tnw.sh/freehand/realtime) | Stream live audio and receive provisional and final transcripts. |
| [`local`](https://pkg.go.dev/go.tnw.sh/freehand/local) | Set up a selected installation, transcribe files, label speakers, dictate live and synthesize speech with one owned process. |
| [`managedruntime`](https://pkg.go.dev/go.tnw.sh/freehand/managedruntime) | Install engines, acquire models, and start and stop local servers. |
| [`compatibility`](https://pkg.go.dev/go.tnw.sh/freehand/compatibility) | Check which operations and options a server protocol supports. |
| [`modelprofile`](https://pkg.go.dev/go.tnw.sh/freehand/modelprofile) | Check how a model works with the selected server and operation. |
| [`pcm`](https://pkg.go.dev/go.tnw.sh/freehand/pcm) | Frame PCM audio and create or validate WAV files. |
| [`speechlanguage`](https://pkg.go.dev/go.tnw.sh/freehand/speechlanguage) | Validate language choices and combine detected languages. |

Clients can be imported without runtime management. Runtime management can be used with another inference client. The root package documents the module and has no runtime initialization.

The host owns microphone capture, playback, credentials and coherent request snapshots, preferences and persistence, UI, consent, cleanup fallback, history, and text delivery. This module has no Wails, SQLite, capture-device, hotkey, clipboard, or insertion dependency. Local execution currently uses owned child processes; an in-process inference backend is not implemented.

## Install

From a project with a `go.mod`, add the package you need. For completed transcription, file streaming, text cleanup, and speech synthesis, use the inference client.

```sh
go get go.tnw.sh/freehand/inference@latest
```

For a streaming session, use `go get go.tnw.sh/freehand/realtime@latest`. For offline speaker grouping and alignment, use `go get go.tnw.sh/freehand/diarization@latest`. Go records the selected revision in your module. Replace `latest` with a tag or commit to select a specific version. Speaker support starts with `v0.3.0`.

## Client use

For a generic OpenAI-compatible transcription endpoint, pass your request context, endpoint, model ID and WAV bytes directly.

```go
client := inference.New()
defer client.CloseIdleConnections()

endpoint := inference.Endpoint{BaseURL: baseURL, APIKey: apiKey}
result, err := client.TranscribeWAV(ctx, endpoint, model, wav)
```

This shortcut selects the generic server and model profiles. For a specific server or model, use the full request below. Do not infer a contract from a model name, URL, or `/models` response.

```go
import (
    "go.tnw.sh/freehand/compatibility"
    "go.tnw.sh/freehand/inference"
    "go.tnw.sh/freehand/modelprofile"
)
```

With a request context and WAV bytes supplied by your application, call the client directly.

```go
client := inference.New()
defer client.CloseIdleConnections()

result, err := client.Transcribe(ctx, inference.TranscriptionRequest{
    Endpoint: inference.Endpoint{BaseURL: baseURL, APIKey: apiKey},
    CompatibilityProfile: compatibility.Generic,
    ModelProfile: modelprofile.Generic,
    Model: model,
    WAV: wav,
})
```

`baseURL` includes the API prefix, such as `https://speech.example/v1`; request routes are appended to it. Supply a request context with a deadline. Capture endpoint, model, options, headers, and credentials together before starting work. Keep credentials in the host's credential store and pass only the active request snapshot. `AllowInsecureHTTP` must be explicitly enabled for any HTTP endpoint, including localhost. `inference.New` and `NewWithHTTPClient` always deny redirects; the latter copies client configuration while sharing its concurrency-safe transport. Custom headers cannot override authentication or protocol-owned headers. Do not log request or response content, headers, credentials, or raw transport errors. `inference.Error.DiagnosticKind` exposes a bounded classification.

`Transcribe` accepts at most 8 MiB of WAV input. `TranscribeFile` streams from a caller-owned `io.Reader`, and the caller closes it. If reads can block, the host must arrange for cancellation to unblock them; context cancellation cannot interrupt an arbitrary reader. Upload and response callbacks can run concurrently and must return promptly. Speech synthesis defaults to speed 1 and checks for a complete, nonempty mono or stereo PCM16 WAV before returning up to 32 MiB for host-owned playback. Treat partial text as provisional until the call returns without an error.

Read the [upgrade notes](UPGRADING.md) before moving to a new version. The [realtime lifecycle](realtime/README.md) covers shutdown and recovery.

`TestMetadata` and voice discovery inspect metadata only. They do not establish that arbitrary inventory models support inference. Generic compatibility is a baseline wire contract, not a promise about every OpenAI-compatible deployment.

## Speaker labels and activity

Use [`diarization.Group`](diarization/group.go) with words or segments from any
recognizer. Supply the authoritative text to preserve punctuation and spacing.
The [alignment example](diarization/example_align_test.go) combines separately timed
words and speaker activity. Give both inputs the same nonempty recording key
and time origin. Use one speaker ID namespace per recording. The key is a
caller assertion, not a fingerprint. Silence, conflicting overlaps and missing
times produce no new attribution. Existing labels are preserved.

- **Combined recognition** uses `Client.TranscribeFile` with
  `FileTranscriptionRequest.Diarization` enabled and streaming off. Check
  `modelprofile.Resolve` for `Capabilities.FileDiarization` on the selected
  transcription profile. With NeMo-Speech.cpp v0.4.0 choose
  `compatibility.NeMoSpeechV1` and `modelprofile.Nemotron35` or
  `modelprofile.ParakeetTDT` on a server with an ASR diarizer. The request
  sends one WAV file and asks for speaker-tagged words. On success check
  `result.Diarization` before using it. Missing labels or words that cannot
  be matched to the text leave the plain transcript available. Word spans
  describe transcript coverage and can include pauses.
- **Standalone segmentation** uses `Client.DiarizeFile` with
  `compatibility.NeMoSpeechV1` and the profile matching the diarizer on the
  server: `modelprofile.Nemotron3Diarization` for up to eight speakers or
  `modelprofile.Sortformer` for up to four. `Profile.MaxSpeakers` reports the
  limit, and a response beyond it is rejected. This separate, explicit upload
  returns measured, possibly overlapping intervals. Neither client call
  invokes the other. A plain transcription has no word timings, so calling
  both methods does not by itself supply the inputs to `diarization.Align`.
  Use combined recognition for labels or bring timed units from another source.
- **Local edits** use `Rename` with a result-local ID, `Reassign` with a turn
  index, and `ResetAssignments`. Empty names restore defaults. Corrections
  keep turn indices, original attribution, measured intervals and source text
  intact. Format `WordsOnly`, `WhoSpokeWhen` or `Combined` with optional
  timestamps. Clone before editing across ownership boundaries.

With `local`, set `Options.DiarizationModel` before setup and opening. Use `engine.TranscribeFileWithOptions(ctx, path, local.FileOptions{Diarization: true})` for files that need labels. A missing companion rejects that request before upload. See the [speakers example](examples/speakers/main.go).

For a managed NeMo instance, explicitly download one optional companion and
select it as `Instance.DiarizationModel`. `nemotron-3-diarization` is
recommended for new setups. `sortformer` remains available, and an existing
selection never changes on its own. Start the instance with its transcription
model. One companion loads at a time. Selection changes invalidate the earlier
endpoint. The same process supports integrated labels and standalone
activity. Use `ResolveFor` with `compatibility.Diarization` for the latter. See the
[pinned API and acquisition notes](managedruntime/testdata/nemo-diarization-source.md).

## Cleanup and host workflows

Transcription never automatically invokes text cleanup. The host decides whether to run a second inference request, selects its settings, and owns timeout policy, raw-text recovery, history, and delivery. The desktop app implements that workflow outside this module.

The optional S1-mini helper in `modelprofile` owns only the trained system instruction, permitted control vocabulary, and prompt formatting. `inference.ChatCompletion` supplies the request mechanism, and `managedruntime` can own a selected local llama.cpp process. Importing or using speech transcription does not opt the caller into cleanup. A host may use these text inference primitives independently or supply its own cleanup implementation.

## Local engines

`managedruntime` installs and runs pinned local engines. Nothing is downloaded until the host asks for it.

| Engine | Used for | Windows x64 | macOS |
| --- | --- | --- | --- |
| NeMo-Speech.cpp | Transcription, realtime, speaker labels, speech | Yes | 13.3 or later |
| llama.cpp | Transcription, realtime, cleanup | Yes | 13.3 or later |
| whisper.cpp | Transcription | Yes | No |

Use `go get go.tnw.sh/freehand/local` for a single local installation. Every executable using `local` or `managedruntime` must put this dispatch at the start of `main`, before parsing flags or starting application services.

```go
if code, handled := managedruntime.RunSupervisor(os.Args); handled {
    os.Exit(code)
}
```

The following function uses an absolute, host-owned data directory and a model explicitly selected by the application. Call it once with `setup` enabled to install the pinned engine and model. Later calls with `setup` disabled start offline. For a batch, keep the engine open across requests.

```go
func transcribe(ctx context.Context, dir, path string, setup bool) (text string, err error) {
    opts := local.Options{
        Directory: dir, Provider: managedruntime.NeMoSpeechCPP, Model: "parakeet-tdt",
    }
    if setup {
        return "", local.Install(ctx, opts)
    }
    engine, err := local.Open(ctx, opts)
    if err != nil {
        return "", err
    }
    defer func() { err = errors.Join(err, engine.Close()) }()
    result, err := engine.TranscribeFile(ctx, path)
    if err != nil {
        return "", err
    }
    return result.Text, nil
}
```

`Open` uses its context for startup. Each request takes its own context. `Close` cancels active requests and stops the engine. A missing installation matches `managedruntime.ErrNotInstalled`. Use `local.Installer{Backend: "cpu", OpenArtifact: source}.Install(ctx, opts)` to choose the binary or supply an offline source. Use the same directory and instance ID for setup and use. The ID defaults to the provider ID.

To load Magpie alongside a NeMo transcription model, set `opts.SpeechModel = "magpie-tts"` for setup and startup. Supply the original voice name to `engine.SynthesizeSpeech(ctx, local.SpeechRequest{Input: text, Voice: "John", Language: "en-US"})`. The engine applies the installed revision's voice mapping automatically and returns PCM16 WAV bytes. Playback belongs to the caller.

For live dictation, set `Realtime: true` on `local.Options` during setup and startup. Select `nemotron-3.5` on NeMo or `voxtral-mini-realtime` on llama.cpp. The latter only supports live input. Call `engine.OpenRealtime(ctx, local.RealtimeOptions{}, publish)` for each recording. Pass a function accepting `realtime.Update` for previews or nil for the final result alone. See the [recording example](local/example_test.go) for input ownership and cancellation.

Use `local.Installer.Completed` to report each successful setup step. For dynamic inventory, byte-level progress or a different inference client, use `managedruntime` directly. The [local engine guide](managedruntime/README.md) covers setup, updates, offline files, shared use and each engine's hardware support.

## Batch transcription command

The [freehand-transcribe command](cmd/freehand-transcribe) uses only public library APIs. Discover the catalog without an installation or model execution. Each command prints JSON Lines. The first two list providers and file transcription models, including entries unsupported on this host. The third checks host binary and driver availability.

```sh
freehand-transcribe providers
freehand-transcribe models -provider llama-cpp
freehand-transcribe backends -provider llama-cpp
```

Use `models` alone to see every provider's file models. Pass an exact model ID. If more than one provider offers that ID, also pass `-provider ID`. Setup and transcription use the same installation under `freehand-transcribe` in the operating system's user cache. This example uses NeMo on macOS or Windows x64.

```sh
freehand-transcribe -model parakeet-tdt -setup
freehand-transcribe -model parakeet-tdt recording.wav
```

Use an absolute `-data` directory for persistent storage or to reuse an existing installation. Keep the same path on each call. To choose a binary explicitly, add `-backend ID` to `-setup`. On Windows x64, run setup once, then transcribe multiple files using one process.

```powershell
$data = Join-Path $env:LOCALAPPDATA 'FreehandBatch'
go run ./cmd/freehand-transcribe -data $data -provider whisper-cpp -model tiny.en -setup
go run ./cmd/freehand-transcribe -data $data -provider whisper-cpp -model tiny.en first.wav second.wav
```

Add `-cache DIR` to `-setup` for offline provisioning. Only setup acquires artifacts. The default instance ID is the provider ID. Use `-instance example-runtime` to reuse an installation from the examples below. Use `-timeout` to change the one-hour limit for the entire invocation.

Each successful file emits one JSON line with `file` and `text` on stdout. Protect this output as transcript data. The first failure stops the batch, preserves completed lines and writes a diagnostic to stderr. The binary exits with 0 for success, 1 for a runtime or file failure and 2 for invalid arguments.

## Examples

All examples compile during `go test ./...`; tests do not run their `main` functions.

- [Client only](examples/client-only) reads metadata by default. Add `-audio` for file transcription and `-stream` for provisional progress on stderr.
- [Realtime](examples/realtime) paces raw 16 kHz mono PCM16 from a regular file, handles cancellation and waits for a NeMo final.
- [Speech](examples/speech) synthesizes a fixed phrase into a new WAV file without overwriting existing output.
- [Cleanup](examples/cleanup) sends synthetic English text to S1-mini through llama.cpp and keeps the original on failure.
- [Speakers](examples/speakers) sets up a local NeMo runtime with `-setup`, then prints who said what in a recording.
- [Runtime only](examples/runtime-only) lists providers by default. Only `-install` acquires an engine and only `-download` acquires a selected model. Use `-start` to hold an installed runtime until interrupted.
- [Integrated](examples/integrated) starts one installed transcription runtime and transcribes a selected recording. Use `-expect-file` for [opt-in qualification](CONTRIBUTING.md#qualifying-one-installed-model).

Run `go run ./examples/<name> -help` for arguments. Examples use unauthenticated endpoints. Use a dedicated absolute data directory for local examples. Reuse the same directory, instance, provider and model between setup and inference. For example, on Windows x64, these explicit setup commands download the pinned whisper.cpp engine and the selected Tiny English model.

```powershell
$data = Join-Path $env:LOCALAPPDATA 'FreehandExample'
go run ./examples/runtime-only -data $data -provider whisper-cpp -model tiny.en -install
go run ./examples/runtime-only -data $data -provider whisper-cpp -model tiny.en -download
go run ./examples/integrated -data $data -provider whisper-cpp -model tiny.en -audio fixture.wav
```

## Development and license

See [ARCHITECTURE.md](ARCHITECTURE.md) for package ownership and [CONTRIBUTING.md](CONTRIBUTING.md) for local checks and platform qualification. CI uses deterministic fixtures and helper processes. It never invokes models, downloads weights, or records audio.

The [MIT license](LICENSE) and copyright notice come from [Freehand](https://github.com/tnware/freehand-stt). Runtime binaries and model weights keep their upstream licenses and are acquired separately.
