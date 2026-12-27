package managedruntime

// ApplyInstances calls [Manager.ApplyInstances].
//
// Deprecated: Use [Manager.ApplyInstances].
func ApplyInstances(m *Manager, instances []Instance) error { return m.ApplyInstances(instances) }

// ReserveInstances calls [Manager.ReserveInstances].
//
// Deprecated: Use [Manager.ReserveInstances].
func ReserveInstances(m *Manager, next []Instance) (*InventoryReservation, error) {
	return m.ReserveInstances(next)
}

// GetProviders calls [Manager.Providers].
//
// Deprecated: Use [Manager.Providers].
func (m *Manager) GetProviders() []ProviderDescriptor { return m.Providers() }

// GetInstances calls [Manager.Instances].
//
// Deprecated: Use [Manager.Instances].
func (m *Manager) GetInstances() []InstanceStatus { return m.Instances() }

// GetBinaryOptions calls [Manager.BinaryOptions].
//
// Deprecated: Use [Manager.BinaryOptions].
func (m *Manager) GetBinaryOptions(request ProviderRequest) (BinaryOptions, error) {
	return m.BinaryOptions(request)
}
