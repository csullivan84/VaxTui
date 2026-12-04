package mcp

import "sync"

// ServerStatus is a server's latest connection or sign-in state, for the UI.
// It is per server, not per session: sessions are per conversation and close
// when idle, which is routine and changes nothing here.
type ServerStatus struct {
	// State is "" (not connected yet), connected, failed, signing_in,
	// signed_in, sign_in_failed, sign_in_required or signed_out.
	State   string
	Message string // why, for failed and sign_in_failed
}

type statuses struct {
	mu       sync.Mutex
	byServer map[string]ServerStatus
	onChange func(server string, prev, next ServerStatus)
}

// OnStatusChange sets f to be called, in order, with each change of a
// server's status. Set it before the Manager is used.
func (m *Manager) OnStatusChange(f func(server string, prev, next ServerStatus)) {
	m.statuses.mu.Lock()
	defer m.statuses.mu.Unlock()
	m.statuses.onChange = f
}

// Status returns server's status.
func (m *Manager) Status(server string) ServerStatus {
	m.statuses.mu.Lock()
	defer m.statuses.mu.Unlock()
	return m.statuses.byServer[server]
}

func (m *Manager) setStatus(server, state, message string) {
	m.statuses.mu.Lock()
	defer m.statuses.mu.Unlock()
	next := ServerStatus{State: state, Message: message}
	prev := m.statuses.byServer[server]
	if prev == next {
		return
	}
	if m.statuses.byServer == nil {
		m.statuses.byServer = map[string]ServerStatus{}
	}
	m.statuses.byServer[server] = next
	if m.statuses.onChange != nil {
		m.statuses.onChange(server, prev, next)
	}
}

// clearSigningIn returns a server whose sign-in was canceled to "".
func (m *Manager) clearSigningIn(server string) {
	if m.Status(server).State == "signing_in" {
		m.setStatus(server, "", "")
	}
}

// ForgetStatus drops a deleted server's status, without a change event.
func (m *Manager) ForgetStatus(server string) {
	m.statuses.mu.Lock()
	defer m.statuses.mu.Unlock()
	delete(m.statuses.byServer, server)
}

// ForgetSignIn drops server's status, without a change event, if it is about
// a login: the login was dropped because the server moved to another origin.
// A connection's status stays until the next connect replaces it.
func (m *Manager) ForgetSignIn(server string) {
	m.statuses.mu.Lock()
	defer m.statuses.mu.Unlock()
	switch m.statuses.byServer[server].State {
	case "signing_in", "signed_in", "sign_in_failed", "sign_in_required", "signed_out":
		delete(m.statuses.byServer, server)
	}
}
