package tunnel

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"tunnel-gui/internal/config"
)

// ProviderFactory constructs a fresh Provider instance for a TunnelProfile.
type ProviderFactory func() Provider

type tunnelRuntime struct {
	tunnelID   string
	tunnelName string
	provider   Provider
	secrets    []string
}

// Manager orchestrates multiple concurrent tunnel runtimes (one per TunnelProfile)
// and exposes unified status & logs to the desktop UI.
type Manager struct {
	mu         sync.Mutex
	emitter    Emitter
	logs       *LogBuffer
	fileLogger *RotatingLogWriter
	factories  map[string]ProviderFactory
	runtimes   map[string]*tunnelRuntime // keyed by TunnelProfile.ID
	nodeOwner  map[string]string         // nodeID -> tunnelID
	status     StatusSnapshot
}

// NewManager creates a unified Manager pre-registered with built-in CF and FRP factories.
func NewManager(emitter Emitter) *Manager {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	m := &Manager{
		emitter:   emitter,
		logs:      NewLogBuffer(MaxLogLines),
		factories: make(map[string]ProviderFactory),
		runtimes:  make(map[string]*tunnelRuntime),
		nodeOwner: make(map[string]string),
		status: StatusSnapshot{
			State:   StateStopped,
			Tunnels: make(map[string]TunnelRuntimeStatus),
			Nodes:   make(map[string]NodeStatus),
		},
	}
	m.RegisterProviderFactory(config.ProviderCFQuick, func() Provider { return NewCFProvider(config.ProviderCFQuick) })
	m.RegisterProviderFactory(config.ProviderCFZeroTrust, func() Provider { return NewCFProvider(config.ProviderCFZeroTrust) })
	m.RegisterProviderFactory(config.ProviderFRPHTTPS, func() Provider { return NewFRPProvider(config.ProviderFRPHTTPS) })
	m.RegisterProviderFactory(config.ProviderFRPTCP, func() Provider { return NewFRPProvider(config.ProviderFRPTCP) })
	return m
}

// RegisterProviderFactory registers a Provider constructor for a given engine ID.
func (m *Manager) RegisterProviderFactory(providerID string, factory ProviderFactory) {
	if providerID == "" || factory == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.factories[providerID] = factory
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

// Status returns a deep-copied snapshot of the current multi-tunnel state.
func (m *Manager) Status() StatusSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cloneStatusLocked()
}

func (m *Manager) cloneStatusLocked() StatusSnapshot {
	cp := m.status
	cp.Tunnels = make(map[string]TunnelRuntimeStatus, len(m.status.Tunnels))
	for k, v := range m.status.Tunnels {
		cp.Tunnels[k] = v
	}
	cp.Nodes = make(map[string]NodeStatus, len(m.status.Nodes))
	for k, v := range m.status.Nodes {
		cp.Nodes[k] = v
	}
	return cp
}

// recomputeAggregateLocked derives top-level StatusSnapshot fields from per-tunnel & per-node states.
func (m *Manager) recomputeAggregateLocked() {
	anyRunning := false
	anyStarting := false
	var firstErr string
	var firstHint *ErrorHint
	var earliestStart int64

	for _, ts := range m.status.Tunnels {
		switch ts.State {
		case StateRunning:
			anyRunning = true
			if ts.StartedAt > 0 && (earliestStart == 0 || ts.StartedAt < earliestStart) {
				earliestStart = ts.StartedAt
			}
		case StateStarting:
			anyStarting = true
			if ts.StartedAt > 0 && (earliestStart == 0 || ts.StartedAt < earliestStart) {
				earliestStart = ts.StartedAt
			}
			if firstHint == nil && ts.ErrorHint != nil {
				firstHint = ts.ErrorHint
			}
		case StateError:
			if firstErr == "" && ts.Error != "" {
				firstErr = ts.Error
			}
			if firstHint == nil && ts.ErrorHint != nil {
				firstHint = ts.ErrorHint
			}
		}
	}

	firstURL := ""
	for _, ns := range m.status.Nodes {
		if ns.State == StateRunning && ns.PublicURL != "" {
			firstURL = ns.PublicURL
			break
		}
	}
	m.status.PublicURL = firstURL

	if anyRunning {
		m.status.State = StateRunning
		m.status.StartedAt = earliestStart
		if firstHint == nil {
			m.status.Error = ""
			m.status.ErrorHint = nil
		}
	} else if anyStarting {
		m.status.State = StateStarting
		m.status.StartedAt = earliestStart
		m.status.ErrorHint = firstHint
	} else if firstErr != "" || firstHint != nil {
		m.status.State = StateError
		m.status.StartedAt = 0
		m.status.Error = firstErr
		m.status.ErrorHint = firstHint
	} else {
		m.status.State = StateStopped
		m.status.StartedAt = 0
		m.status.Error = ""
		m.status.ErrorHint = nil
	}
}

