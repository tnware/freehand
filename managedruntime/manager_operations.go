package managedruntime

import "errors"

func (m *Manager) admitLocked() error {
	if m.closed {
		return ErrNotReady
	}
	if m.initErr != nil {
		return m.initErr
	}
	if m.busy {
		return ErrBusy
	}
	return nil
}

func (m *Manager) operation(id string, f func(*worker) error) error {
	m.mu.Lock()
	if err := m.admitLocked(); err != nil {
		m.mu.Unlock()
		return err
	}
	w := m.workers[id]
	if w == nil {
		m.mu.Unlock()
		return errors.New("Choose an existing managed runtime instance.")
	}
	if m.admitting[id] {
		m.mu.Unlock()
		return ErrBusy
	}
	// Fence this instance until the worker takes ownership. Inventory changes
	// must observe the reservation even before the worker sets its busy flag.
	m.admitting[id] = true
	m.mu.Unlock()
	err := f(w)
	m.mu.Lock()
	delete(m.admitting, id)
	m.mu.Unlock()
	return err
}

// Install asynchronously installs the pinned runtime, reusing a verified
// installation if present. It also replaces an older or damaged runtime, and
// llama.cpp and whisper.cpp keep their chosen binary. Downloaded models stay
// unless the new runtime cannot load them. See [Status].UpdateAvailable. A
// fresh installation uses CPU for llama.cpp and whisper.cpp. NeMo chooses its
// own backend. Stop the instance first and wait
// for completion with [Manager.WaitOperation] before downloading models.
func (m *Manager) Install(r InstanceRequest) error {
	return m.install(r.InstanceID, (*worker).Install)
}

// InstallBackend asynchronously installs or switches the binary for a stopped
// llama.cpp or whisper.cpp instance. See [Manager.GetBinaryOptions] for host
// requirements. Use [Manager.Install] for NeMo.
func (m *Manager) InstallBackend(r BackendRequest) error {
	if r.Backend != "cpu" && r.Backend != "cuda" && r.Backend != "metal" {
		return errors.New("Choose a supported runtime binary.")
	}
	return m.install(r.InstanceID, func(w *worker) error { return w.InstallBackend(r.Backend) })
}

func (m *Manager) install(id string, install func(*worker) error) error {
	return m.operation(id, func(w *worker) error {
		m.mu.Lock()
		for _, other := range m.workers {
			if other != w && other.providerProcess == w.providerProcess {
				m.mu.Unlock()
				return errors.New("Resolve duplicate runtime installations before installing this provider. Existing installations and saved selections have been preserved.")
			}
		}
		for _, other := range m.retired {
			if other.providerProcess == w.providerProcess {
				m.mu.Unlock()
				return errors.New("Wait for the previous runtime installation to finish stopping.")
			}
		}
		m.mu.Unlock()
		return install(w)
	})
}

// RefreshCatalog asynchronously reads and checks the local binary and model
// files. Other operations skip files that passed before and have not changed.
// It does not download models or start an inference server.
func (m *Manager) RefreshCatalog(r InstanceRequest) error {
	return m.operation(r.InstanceID, (*worker).RefreshCatalog)
}

// Start requests an asynchronous launch of the installed selection. It never
// downloads missing files. Use [Manager.WaitReady] to wait for the result and
// resolve an endpoint for a specific role.
func (m *Manager) Start(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Start) }

// Stop asynchronously shuts down the instance and keeps its installation.
// Wait for completion before modifying runtime files.
func (m *Manager) Stop(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Stop) }

// Restart stops the instance and launches its installed selection as one
// asynchronous operation. A failed stop prevents the replacement launch.
func (m *Manager) Restart(r InstanceRequest) error {
	return m.operation(r.InstanceID, (*worker).Restart)
}

// Cancel requests cancellation of the current operation without waiting for
// it to finish. It has no effect on an idle instance. To stop a running server,
// use [Manager.Stop].
func (m *Manager) Cancel(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Cancel) }

// Remove asynchronously stops the instance and deletes its installation,
// including all downloaded models. The inventory entry remains. To delete it
// as well, wait for success and then call [Manager.DeleteInstance].
func (m *Manager) Remove(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Remove) }

// DownloadModel asynchronously acquires and verifies one model and any
// required companion files. The runtime must be installed and stopped. If the
// model needs a newer runtime, it returns [ErrUpdateRequired]. See
// [Model].RequiresUpdate.
// Downloading a model leaves the instance's saved selection unchanged.
func (m *Manager) DownloadModel(r ModelRequest) error {
	return m.operation(r.InstanceID, func(w *worker) error { return w.DownloadModel(r.Model) })
}

// RemoveModel asynchronously deletes one model's local files. If the model
// is selected, the manager stops the instance first. The saved selection
// remains in place.
func (m *Manager) RemoveModel(r ModelRequest) error {
	return m.operation(r.InstanceID, func(w *worker) error { return w.RemoveModel(r.Model) })
}
