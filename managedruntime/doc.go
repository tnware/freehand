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
// Create a [Manager] with [NewManager]. Use [Manager.GetProviders] to browse
// the built-in catalog without downloading or running models. Pass the host's
// lifetime context to [Manager.Initialize] and always call [Manager.Close]
// during shutdown. Close cancels all owned processes and waits up to eight
// seconds in total.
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
// via [Manager.GetInstances] or the Changed callback in [ManagerOptions].
// Callbacks must return promptly. Schedule waits, mutations, and shutdown
// outside the callback.
//
// # Using a running server
//
// Coordinate active requests with the CheckIdle callback in [ManagerOptions].
// Once the host admits a request, call [Manager.ResolveFor] with the captured
// instance and role. [Manager.WaitReady] also waits for the current operation.
// Use the returned model, URL, and contract together. Never forward a remote
// service's credentials or headers to a local server. Resolve again for each
// new request.
//
// The host owns settings persistence. Use [ReserveInstances] for inventory
// changes that participate in a larger transaction and finish the reservation
// on every path. Process output stays in bounded memory, requires explicit
// access, and may contain sensitive data.
package managedruntime
