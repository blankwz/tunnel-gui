package tunnel

import (
	"sync"

	"tunnel-gui/internal/config"
)

const (
	StateStopped  = "stopped"
	StateStarting = "starting"
	StateRunning  = "running"
	StateError    = "error"

	EventStatus = "tunnel:status"
	EventLog    = "tunnel:log"
	EventURL    = "tunnel:url"

	SegmentLocal  = "local"
	SegmentTunnel = "tunnel"
	SegmentRemote = "remote"

	MaxLogLines = 500
)

// Emitter abstracts Wails runtime.EventsEmit for decoupled testing.
type Emitter interface {
	Emit(eventName string, data ...interface{})
}

type noopEmitter struct{}

func (noopEmitter) Emit(string, ...interface{}) {}

// ErrorHint provides structured, actionable troubleshooting guidance for common tunnel errors.
type ErrorHint struct {
	Code     string `json:"code"`               // Machine-readable code
	Segment  string `json:"segment"`            // "local" | "tunnel" | "remote"
	Title    string `json:"title"`              // Short Chinese headline
	Detail   string `json:"detail"`             // Clear explanation + how to fix
	QuickFix string `json:"quickFix,omitempty"` // Optional UI quick action
	DocTitle string `json:"docTitle,omitempty"` // Optional doc link label
	DocURL   string `json:"docUrl,omitempty"`   // Optional doc URL
}

// NodeStatus represents the live runtime state of a single LocalNode -> Remote mapping.
type NodeStatus struct {
	NodeID         string     `json:"nodeId"`
	State          string     `json:"state"` // "stopped" | "starting" | "running" | "error"
	PublicURL      string     `json:"publicUrl"`
	Subdomain      string     `json:"subdomain,omitempty"`
	RemotePort     int        `json:"remotePort,omitempty"`
	ReconnectCount int        `json:"reconnectCount,omitempty"`
	Error          string     `json:"error,omitempty"`
	ErrorHint      *ErrorHint `json:"errorHint,omitempty"`
}

// TunnelRuntimeStatus represents the live state of one TunnelProfile.
type TunnelRuntimeStatus struct {
	TunnelID       string     `json:"tunnelId"`
	Provider       string     `json:"provider"`
	State          string     `json:"state"`
	StartedAt      int64      `json:"startedAt"`
	ActiveProtocol string     `json:"activeProtocol,omitempty"`
	TUNBypassed    bool       `json:"tunBypassed,omitempty"`
	ReconnectCount int        `json:"reconnectCount,omitempty"`
	Error          string     `json:"error,omitempty"`
	ErrorHint      *ErrorHint `json:"errorHint,omitempty"`
}

// StatusSnapshot is sent to the frontend whenever overall, per-tunnel, or per-node state changes.
type StatusSnapshot struct {
	State     string                         `json:"state"`
	Provider  string                         `json:"provider"`
	PublicURL string                         `json:"publicUrl"` // Primary running URL (used by tray copy)
	StartedAt int64                          `json:"startedAt"` // Earliest running timestamp; 0 if stopped
	Error     string                         `json:"error"`
	ErrorHint *ErrorHint                     `json:"errorHint,omitempty"`
	Tunnels   map[string]TunnelRuntimeStatus `json:"tunnels"`
	Nodes     map[string]NodeStatus          `json:"nodes"`
}

// LogEntry represents a single captured log line.
type LogEntry struct {
	Timestamp string `json:"timestamp"`
	TunnelID  string `json:"tunnelId,omitempty"`
	Stream    string `json:"stream"` // "frpc" | "cloudflared" | "system"
	Line      string `json:"line"`
}

// LogBuffer is a bounded, concurrency-safe log buffer keeping the most recent MaxLogLines entries.
type LogBuffer struct {
	mu      sync.RWMutex
	max     int
	entries []LogEntry
}

// NewLogBuffer creates a LogBuffer with capacity max (defaults to MaxLogLines if <= 0).
func NewLogBuffer(max int) *LogBuffer {
	if max <= 0 {
		max = MaxLogLines
	}
	return &LogBuffer{
		max:     max,
		entries: make([]LogEntry, 0, max),
	}
}

// Append adds a LogEntry, evicting the oldest entry if capacity is exceeded.
func (b *LogBuffer) Append(entry LogEntry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.entries) >= b.max {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = entry
		return
	}
	b.entries = append(b.entries, entry)
}

// Snapshot returns a copy of all buffered log entries in chronological order.
func (b *LogBuffer) Snapshot() []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]LogEntry, len(b.entries))
	copy(out, b.entries)
	return out
}

// Clear empties the log buffer.
func (b *LogBuffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = b.entries[:0]
}

// ProviderCallbacks bridges a pluggable Provider back to the unified Manager.
type ProviderCallbacks struct {
	BinaryPath       string // Path to external binary if needed (e.g. cloudflared)
	EmitLog          func(stream, line string)
	SetSecrets       func(secrets []string)
	UpdateNode       func(ns NodeStatus)
	UpdateGlobal     func(state, errMsg string, hint *ErrorHint)
	UpdateTunnelMeta func(activeProtocol string, tunBypassed bool, reconnectCount int)
}

// Provider is the pluggable tunnel engine interface.
// Future engines (SSH reverse tunnel, Tailscale Funnel, Ngrok, etc.) implement this interface.
type Provider interface {
	ID() string
	Start(cfg config.Config, cb ProviderCallbacks) error
	Stop() error
}

// NodeController is an optional interface implemented by Providers that support
// starting and stopping individual local port lines without interrupting other live lines.
type NodeController interface {
	StartNode(cfg config.Config, nodeID string, cb ProviderCallbacks) error
	StopNode(nodeID string) error
}
