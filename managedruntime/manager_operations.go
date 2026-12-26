package managedruntime

import (
	"errors"
)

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
	m.busy = true
	m.mu.Unlock()
	err := f(w)
	m.finish(nil, false)
	return err
}

func (m *Manager) Install(r InstanceRequest) error {
	return m.install(r.InstanceID, (*worker).Install)
}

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

func (m *Manager) RefreshCatalog(r InstanceRequest) error {
	return m.operation(r.InstanceID, (*worker).RefreshCatalog)
}

func (m *Manager) Start(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Start) }

func (m *Manager) Stop(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Stop) }

func (m *Manager) Restart(r InstanceRequest) error {
	return m.operation(r.InstanceID, (*worker).Restart)
}

func (m *Manager) Cancel(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Cancel) }

func (m *Manager) Remove(r InstanceRequest) error { return m.operation(r.InstanceID, (*worker).Remove) }

func (m *Manager) DownloadModel(r ModelRequest) error {
	return m.operation(r.InstanceID, func(w *worker) error { return w.DownloadModel(r.Model) })
}

func (m *Manager) RemoveModel(r ModelRequest) error {
	return m.operation(r.InstanceID, func(w *worker) error { return w.RemoveModel(r.Model) })
}
