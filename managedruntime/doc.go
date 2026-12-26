// Package managedruntime owns optional isolated speech and cleanup runtimes.
// Manager coordinates inventory publication and admission; each worker owns one
// instance's operations, cancellation, endpoint leases, and bounded private output.
// Provider adapters qualify models and choose pinned platform recipes. Private
// artifact and process packages own verified installation and native child trees.
// Runtime configuration never reads manual endpoints or stored credentials.
//
// Hosts call RunSupervisor at process entry, construct a Manager with their data
// directory and saved inventory, then call Initialize with their lifecycle context.
// Metadata reads do not acquire models or invoke inference. Installation and model
// acquisition require explicit calls; automatic startup only starts already
// installed models selected by an instance with AutoStart enabled. Close revokes
// admission, cancels all owned children, and waits up to eight seconds overall.
//
// Install, InstallBackend, RefreshCatalog, Start, Stop, Restart, Remove,
// DownloadModel, and RemoveModel return when an operation is admitted, not when
// it completes. Observe Status.Operation for its terminal outcome. Changed
// callbacks receive independent metadata snapshots and may call read-only
// Manager methods. Dispatch mutations and Close after the callback returns.
//
// ResolveFor returns the selected model's qualified endpoint and generation.
// The host owns request admission, must coordinate it through CheckIdle, and must
// resolve after admission rather than retaining an endpoint across runtime changes.
// Host settings transactions use ReserveInstances before their durable commit and
// must finish the reservation on every path. Process output is separately opted in,
// bounded, memory-only, and excluded from status callbacks and diagnostics.
package managedruntime
