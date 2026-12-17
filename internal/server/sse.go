package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
)

type sseMessage struct {
	event string
	data  []byte
}

// EventBroker fans out tunnel/deployer/downloader events to all connected SSE clients
// and implements tunnel.Emitter so Manager and Deployer can emit directly into it.
type EventBroker struct {
	mu      sync.RWMutex
	clients map[chan sseMessage]struct{}
	closed  bool
}

// NewEventBroker creates a new SSE event broker.
func NewEventBroker() *EventBroker {
	return &EventBroker{
		clients: make(map[chan sseMessage]struct{}),
	}
}

// Emit implements tunnel.Emitter (and vps.Deployer emitter).
func (b *EventBroker) Emit(eventName string, data ...interface{}) {
	var payload interface{}
	if len(data) == 1 {
		payload = data[0]
	} else if len(data) > 1 {
		payload = data
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}

	msg := sseMessage{
		event: eventName,
		data:  raw,
	}

	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for ch := range b.clients {
		select {
		case ch <- msg:
		default:
			// Drop oldest-style overflow for slow clients so we never block tunnel goroutines
		}
	}
}

// Subscribe registers a new SSE listener channel and returns a cleanup function.
func (b *EventBroker) Subscribe() (chan sseMessage, func()) {
	ch := make(chan sseMessage, 128)
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	b.clients[ch] = struct{}{}
	b.mu.Unlock()

	return ch, func() {
		b.mu.Lock()
		if _, ok := b.clients[ch]; ok {
			delete(b.clients, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
}

// Close disconnects all active SSE subscribers.
func (b *EventBroker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for ch := range b.clients {
		delete(b.clients, ch)
		close(ch)
	}
}

// ServeHTTP streams Server-Sent Events to the HTTP client until disconnect or shutdown.
func (b *EventBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := b.Subscribe()
	defer unsub()

	// Send initial handshake comment so EventSource fires onopen immediately
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", msg.event, msg.data)
			flusher.Flush()
		}
	}
}
