# Local engines

Package `managedruntime` installs and runs pinned NeMo-Speech.cpp, whisper.cpp and llama.cpp servers on this computer. See the [package reference](https://pkg.go.dev/go.tnw.sh/freehand/managedruntime) for every type and method, and the [examples](../README.md#examples) for programs to run.

## Start of main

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

## One installed model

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

Use a distinct ID for each installation, even when several run the same provider. Each has its own files, process and endpoint. Set `ManagerOptions.MaxInstances` to cap the number of active and draining installations together. Set `SingleInstancePerProvider` to reject new copies and share one process slot per provider. Existing copies remain available for recovery under that policy. Remove extra entries before reinstalling the provider.

Give one manager exclusive access to its installation directories until shutdown finishes. This includes inspection, which can recover a previous installation. Supported instances take a nonblocking OS lock beside the installation before inspection. A conflicting startup reports `ErrInstallationInUse`. Once the other owner stops, call `RefreshCatalog` and wait for it before retrying the operation. This also retries lock acquisition after a temporary storage failure. A refresh never starts a server. After a host crash the OS releases the lock while child cleanup can still be finishing. The lock remains held while a deleted instance drains. The file can remain after shutdown and must be left in place. Serialize commands using older releases yourself. Use an absolute, host-owned path without links or reparse points.

`Initialize` never downloads. If an auto-start selection is missing, inspection can succeed and `WaitReady` returns `ErrNotReady`. Set `AutoStart` to false for inspection or setup. Pass the host lifetime context to `Initialize`. Always call `Close`, which cancels all owners and waits against one shared eight-second deadline.

## Explicit setup and recovery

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

`WaitOperation` with ID zero captures the latest operation at the start of the wait. To wait for one particular operation, pass its ID from a status snapshot. For setup, use `BeginInstall`, `BeginInstallBackend` or `BeginDownloadModel` to obtain a handle at admission. Its result survives subsequent operations and manager shutdown.

```go
op, err := manager.BeginInstall(managedruntime.InstanceRequest{InstanceID: instance.ID})
if err != nil {
    return err
}
_, err = op.Wait(ctx)
return err
```

For methods without a handle, controllers sharing an instance must serialize admission and reading the operation ID. An obsolete ID returns `ErrOperationSuperseded`. Failed work returns its terminal record with `ErrOperationFailed`, and canceled work returns `context.Canceled`. A wait timeout leaves the operation running. Use `Manager.Cancel` to request cancellation. `WaitReady` joins the current operation and resolves the selected role. It never initiates work. UI hosts can observe `Instances` or `Changed` instead. Never block a callback on a wait.

Check `errors.Is(err, managedruntime.ErrOperationFailed)` before testing for context cancellation or deadline expiry. For example, a failed source transfer can match both `ErrOperationFailed` and `context.DeadlineExceeded` even when the wait itself still had time left. An explicit `Start` with missing files matches `ErrNotInstalled`. Check `ErrUnsafePath` for a rejected storage path or archive layout, `ErrIntegrity` for failed verification, `ErrDownload` for a rejected built-in HTTP download and `ErrSupervisorRequired` for missing macOS dispatch. Filesystem and host callback errors also support inspection. Keep unwrapped errors private since they can contain paths, URLs or credentials. Use the bounded `Operation.Error` in the UI.

## Host-provided files

Set `ManagerOptions.OpenArtifact` to supply pinned bytes from an offline directory, mirror or host-controlled proxy. The [batch command](../cmd/freehand-transcribe) uses a directory of files named by lowercase SHA-256 digest. For example, a host can set the following callback before constructing the manager.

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

## Selection and readiness

Use `Qualify` to check a catalog model. Use `QualifyInstance` to check a saved selection, including the selected companion for a role. For example, a Parakeet instance without a diarizer cannot supply file labels. Neither check touches storage or guarantees readiness. Use the live endpoint from `ResolveFor` when sending a request.

When a resolved endpoint passes through a host settings layer, `endpoint.ValidateFor(instance, role)` checks its identity, profiles and loopback transport. Resolve again for each new request because validation cannot detect a later restart.

With a shared manager, call `local.SpeechRequestFor(endpoint, request)` with the original voice name. Send its result to `inference.Client.SynthesizeSpeech`. For a live recording, use `local.RealtimeOptions.ForEndpoint` with the realtime endpoint and pass the resulting options and an empty key to `realtime.Open`. Both helpers use the loaded wire model and omit remote credentials. The host still owns request admission and cancellation.

## Concurrent controllers

Use `ResolveFor` with the exact captured instance and requested role for each new request. It returns the current endpoint and qualified model/backend contract. A change to one instance allows other instances to keep resolving and admitting work. Inventory transactions still block the whole manager. If runtime changes can overlap inference, coordinate request admission through `CheckIdle` and cancel affected work before changing or closing runtimes. Calls to `CheckIdle` can overlap across instances. The guard receives no instance ID, so a policy that rejects changes during any active request still affects all instances. Never send a remote service's credentials or headers to a managed endpoint, and never silently fall back to a remote server.

The host supplies persistence through `SaveInstances`. For a larger settings transaction, reserve with `ReserveInstances`, defer `Finish(false)`, commit the host transaction, and call `Finish(true)` once the commit succeeds. Only the first call has an effect. Callbacks must return promptly and handle their own synchronization; marshal presentation changes onto the host UI thread. `Changed` may call read-only manager methods, but must dispatch mutations and `Close` after it returns to avoid reentrant publication.

## Installed files

Downloads are checked against their pinned size and SHA-256 before installation. The library then records the checksum of every runtime file and deletes the archives. Later starts only read a file again if its size or date changed. `RefreshCatalog`, a failed start, and an unexpected exit clear those results, so the next check reads everything.

These checks find damaged or accidentally changed files. They don't protect against another program with write access to the installation directory. Restrict that directory to the current user.

## Current runtime recipes

| Runtime | Windows x64 | macOS Apple Silicon | macOS Intel |
| --- | --- | --- | --- |
| NeMo-Speech.cpp v0.4.0 | CPU, CUDA, Vulkan | Metal; macOS 13.3+ | CPU; macOS 13.3+ |
| llama.cpp b13171 | CPU, CUDA, Vulkan | CPU, Metal; macOS 13.3+ | CPU; macOS 13.3+ |
| whisper.cpp b5907 (v1.9.6) | CPU, CUDA | No managed server recipe | No managed server recipe |

`Install` uses the CPU binary for a fresh llama.cpp or whisper.cpp installation and the recommended binary for NeMo. `BinaryOptions` reports what this computer supports and `InstallBackend` selects it. An existing Apple Silicon CPU installation of NeMo remains recognizable.

Vulkan supports AMD, Intel and NVIDIA graphics. It is recommended for a card with about 4 GB of its own memory, unless CUDA is available. It has only been qualified on an NVIDIA card. AMD and Intel remain unverified.

An existing NeMo v0.1.0, llama.cpp b10809 or whisper.cpp v1.8.3 installation keeps working with its downloaded models. `Status.UpdateAvailable` reports the newer runtime and `Install` replaces the old one. It keeps the binary that was chosen, such as CUDA. llama.cpp and whisper.cpp keep all downloaded models.

An older NeMo runtime cannot load the current model files, and an older llama.cpp only runs S1-mini. The affected models have `RequiresUpdate` set, and `DownloadModel` returns `ErrUpdateRequired` until the runtime is updated.

The installed Nemotron and Parakeet files keep working after the update. A model with `UpdateAvailable` set has a newer file. Downloading it again installs that file and deletes the old one. The current runtime cannot load the older Magpie voice model, so the update deletes it and Magpie has to be downloaded again.

Recipes are implemented support, not proof that every listed host has passed acceptance for a new revision. Check provider descriptors and host admission for actual availability and accelerator requirements. There are no managed Linux or Windows ARM64 recipes. Remote clients remain usable independently on those hosts.

The model catalog is deliberately qualified: NeMo speech models, the pinned whisper.cpp transcription models, and Qwen3-ASR, Voxtral Mini Realtime and S1-mini cleanup through llama.cpp. Realtime supports NeMo's Nemotron 3.5 streaming, Voxtral on llama.cpp, and the explicit vLLM v0.28.0 Qwen3-ASR/Voxtral profiles. Dedicated profiles marked unavailable remain unavailable; their names are not support claims. Engines and models are downloaded only by explicit setup, never bundled or automatically acquired by catalog browsing.

## llama.cpp speech models

Set `Instance.CleanupModel` to load S1-mini next to a speech model. Both share one server, and `ResolveFor` returns the model name for each role. An instance with `Model` set to S1-mini and no `CleanupModel` still works.

| Model | Use | Limit per request | GPU memory |
| --- | --- | --- | --- |
| Qwen3-ASR 0.6B | Completed transcription | About 15 minutes of audio | About 3 GB |
| Qwen3-ASR 1.7B | Completed transcription | About 15 minutes of audio | About 5 GB |
| Voxtral Mini Realtime 4B | Realtime only | 10 minutes | About 5 GB |

Qwen3-ASR detects the language itself. Its prompt accepts names and vocabulary. Voxtral on llama.cpp cannot transcribe files. When its context is full, the server ends the session and the client reports an error, so stop recording after `Profile.MaxRealtimeSeconds`.