// Logs returns the buffered log entries (up to 500 lines).
func (m *Manager) Logs() []LogEntry {
	return m.logs.Snapshot()
}

// ClearLogs clears the in-memory log buffer.
func (m *Manager) ClearLogs() {
	m.logs.Clear()
}

// SetLogFile enables persistent rotating disk logging at the given file path.
func (m *Manager) SetLogFile(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(path) == "" {
		m.fileLogger = nil
		return
	}
	m.fileLogger = NewRotatingLogWriter(path, defaultMaxLogFileBytes)
}

// LogFilePath returns the active persistent log file path (empty if disabled).
func (m *Manager) LogFilePath() string {
	m.mu.Lock()
	fl := m.fileLogger
	m.mu.Unlock()
	if fl == nil {
		return ""
	}
	return fl.Path()
}

func (m *Manager) buildCallbacks(rt *tunnelRuntime, cfBinaryPath string, multiMode bool) ProviderCallbacks {
	prefix := ""
	if multiMode && rt.tunnelName != "" {
		prefix = fmt.Sprintf("[%s] ", rt.tunnelName)
	}
	return ProviderCallbacks{
		BinaryPath: cfBinaryPath,
		EmitLog: func(stream, line string) {
			m.appendLog(rt.tunnelID, stream, prefix+line)
		},
		SetSecrets: func(secrets []string) {
			m.mu.Lock()
			rt.secrets = append([]string(nil), secrets...)
			m.mu.Unlock()
		},
		UpdateNode: func(ns NodeStatus) {
			m.mu.Lock()
			m.status.Nodes[ns.NodeID] = ns
			m.recomputeAggregateLocked()
			snap := m.cloneStatusLocked()
			em := m.emitter
			m.mu.Unlock()
			em.Emit(EventStatus, snap)
			if ns.PublicURL != "" {
				em.Emit(EventURL, ns.PublicURL)
			}
		},
		UpdateTunnelMeta: func(activeProtocol string, tunBypassed bool, reconnectCount int) {
			m.mu.Lock()
			ts := m.status.Tunnels[rt.tunnelID]
			ts.TunnelID = rt.tunnelID
			ts.Provider = rt.provider.ID()
			if activeProtocol != "" {
				ts.ActiveProtocol = activeProtocol
			}
			ts.TUNBypassed = tunBypassed
			if reconnectCount >= 0 {
				ts.ReconnectCount = reconnectCount
			}
			m.status.Tunnels[rt.tunnelID] = ts
			snap := m.cloneStatusLocked()
			em := m.emitter
			m.mu.Unlock()
			em.Emit(EventStatus, snap)
		},
		UpdateGlobal: func(state, errMsg string, hint *ErrorHint) {
			m.mu.Lock()
			ts := m.status.Tunnels[rt.tunnelID]
			ts.TunnelID = rt.tunnelID
			ts.Provider = rt.provider.ID()
			ts.State = state
			if errMsg != "" {
				ts.Error = SanitizeLogLine(errMsg, rt.secrets...)
			} else if state == StateRunning || state == StateStopped {
				ts.Error = ""
			}
			if hint != nil {
				ts.ErrorHint = hint
			} else if state == StateRunning || state == StateStopped {
				ts.ErrorHint = nil
			}
			if state == StateStopped || state == StateError {
				ts.StartedAt = 0
				delete(m.runtimes, rt.tunnelID)
			}
			m.status.Tunnels[rt.tunnelID] = ts
			m.recomputeAggregateLocked()
			snap := m.cloneStatusLocked()
			em := m.emitter
			m.mu.Unlock()
			em.Emit(EventStatus, snap)
		},
	}
}

