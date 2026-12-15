// Package sse implements the debounced Server-Sent Events broadcast broker for live UI updates.
package sse

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Event is a debounced notification pushed over SSE to connected dashboards.
type Event struct {
	Type         string    `json:"type"`
	Timestamp    time.Time `json:"timestamp"`
	BatchSize    int       `json:"batchSize"`
	LastResource string    `json:"lastResource,omitempty"`
	LastAction   string    `json:"lastAction,omitempty"`
}

// BrokerOptions configures debounce timing, heartbeat interval, and metrics hooks.
type BrokerOptions struct {
	DebounceWindow    time.Duration
	HeartbeatInterval time.Duration
	OnClientCount     func(int)
}

// Broker manages SSE subscribers, debounces bursty K8s watch events,
// sends keep-alive heartbeats, and closes all streams cleanly on shutdown.
type Broker struct {
	debounceWindow    time.Duration
	heartbeatInterval time.Duration
	onClientCount     func(int)

	mu         sync.Mutex
	clients    map[chan Event]struct{}
	closed     bool
	done       chan struct{}
	timer      *time.Timer
	pendingCnt int
	lastRes    string
	lastAction string
}

// NewBroker constructs a ready-to-use SSE Broker.
func NewBroker(opts BrokerOptions) *Broker {
	debounce := opts.DebounceWindow
	if debounce <= 0 {
		debounce = 150 * time.Millisecond
	}
	heartbeat := opts.HeartbeatInterval
	if heartbeat <= 0 {
		heartbeat = 15 * time.Second
	}

	return &Broker{
		debounceWindow:    debounce,
		heartbeatInterval: heartbeat,
		onClientCount:     opts.OnClientCount,
		clients:           make(map[chan Event]struct{}),
		done:              make(chan struct{}),
	}
}

// Publish records a cluster mutation and schedules a debounced broadcast.
// Multiple calls within DebounceWindow collapse into a single topology_updated event.
func (b *Broker) Publish(resource, action string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}

	b.pendingCnt++
	b.lastRes = resource
	b.lastAction = action

	if b.timer == nil {
		b.timer = time.AfterFunc(b.debounceWindow, b.flushPending)
	}
}

func (b *Broker) flushPending() {
	b.mu.Lock()
	if b.closed || b.pendingCnt == 0 {
		b.timer = nil
		b.mu.Unlock()
		return
	}
	ev := Event{
		Type:         "topology_updated",
		Timestamp:    time.Now().UTC(),
		BatchSize:    b.pendingCnt,
		LastResource: b.lastRes,
		LastAction:   b.lastAction,
	}
	b.pendingCnt = 0
	b.lastRes = ""
	b.lastAction = ""
	b.timer = nil

	for ch := range b.clients {
		select {
		case ch <- ev:
		default:
			// Slow consumer: drop intermediate notification; next flush will trigger re-sync.
		}
	}
	b.mu.Unlock()
}

// Subscribe registers a new client channel and returns an unsubscribe cleanup function.
func (b *Broker) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 8)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	b.clients[ch] = struct{}{}
	count := len(b.clients)
	b.mu.Unlock()

	if b.onClientCount != nil {
		b.onClientCount(count)
	}

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.clients[ch]; ok {
				delete(b.clients, ch)
				close(ch)
			}
			count := len(b.clients)
			b.mu.Unlock()
			if b.onClientCount != nil {
				b.onClientCount(count)
			}
		})
	}
	return ch, unsubscribe
}

// ClientCount returns the number of active subscribers.
func (b *Broker) ClientCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.clients)
}

// Close shuts down the broker and terminates all active SSE streams immediately
// so browsers reconnect to another HA replica without stalling pod termination.
func (b *Broker) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	for ch := range b.clients {
		delete(b.clients, ch)
		close(ch)
	}
	close(b.done)
	b.mu.Unlock()

	if b.onClientCount != nil {
		b.onClientCount(0)
	}
}

// ServeHTTP streams Server-Sent Events over HTTP with periodic keep-alive comments.
func (b *Broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, _ = fmt.Fprint(w, "event: connected\ndata: {\"status\":\"connected\"}\n\n")
	flusher.Flush()

	ch, unsubscribe := b.Subscribe()
	defer unsubscribe()

	ticker := time.NewTicker(b.heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-b.done:
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
