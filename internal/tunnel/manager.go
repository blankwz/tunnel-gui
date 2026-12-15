package tunnel

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"tunnel-gui/internal/config"
)

// Manager orchestrates all pluggable tunnel Providers and exposes unified status & logs.
type Manager struct {
	mu        sync.Mutex
	emitter   Emitter
	logs      *LogBuffer
	providers map[string]Provider
	active    Provider
	secrets   []string
	status    StatusSnapshot
}

// NewManager creates a unified Manager pre-registered with built-in CF and FRP providers.
func NewManager(emitter Emitter) *Manager {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	m := &Manager{
		emitter:   emitter,
		logs:      NewLogBuffer(MaxLogLines),
		providers: make(map[string]Provider),
		status: StatusSnapshot{
			State: StateStopped,
			Nodes: make(map[string]NodeStatus),
		},
	}
	m.RegisterProvider(NewCFProvider(config.ProviderCFQuick))
	m.RegisterProvider(NewCFProvider(config.ProviderCFZeroTrust))
	m.RegisterProvider(NewFRPProvider(config.ProviderFRPHTTPS))
	m.RegisterProvider(NewFRPProvider(config.ProviderFRPTCP))
	return m
}

// RegisterProvider adds or replaces a tunnel Provider by its ID (enables future extensions).
func (m *Manager) RegisterProvider(p Provider) {
	if p == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.providers[p.ID()] = p
}

// SetEmitter replaces the event emitter once Wails OnStartup provides a context.
func (m *Manager) SetEmitter(emitter Emitter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if emitter == nil {
		emitter = noopEmitter{}
	}
	m.emitter = emitter
}

// Status returns a deep-copied snapshot of the current tunnel state.
func (m *Manager) Status() StatusSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cloneStatusLocked()
}

func (m *Manager) cloneStatusLocked() StatusSnapshot {
	cp := m.status
	cp.Nodes = make(map[string]NodeStatus, len(m.status.Nodes))
	for k, v := range m.status.Nodes {
		cp.Nodes[k] = v
	}
	return cp
}

// Logs returns the buffered log entries (up to 500 lines).
func (m *Manager) Logs() []LogEntry {
	return m.logs.Snapshot()
}

// ClearLogs clears the in-memory log buffer.
func (m *Manager) ClearLogs() {
	m.logs.Clear()
}

// buildCallbacks constructs the ProviderCallbacks bridge for the active provider.
func (m *Manager) buildCallbacks(cfBinaryPath string) ProviderCallbacks {
	return ProviderCallbacks{
		BinaryPath: cfBinaryPath,
		EmitLog: func(stream, line string) {
			m.appendLog(stream, line)
		},
		SetSecrets: func(secrets []string) {
			m.mu.Lock()
			m.secrets = append([]string(nil), secrets...)
			m.mu.Unlock()
		},
		UpdateNode: func(ns NodeStatus) {
			m.mu.Lock()
			m.status.Nodes[ns.NodeID] = ns
			// Sync top-level PublicURL to any running node for tray copy
			if ns.State == StateRunning && ns.PublicURL != "" {
				if m.status.PublicURL == "" {
					m.status.PublicURL = ns.PublicURL
				}
			} else if ns.State == StateStopped {
				firstURL := ""
				for _, cur := range m.status.Nodes {
					if cur.State == StateRunning && cur.PublicURL != "" {
						firstURL = cur.PublicURL
						break
					}
				}
				m.status.PublicURL = firstURL
			}
			snap := m.cloneStatusLocked()
			em := m.emitter
			m.mu.Unlock()
			em.Emit(EventStatus, snap)
			if ns.PublicURL != "" {
				em.Emit(EventURL, ns.PublicURL)
			}
		},
		UpdateGlobal: func(state, errMsg string, hint *ErrorHint) {
			m.mu.Lock()
			m.status.State = state
			if errMsg != "" {
				m.status.Error = SanitizeLogLine(errMsg, m.secrets...)
			} else if state == StateRunning || state == StateStopped {
				m.status.Error = ""
			}
			if hint != nil {
				m.status.ErrorHint = hint
			} else if state == StateRunning || state == StateStopped {
				m.status.ErrorHint = nil
			}
			if state == StateStopped || state == StateError {
				m.status.StartedAt = 0
				m.active = nil
				m.secrets = nil
			}
			snap := m.cloneStatusLocked()
			em := m.emitter
			m.mu.Unlock()
			em.Emit(EventStatus, snap)
		},
	}
}