// Start launches ALL configured tunnels that have at least 1 enabled node (or CF Zero Trust tunnels).
func (m *Manager) Start(cfg config.Config, cfBinaryPath string) error {
	cfg.Normalize()
	if len(cfg.Tunnels) == 0 {
		return errors.New("未配置任何隧道")
	}

	var errs []string
	startedAny := false
	for _, t := range cfg.Tunnels {
		subCfg, _, ok := cfg.ConfigForTunnel(t.ID)
		if !ok {
			continue
		}
		// Skip tunnels with no enabled nodes (except CF Zero Trust which routes in CF Dashboard)
		if t.Provider != config.ProviderCFZeroTrust && len(subCfg.EnabledNodes()) == 0 {
			continue
		}
		if err := m.StartTunnelByID(cfg, t.ID, cfBinaryPath); err != nil {
			errs = append(errs, fmt.Sprintf("[%s] %v", t.Name, err))
		} else {
			startedAny = true
		}
	}

	if !startedAny && len(errs) == 0 {
		return errors.New("请至少启用一个本机端口节点")
	}
	if len(errs) > 0 && !startedAny {
		return errors.New(strings.Join(errs, "；"))
	}
	return nil
}

// StartTunnelByID starts a single TunnelProfile independently without affecting other running tunnels.
func (m *Manager) StartTunnelByID(cfg config.Config, tunnelID, cfBinaryPath string) error {
	cfg.Normalize()
	subCfg, prof, ok := cfg.ConfigForTunnel(tunnelID)
	if !ok {
		return fmt.Errorf("未找到隧道配置: %s", tunnelID)
	}

	m.mu.Lock()
	if _, running := m.runtimes[tunnelID]; running {
		m.mu.Unlock()
		return nil // already running
	}
	factory, ok := m.factories[prof.Provider]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("未注册的隧道引擎: %s", prof.Provider)
	}

	rt := &tunnelRuntime{
		tunnelID:   prof.ID,
		tunnelName: prof.Name,
		provider:   factory(),
	}
	m.runtimes[prof.ID] = rt
	for _, n := range subCfg.Nodes {
		m.nodeOwner[n.ID] = prof.ID
	}
	m.status.Provider = prof.Provider
	m.status.Tunnels[prof.ID] = TunnelRuntimeStatus{
		TunnelID:  prof.ID,
		Provider:  prof.Provider,
		State:     StateStarting,
		StartedAt: time.Now().UnixMilli(),
	}
	m.recomputeAggregateLocked()
	snap := m.cloneStatusLocked()
	em := m.emitter
	multiMode := len(cfg.Tunnels) > 1
	m.mu.Unlock()

	em.Emit(EventStatus, snap)
	cb := m.buildCallbacks(rt, cfBinaryPath, multiMode)

	if err := rt.provider.Start(subCfg, cb); err != nil {
		m.mu.Lock()
		delete(m.runtimes, prof.ID)
		ts := m.status.Tunnels[prof.ID]
		if ts.State == StateStarting {
			ts.State = StateError
			ts.StartedAt = 0
			ts.Error = SanitizeLogLine(err.Error(), rt.secrets...)
			m.status.Tunnels[prof.ID] = ts
		}
		m.recomputeAggregateLocked()
		snap := m.cloneStatusLocked()
		em := m.emitter
		m.mu.Unlock()
		em.Emit(EventStatus, snap)
		return err
	}
	return nil
}

// StopTunnelByID gracefully shuts down a single TunnelProfile while leaving other tunnels running.
func (m *Manager) StopTunnelByID(tunnelID string) error {
	m.mu.Lock()
	rt := m.runtimes[tunnelID]
	m.mu.Unlock()
	if rt == nil {
		return nil
	}

	err := rt.provider.Stop()

	m.mu.Lock()
	delete(m.runtimes, tunnelID)
	ts := m.status.Tunnels[tunnelID]
	ts.TunnelID = tunnelID
	ts.Provider = rt.provider.ID()
	ts.State = StateStopped
	ts.StartedAt = 0
	ts.Error = ""
	ts.ErrorHint = nil
	m.status.Tunnels[tunnelID] = ts

	for nodeID, ownerID := range m.nodeOwner {
		if ownerID == tunnelID {
			m.status.Nodes[nodeID] = NodeStatus{NodeID: nodeID, State: StateStopped}
		}
	}
	m.recomputeAggregateLocked()
	snap := m.cloneStatusLocked()
	em := m.emitter
	m.mu.Unlock()
	em.Emit(EventStatus, snap)
	return err
}

