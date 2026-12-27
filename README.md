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

See the [upgrade notes](CHANGELOG.md#upgrading) for changes to custom headers, realtime settings, and result validation. The [realtime lifecycle](realtime/README.md) covers shutdown and recovery.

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

## Managed runtime use

Every executable that uses managed runtimes must dispatch the macOS helper at the beginning of `main`, before flags, settings, logging, or UI initialization:

```go
func main() {
    if code, handled := managedruntime.RunSupervisor(os.Args); handled {
        os.Exit(code)
    }
    // Initialize the host application here.
}
```

This is a no-op on ordinary Windows launches. On macOS it handles the private lifetime supervisor before host services start. Missing registration fails closed. The host must not perform application side effects from package initialization before this dispatch.

### One installed model

For a command or background job, use a fixed instance and set `AutoStart`. The host can omit persistence, status callbacks and `CheckIdle` when it serializes requests and runtime changes. Reuse the directory, instance ID and provider used during setup. This Windows x64 example assumes the host has dispatched the supervisor and passes a function that uses the endpoint before returning.

```go
func withWhisper(ctx context.Context, dir string, use func(managedruntime.ResolvedEndpoint) error) (err error) {
    i := managedruntime.Instance{
        ID: "whisper-cpp", Name: "Whisper", Provider: managedruntime.WhisperCPP,
        Model: "tiny.en", AutoStart: true,
    }
    m := managedruntime.NewManager(managedruntime.ManagerOptions{
        Directory: dir, Instances: []managedruntime.Instance{i},
    })
    defer func() { err = errors.Join(err, m.Close()) }()
    if err := m.Initialize(ctx); err != nil {
        return err
    }
    endpoint, err := m.WaitReady(ctx, i, compatibility.Transcription)
    if err != nil {
        return err
    }
    return use(endpoint)
}
```

Give one manager exclusive access to its installation directories until shutdown finishes. This includes inspection, which can recover a previous installation. There is no cross-process lock. Serialize commands sharing a directory or give them separate directories. Use an absolute, host-owned path without links or reparse points.

`Initialize` never downloads. If an auto-start selection is missing, inspection can succeed and `WaitReady` returns `ErrNotReady`. Set `AutoStart` to false for inspection or setup. Pass the host lifetime context to `Initialize`. Always call `Close`, which cancels all owners and waits against one shared eight-second deadline.

### Explicit setup and recovery

Installation and model acquisition are separate explicit operations. `Install`/`InstallBackend` install the pinned engine; `DownloadModel` acquires one selected model; `Start(InstanceRequest)` starts an installed selection. These methods admit asynchronous work. Initialization also starts an asynchronous inspection. For a single caller starting a previously installed instance with `AutoStart` disabled, join each step before beginning the next.

```go
// The host calls RunSupervisor at entry and defers manager.Close().
if err := manager.Initialize(ctx); err != nil {
    return err
}
if _, err := manager.WaitOperation(ctx, instance.ID, 0); err != nil {
    return err
}
if err := manager.Start(managedruntime.InstanceRequest{InstanceID: instance.ID}); err != nil {
    return err
}
endpoint, err := manager.WaitReady(ctx, instance, compatibility.Transcription)
```

`WaitOperation` with ID zero captures the latest operation at the start of the wait. For concurrent controllers, pass the operation ID from a status snapshot. An obsolete ID returns `ErrOperationSuperseded`. Failed work returns its terminal record with `ErrOperationFailed`, and canceled work returns `context.Canceled`. A wait timeout leaves the operation running. Use `Manager.Cancel` to request cancellation. `WaitReady` joins the current operation and resolves the selected role. It never initiates work. UI hosts can observe `GetInstances` or `Changed` instead. Never block a callback on a wait.

Check `errors.Is(err, managedruntime.ErrOperationFailed)` before testing for context cancellation or deadline expiry. For example, a failed source transfer can match both `ErrOperationFailed` and `context.DeadlineExceeded` even when the wait itself still had time left. An explicit `Start` with missing files matches `ErrNotInstalled`. Check `ErrUnsafePath` for a rejected storage path or archive layout, `ErrIntegrity` for failed verification, `ErrDownload` for a rejected built-in HTTP download and `ErrSupervisorRequired` for missing macOS dispatch. Filesystem and host callback errors also support inspection. Keep unwrapped errors private since they can contain paths, URLs or credentials. Use the bounded `Operation.Error` in the UI.

### Host-provided files

Set `ManagerOptions.OpenArtifact` to supply pinned bytes from an offline directory, mirror or host-controlled proxy. The [batch command](cmd/freehand-transcribe) uses a directory of files named by lowercase SHA-256 digest. For example, a host can set the following callback before constructing the manager.

```go
options.OpenArtifact = func(ctx context.Context, pin managedruntime.ArtifactRequest) (io.ReadCloser, error) {
    if err := ctx.Err(); err != nil {
        return nil, err
    }
    return os.OpenInRoot(cacheDir, pin.SHA256)
}
```

Each request includes the expected size, digest and filename. For release archives and direct model files it also includes the official URL. URLs are empty for the Magpie bundle. Supply its pinned files directly, including the codec and each extracted tokenizer member. Freehand skips the NeMo pull command when a source is configured.

Return a fresh stream that honors cancellation. The manager closes it, enforces size and digest checks and owns installation. A cache miss or verification failure ends the operation without a network fallback. The host owns authentication and redirects and can set shorter deadlines. For host sources the manager allows ten minutes times the archive count for the entire engine bundle, including extraction and verification. Each model gets 45 minutes including all companions. Omitting the callback keeps the built-in download routes.

### Concurrent controllers

Use `ResolveFor` with the exact captured instance and requested role for each new request. It returns the current endpoint and qualified model/backend contract. A change to one instance allows other instances to keep resolving and admitting work. Inventory transactions still block the whole manager. If runtime changes can overlap inference, coordinate request admission through `CheckIdle` and cancel affected work before changing or closing runtimes. Calls to `CheckIdle` can overlap across instances. The guard receives no instance ID, so a policy that rejects changes during any active request still affects all instances. Never send a remote service's credentials or headers to a managed endpoint, and never silently fall back to a remote server.

The host supplies persistence through `SaveInstances`. For a larger settings transaction, reserve with `ReserveInstances`, commit the host transaction, and call the reservation's `Finish` exactly once with the commit result. Callbacks must return promptly and handle their own synchronization; marshal presentation changes onto the host UI thread. `Changed` may call read-only manager methods, but must dispatch mutations and `Close` after it returns to avoid reentrant publication.

### Installed files

Downloads are checked against their pinned size and SHA-256 before installation. The library then records the checksum of every runtime file and deletes the archives. Later starts only read a file again if its size or date changed. `RefreshCatalog`, a failed start, and an unexpected exit clear those results, so the next check reads everything.

These checks find damaged or accidentally changed files. They don't protect against another program with write access to the installation directory. Restrict that directory to the current user.

### Current runtime recipes

| Runtime | Windows x64 | macOS Apple Silicon | macOS Intel |
| --- | --- | --- | --- |
| NeMo-Speech.cpp v0.4.0 | CPU, CUDA, Vulkan | Metal; macOS 13.3+ | CPU; macOS 13.3+ |
| llama.cpp b13171 | CPU, CUDA, Vulkan | CPU, Metal; macOS 13.3+ | CPU; macOS 13.3+ |
| whisper.cpp b5907 (v1.9.6) | CPU, CUDA | No managed server recipe | No managed server recipe |

`Install` uses the CPU binary for a fresh llama.cpp or whisper.cpp installation and the recommended binary for NeMo. `GetBinaryOptions` reports what this computer supports and `InstallBackend` selects it. An existing Apple Silicon CPU installation of NeMo remains recognizable.

Vulkan supports AMD, Intel and NVIDIA graphics. It is recommended for a card with about 4 GB of its own memory, unless CUDA is available. It has only been qualified on an NVIDIA card. AMD and Intel remain unverified.

An existing NeMo v0.1.0, llama.cpp b10809 or whisper.cpp v1.8.3 installation keeps working with its downloaded models. `Status.UpdateAvailable` reports the newer runtime and `Install` replaces the old one. It keeps the binary that was chosen, such as CUDA. llama.cpp and whisper.cpp keep all downloaded models.

An older NeMo runtime cannot load the current model files, and an older llama.cpp only runs S1-mini. The affected models have `RequiresUpdate` set, and `DownloadModel` returns `ErrUpdateRequired` until the runtime is updated.

The installed Nemotron and Parakeet files keep working after the update. A model with `UpdateAvailable` set has a newer file. Downloading it again installs that file and deletes the old one. The current runtime cannot load the older Magpie voice model, so the update deletes it and Magpie has to be downloaded again.

Recipes are implemented support, not proof that every listed host has passed acceptance for a new revision. Check provider descriptors and host admission for actual availability and accelerator requirements. There are no managed Linux or Windows ARM64 recipes. Remote clients remain usable independently on those hosts.

The model catalog is deliberately qualified: NeMo speech models, the pinned whisper.cpp transcription models, and Qwen3-ASR, Voxtral Mini Realtime and S1-mini cleanup through llama.cpp. Realtime supports NeMo's Nemotron 3.5 streaming, Voxtral on llama.cpp, and the explicit vLLM v0.28.0 Qwen3-ASR/Voxtral profiles. Dedicated profiles marked unavailable remain unavailable; their names are not support claims. Engines and models are downloaded only by explicit setup, never bundled or automatically acquired by catalog browsing.

### llama.cpp speech models

Set `Instance.CleanupModel` to load S1-mini next to a speech model. Both share one server, and `ResolveFor` returns the model name for each role. An instance with `Model` set to S1-mini and no `CleanupModel` still works.

| Model | Use | Limit per request | GPU memory |
| --- | --- | --- | --- |
| Qwen3-ASR 0.6B | Completed transcription | About 15 minutes of audio | About 3 GB |
| Qwen3-ASR 1.7B | Completed transcription | About 15 minutes of audio | About 5 GB |
| Voxtral Mini Realtime 4B | Realtime only | 10 minutes | About 5 GB |

Qwen3-ASR detects the language itself. Its prompt accepts names and vocabulary. Voxtral on llama.cpp cannot transcribe files. When its context is full, the server ends the session and the client reports an error, so stop recording after `Profile.MaxRealtimeSeconds`.

## Batch transcription command

The [freehand-transcribe command](cmd/freehand-transcribe) uses only public library APIs. On Windows x64, run setup once, then transcribe multiple files using one process.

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
