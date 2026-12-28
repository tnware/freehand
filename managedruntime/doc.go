// Package managedruntime installs and supervises local speech and text cleanup
// servers. It returns a loopback endpoint and model settings for an inference
// client chosen by the host. Applications using remote servers can omit this
// package entirely.
//
// # Host lifecycle
//
// Call [RunSupervisor] before other application setup at the start of main.
// This lets the executable supervise its own child processes on macOS.
//
//	if code, handled := managedruntime.RunSupervisor(os.Args); handled {
//		os.Exit(code)
//	}
//
// Create a [Manager] with [NewManager]. Use [Manager.Providers] to browse
// the built-in catalog without downloading or running models. Pass the host's
// lifetime context to [Manager.Initialize] and always call [Manager.Close]
// during shutdown. Close cancels all owned processes and waits up to eight
// seconds in total.
//
// A single-controller host can use a fixed [Instance] with AutoStart enabled,
// call Initialize, then [Manager.WaitReady] for the installed selection.
// SaveInstances, Changed and CheckIdle are optional. Give the manager exclusive
// access to its installation directories until shutdown completes. This also
// applies during inspection, which can recover an interrupted installation.
// An installation lock excludes other managers and
// processes using this version. Older releases cannot observe the lock.
//
// # Setup and completion
//
// Initialization inspects each supported instance asynchronously. AutoStart
// starts an already installed selection. To control startup explicitly, leave
// AutoStart false and wait for inspection with [Manager.WaitOperation].
// For a new installation, call [Manager.Install], then [Manager.DownloadModel]
// for each selected model, then [Manager.Start]. Each step requires an explicit
// call. Wait for each operation to succeed before starting the next one.
//
// A nil error from an asynchronous method means the manager accepted the work.
// Use [Manager.WaitOperation] for the result or observe the latest [Operation]
// via [Manager.Instances] or the Changed callback in [ManagerOptions].
// Status callbacks must return promptly. Schedule waits, mutations, and shutdown
// outside the callback.
//
// To provision from a mirror or offline store, set ManagerOptions.OpenArtifact.
// It supplies the exact files requested by [ArtifactRequest]. The manager
// verifies each file and never switches to another source on failure.
//
// Use errors.Is on wait errors to distinguish [ErrOperationFailed] and its
// cause, such as [ErrIntegrity], [ErrDownload], [ErrNotInstalled] or
// [ErrSupervisorRequired]. Keep unwrapped errors out of logs and UI.
//
// # Speaker diarization
//
// For NeMo speech recognition with speaker labels, download a companion
// model and set [Instance.DiarizationModel] alongside [Instance.Model].
// Use "nemotron-3-diarization" for up to eight speakers or "sortformer"
// for up to four. Resolve the transcription role for labeled text or the
// diarization role for speaker activity alone. Each role has its own
// model profile. See [go.tnw.sh/freehand/inference] for both requests.
//
// # Using a running server
//
// If another controller can change the runtime during active requests,
// coordinate them with the CheckIdle callback in [ManagerOptions].
// Once the host admits a request, call [Manager.ResolveFor] with the captured
// instance and role. [Manager.WaitReady] also waits for the current operation.
// Use the returned model, URL, and contract together. Never forward a remote
// service's credentials or headers to a local server. Resolve again for each
// new request.
//
// The host owns settings persistence. Use [Manager.ReserveInstances] for inventory
// changes that participate in a larger transaction and finish the reservation
// on every path. Process output stays in bounded memory, requires explicit
// access, and may contain sensitive data.
package managedruntime