// Stop gracefully shuts down ALL running tunnels in parallel.
func (m *Manager) Stop() error {
	m.mu.Lock()
	ids := make([]string, 0, len(m.runtimes))
	for id := range m.runtimes {
		ids = append(ids, id)
	}
	m.mu.Unlock()

	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	for _, id := range ids {
		wg.Add(1)
		go func(tid string) {
			defer wg.Done()
			if err := m.StopTunnelByID(tid); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	return firstErr
}

// StartNode starts a single LocalNode on its assigned TunnelProfile (hot-adding if that tunnel is already running).
func (m *Manager) StartNode(cfg config.Config, nodeID, cfBinaryPath string) error {
	cfg.Normalize()
	var targetNode *config.LocalNode
	for i := range cfg.Nodes {
		if cfg.Nodes[i].ID == nodeID {
			n := cfg.Nodes[i]
			targetNode = &n
			break
		}
	}
	if targetNode == nil {
		return fmt.Errorf("未找到节点: %s", nodeID)
	}

	subCfg, prof, ok := cfg.ConfigForTunnel(targetNode.TunnelID)
	if !ok {
		return fmt.Errorf("未找到节点所属隧道: %s", targetNode.TunnelID)
	}

	m.mu.Lock()
	rt := m.runtimes[prof.ID]
	wasIdle := rt == nil
	if wasIdle {
		factory, exists := m.factories[prof.Provider]
		if !exists {
			m.mu.Unlock()
			return fmt.Errorf("未注册的隧道引擎: %s", prof.Provider)
		}
		rt = &tunnelRuntime{
			tunnelID:   prof.ID,
			tunnelName: prof.Name,
			provider:   factory(),
		}
		m.runtimes[prof.ID] = rt
		m.status.Tunnels[prof.ID] = TunnelRuntimeStatus{
			TunnelID:  prof.ID,
			Provider:  prof.Provider,
			State:     StateStarting,
			StartedAt: time.Now().UnixMilli(),
		}
	}
	m.nodeOwner[nodeID] = prof.ID
	m.status.Nodes[nodeID] = NodeStatus{NodeID: nodeID, State: StateStarting}
	m.recomputeAggregateLocked()
	snap := m.cloneStatusLocked()
	em := m.emitter
	multiMode := len(cfg.Tunnels) > 1
	m.mu.Unlock()

	em.Emit(EventStatus, snap)
	cb := m.buildCallbacks(rt, cfBinaryPath, multiMode)

	if nc, ok := rt.provider.(NodeController); ok {
		if err := nc.StartNode(subCfg, nodeID, cb); err != nil {
			m.mu.Lock()
			if wasIdle {
				delete(m.runtimes, prof.ID)
				ts := m.status.Tunnels[prof.ID]
				ts.State = StateError
				ts.StartedAt = 0
				ts.Error = SanitizeLogLine(err.Error(), rt.secrets...)
				m.status.Tunnels[prof.ID] = ts
			}
			m.status.Nodes[nodeID] = NodeStatus{NodeID: nodeID, State: StateError, Error: err.Error()}
			m.recomputeAggregateLocked()
			snap := m.cloneStatusLocked()
			em := m.emitter
			m.mu.Unlock()
			em.Emit(EventStatus, snap)
			return err
		}
		return nil
	}
	return m.StartTunnelByID(cfg, prof.ID, cfBinaryPath)
}

// StopNode stops a single LocalNode on its owning TunnelProfile without interrupting other lines or tunnels.
func (m *Manager) StopNode(nodeID string) error {
	m.mu.Lock()
	tid := m.nodeOwner[nodeID]
	rt := m.runtimes[tid]
	m.mu.Unlock()
	if rt == nil {
		return nil
	}
	if nc, ok := rt.provider.(NodeController); ok {
		return nc.StopNode(nodeID)
	}
	return m.StopTunnelByID(tid)
}

func (m *Manager) appendLog(tunnelID, stream, line string) {
	m.mu.Lock()
	var secrets []string
	if rt := m.runtimes[tunnelID]; rt != nil {
		secrets = append(secrets, rt.secrets...)
	}
	em := m.emitter
	fl := m.fileLogger
	m.mu.Unlock()

	clean := SanitizeLogLine(line, secrets...)
	entry := LogEntry{
		Timestamp: time.Now().Format("15:04:05"),
		TunnelID:  tunnelID,
		Stream:    stream,
		Line:      clean,
	}
	m.logs.Append(entry)
	if fl != nil {
		fl.WriteEntry(entry)
	}
	em.Emit(EventLog, entry)
}