// Start launches the Provider specified by cfg.Provider for all enabled nodes.
func (m *Manager) Start(cfg config.Config, cfBinaryPath string) error {
	cfg.Normalize()

	m.mu.Lock()
	if m.active != nil {
		m.mu.Unlock()
		return errors.New("隧道正在运行中，请先停止当前隧道")
	}
	prov, ok := m.providers[cfg.Provider]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("未注册的隧道引擎: %s", cfg.Provider)
	}

	m.active = prov
	m.secrets = nil
	m.status = StatusSnapshot{
		State:     StateStarting,
		Provider:  cfg.Provider,
		PublicURL: "",
		StartedAt: time.Now().UnixMilli(),
		Error:     "",
		ErrorHint: nil,
		Nodes:     make(map[string]NodeStatus),
	}
	snap := m.cloneStatusLocked()
	em := m.emitter
	m.mu.Unlock()

	em.Emit(EventStatus, snap)

	cb := m.buildCallbacks(cfBinaryPath)

	if err := prov.Start(cfg, cb); err != nil {
		m.mu.Lock()
		m.active = nil
		if m.status.State == StateStarting {
			m.status.State = StateError
			m.status.StartedAt = 0
			m.status.Error = SanitizeLogLine(err.Error(), m.secrets...)
		}
		snap := m.cloneStatusLocked()
		em := m.emitter
		m.mu.Unlock()
		em.Emit(EventStatus, snap)
		return err
	}
	return nil
}

// StartNode starts a single LocalNode (hot-adding it if the same Provider is already running).
func (m *Manager) StartNode(cfg config.Config, nodeID, cfBinaryPath string) error {
	cfg.Normalize()

	m.mu.Lock()
	prov, ok := m.providers[cfg.Provider]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("未注册的隧道引擎: %s", cfg.Provider)
	}
	if m.active != nil && m.active.ID() != prov.ID() {
		m.mu.Unlock()
		return errors.New("已有其他引擎隧道正在运行，请先停止")
	}
	wasIdle := m.active == nil
	if wasIdle {
		m.active = prov
		m.secrets = nil
		m.status = StatusSnapshot{
			State:     StateStarting,
			Provider:  cfg.Provider,
			PublicURL: "",
			StartedAt: time.Now().UnixMilli(),
			Nodes:     make(map[string]NodeStatus),
		}
	}
	m.status.Nodes[nodeID] = NodeStatus{NodeID: nodeID, State: StateStarting}
	snap := m.cloneStatusLocked()
	em := m.emitter
	m.mu.Unlock()

	em.Emit(EventStatus, snap)
	cb := m.buildCallbacks(cfBinaryPath)

	if nc, ok := prov.(NodeController); ok {
		if err := nc.StartNode(cfg, nodeID, cb); err != nil {
			m.mu.Lock()
			if wasIdle {
				m.active = nil
				m.status.State = StateError
				m.status.StartedAt = 0
				m.status.Error = SanitizeLogLine(err.Error(), m.secrets...)
			}
			m.status.Nodes[nodeID] = NodeStatus{NodeID: nodeID, State: StateError, Error: err.Error()}
			snap := m.cloneStatusLocked()
			em := m.emitter
			m.mu.Unlock()
			em.Emit(EventStatus, snap)
			return err
		}
		return nil
	}
	return m.Start(cfg, cfBinaryPath)
}

// StopNode stops a single LocalNode without interrupting other running lines.
func (m *Manager) StopNode(nodeID string) error {
	m.mu.Lock()
	active := m.active
	m.mu.Unlock()
	if active == nil {
		return nil
	}
	if nc, ok := active.(NodeController); ok {
		return nc.StopNode(nodeID)
	}
	return m.Stop()
}

// Stop gracefully shuts down the active tunnel Provider.
func (m *Manager) Stop() error {
	m.mu.Lock()
	active := m.active
	m.mu.Unlock()

	if active == nil {
		return nil
	}
	err := active.Stop()

	m.mu.Lock()
	m.active = nil
	m.secrets = nil
	if m.status.State != StateStopped {
		m.status.State = StateStopped
		m.status.StartedAt = 0
		m.status.Error = ""
		m.status.ErrorHint = nil
		for id := range m.status.Nodes {
			m.status.Nodes[id] = NodeStatus{NodeID: id, State: StateStopped}
		}
	}
	snap := m.cloneStatusLocked()
	em := m.emitter
	m.mu.Unlock()
	em.Emit(EventStatus, snap)
	return err
}

func (m *Manager) appendLog(stream, line string) {
	m.mu.Lock()
	secrets := append([]string(nil), m.secrets...)
	em := m.emitter
	m.mu.Unlock()

	clean := SanitizeLogLine(line, secrets...)
	entry := LogEntry{
		Timestamp: time.Now().Format("15:04:05"),
		Stream:    stream,
		Line:      clean,
	}
	m.logs.Append(entry)
	em.Emit(EventLog, entry)
}
