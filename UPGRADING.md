# Upgrade notes

What to change in your code when you move to a new version. [CHANGELOG.md](CHANGELOG.md) lists every change, and holds the upgrade notes for 0.1.0.

## Unreleased

- Managers now allow several installations of a provider and have no default inventory cap. To keep the old limits, set `ManagerOptions{MaxInstances: 8, SingleInstancePerProvider: true}` alongside your existing options. Check the host limit before saving settings. `ValidateInstances` checks selections and unique IDs. Keep each ID stable to reuse its files. Existing copies with auto-start enabled can now run together unless you select the single-instance policy.
- To require live dictation, set `local.Options.Realtime` for both setup and startup. Use `Engine.OpenRealtime` for each recording. The default still requires a file model.
- Shared managers can use `ResolvedEndpoint.ValidateFor`, `local.RealtimeOptions.ForEndpoint` and `local.SpeechRequestFor`. Pass the original voice name to the speech helper and remove manual calls to `endpoint.Voice` on that path.
- The batch command now accepts a unique file model ID without `-provider` and uses a dedicated user cache when `-data` is omitted. Continue passing your existing directory to reuse its files. Omit `-instance` to use the provider ID. An explicitly empty `-instance`, `-provider` or `-data` is rejected.

## 0.5.0

- The new `local` package wraps one installation. Keep the supervisor dispatch at the start of `main` and reuse your original directory, instance ID and model selections. Use `Install` only during explicit setup. Pass the original voice to `Engine.SynthesizeSpeech` because it applies the Magpie correction internally.
- Existing manager calls still work. Use `BeginInstall`, `BeginInstallBackend` and `BeginDownloadModel` to wait for an exact operation when several callers share a manager. Use `QualifyInstance` for a saved selection and `ResolveFor` for live capabilities.
- Supported local instances now take an exclusive lock before inspection. Leave the sibling file `managed-runtimes/.<id>.lock` (legacy `.managed-runtime.lock`) in place. Its parent must be writable. On `managedruntime.ErrInstallationInUse`, retry after the other owner stops. An existing manager can reacquire the lock with `RefreshCatalog`. Older releases ignore locks, so continue to serialize them. Existing IDs and model locations are unchanged.

## 0.4.1

- **Magpie voices.** The downloaded Magpie file gives its voices the wrong names, so asking for John spoke as Aria. Send `ResolvedEndpoint.Voice(name)` as the voice of every managed speech request. Nothing has to be downloaded again.

## 0.4.0

- **Realtime errors.** `Open`, `Options.Validate` and `Session.Wait` now return `*realtime.Error` with a `Kind` and, when the server refused the connection, its HTTP `Status`. Error text has changed, so compare `Kind` with the `realtime.Kind` constants, or use `errors.Is` with `context.Canceled` and `context.DeadlineExceeded`. `realtime.ErrAudioOverflow` is unchanged.
- **Requests that no longer reach the server.** An empty recording, a chat or speech request without a model, speech without text, and an API key that starts or ends with a space now fail before anything is sent.
- **File uploads.** An audio file that cannot be read, or whose length differs from `Size`, now reports `invalid_file`. It used to look like a network failure.
- **Metadata and voice checks.** `ErrorKind` can now be `cancelled`. A canceled check used to report `network` or `response`.
- **Runtime methods.** Use `Manager.Providers`, `Manager.Instances`, `Manager.BinaryOptions`, `Manager.ApplyInstances` and `Manager.ReserveInstances`. The older names still work but are deprecated.
- **Runtime error text.** Use `errors.Is` instead of comparing `managedruntime` error text. `Status.Error` and `Operation.Error` still hold full sentences for display.
