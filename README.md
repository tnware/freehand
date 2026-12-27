# Freehand for Go

Transcribe audio, stream microphone frames, synthesize speech, or run text cleanup from a Go application. Connect to a compatible server or manage a supported local runtime. The [Freehand desktop app](https://github.com/tnware/freehand-stt) is a separate project.

The module is `go.tnw.sh/freehand` and requires Go 1.27. Its API is under development. Pin a [tagged version](https://github.com/tnware/freehand/releases) when available, or a specific commit for unreleased changes.

## Packages

| Package | Responsibility |
| --- | --- |
| [`inference`](inference/doc.go) | Completed and file transcription, streaming file responses, chat completion, buffered speech synthesis, and bounded metadata discovery. |
| [`realtime`](realtime/doc.go) | Separate NeMo and vLLM realtime protocols, bounded audio delivery, and authoritative final results. |
| [`managedruntime`](managedruntime/doc.go) | Qualified runtime inventory, explicit installation and model acquisition, readiness, endpoint resolution, and owned process shutdown. |
| [`compatibility`](compatibility/doc.go) | Explicit server API contracts and supported capabilities. |
| [`modelprofile`](modelprofile/doc.go) | Model behavior and options intersected with the selected server contract. |
| [`pcm`](pcm/doc.go) | Bounded PCM framing and WAV helpers; no device access. |
| [`speechlanguage`](speechlanguage/language.go) | Shared language values and validation. |

Clients can be imported without runtime management. Runtime management can be used with another inference client. The root package documents the module and has no runtime initialization.

The host owns microphone capture, playback, credentials and coherent request snapshots, preferences and persistence, UI, consent, cleanup fallback, history, and text delivery. This module has no Wails, SQLite, capture-device, hotkey, clipboard, or insertion dependency. Local execution currently uses owned child processes; an in-process inference backend is not implemented.

The links above open the package guides in this checkout. For local API documentation, run `go doc .`, `go doc ./inference Client.TranscribeFile`, or `go doc ./realtime Session`. Each public subpackage includes examples in `example_test.go`. Run them locally with `go test -run '^Example' ./...`.

## Install

From a project with a `go.mod`, add the package you need. For completed transcription, file streaming, text cleanup, and speech synthesis, use the inference client.

```sh
go get go.tnw.sh/freehand/inference@latest
```

For a streaming session, use `go get go.tnw.sh/freehand/realtime@latest`. Go records the selected revision in your module. To choose a specific commit, replace `latest` with its Git hash.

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

Create a `Manager` with a host-owned application-data directory and validated `Instance` records. Call `Initialize` with the host lifecycle context, and always call `Close` during shutdown. `Initialize` never downloads; saved `AutoStart` instances may start their already installed selected models. Set `AutoStart` to false when only inspecting state. `Close` cancels all owners before waiting against one shared eight-second deadline.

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

Use `ResolveFor` with the exact captured instance and requested role once ready. It returns the current endpoint and qualified model/backend contract. Endpoint generations become stale when the runtime changes: the host should coordinate active jobs through `CheckIdle` and cancel affected work before changing or closing runtimes. Never send a remote service's credentials or headers to a managed endpoint, and never silently fall back to a remote server.

The host supplies persistence through `SaveInstances`. For a larger settings transaction, reserve with `ReserveInstances`, commit the host transaction, and call the reservation's `Finish` exactly once with the commit result. Callbacks must return promptly and handle their own synchronization; marshal presentation changes onto the host UI thread. `Changed` may call read-only manager methods, but must dispatch mutations and `Close` after it returns to avoid reentrant publication.

### Current runtime recipes

| Runtime | Windows x64 | macOS Apple Silicon | macOS Intel |
| --- | --- | --- | --- |
| NeMo-Speech.cpp v0.1.0 | CPU or CUDA | Metal | CPU |
| llama.cpp b10809 | CPU, CUDA | CPU, Metal; macOS 13.3+ | CPU; macOS 13.3+ |
| whisper.cpp v1.8.3 | CPU, CUDA | No managed server recipe | No managed server recipe |

NeMo automatically selects a fresh installation. Existing pinned Windows Vulkan and Apple Silicon CPU installations remain recognizable. Explicit `InstallBackend` selection applies to llama.cpp and whisper.cpp.

Recipes are implemented support, not proof that every listed host has passed acceptance for a new revision. Check provider descriptors and host admission for actual availability and accelerator requirements. There are no managed Linux or Windows ARM64 recipes. Remote clients remain usable independently on those hosts.

The model catalog is deliberately qualified: NeMo speech models, S1-mini cleanup through llama.cpp, and the pinned whisper.cpp transcription models. Realtime supports NeMo's Nemotron 3.5 streaming and the explicit vLLM v0.28.0 Qwen3-ASR/Voxtral profiles. Dedicated profiles marked unavailable remain unavailable; their names are not support claims. Engines and models are downloaded only by explicit setup, never bundled or automatically acquired by catalog browsing.

## Examples

All examples compile during `go test ./...`; tests do not run their `main` functions.

- [Client only](examples/client-only) reads metadata by default. Add `-audio` for file transcription and `-stream` for provisional progress on stderr.
- [Realtime](examples/realtime) paces raw 16 kHz mono PCM16 from a regular file, handles cancellation and waits for a NeMo final.
- [Speech](examples/speech) synthesizes a fixed phrase into a new WAV file without overwriting existing output.
- [Cleanup](examples/cleanup) sends synthetic English text to S1-mini through llama.cpp and keeps the original on failure.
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
