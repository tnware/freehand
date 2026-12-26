package managedruntime

// FixtureEndpoint exposes the adapter endpoint only to external fixture tests.
// Production consumers obtain qualified leases through Manager.ResolveFor.
type FixtureEndpoint = runtimeEndpoint
