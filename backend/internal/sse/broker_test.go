package sse

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBrokerDebouncesBurstOf100EventsIntoOne(t *testing.T) {
	b := NewBroker(BrokerOptions{
		DebounceWindow:    60 * time.Millisecond,
		HeartbeatInterval: 5 * time.Second,
	})
	defer b.Close()

	ch, unsub := b.Subscribe()
	defer unsub()

	// Burst 100 events concurrently in < 30ms.
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Publish("httproutes", "updated")
		}()
	}
	wg.Wait()

	select {
	case ev := <-ch:
		if ev.Type != "topology_updated" {
			t.Errorf("event type = %q, want topology_updated", ev.Type)
		}
		if ev.BatchSize != 100 {
			t.Errorf("batchSize = %d, want 100", ev.BatchSize)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for debounced SSE event")
	}

	// Ensure no extra spurious event arrives.
	select {
	case extra := <-ch:
		t.Fatalf("unexpected second debounced event: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestBrokerHTTPStreamHeartbeatAndGracefulClose(t *testing.T) {
	var (
		mu         sync.Mutex
		lastCounts []int
	)
	b := NewBroker(BrokerOptions{
		DebounceWindow:    20 * time.Millisecond,
		HeartbeatInterval: 40 * time.Millisecond,
		OnClientCount: func(n int) {
			mu.Lock()
			lastCounts = append(lastCounts, n)
			mu.Unlock()
		},
	})

	srv := httptest.NewServer(b)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET SSE stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	linesCh := make(chan string, 32)
	go func() {
		defer close(linesCh)
		for scanner.Scan() {
			linesCh <- scanner.Text()
		}
	}()

	var sawConnected, sawPing, sawUpdate bool
	published := false

	deadline := time.After(2 * time.Second)
	for !sawConnected || !sawPing || !sawUpdate {
		select {
		case line, ok := <-linesCh:
			if !ok {
				t.Fatalf("stream ended early (connected=%v ping=%v update=%v)", sawConnected, sawPing, sawUpdate)
			}
			if line == "event: connected" {
				sawConnected = true
			}
			if line == ": ping" {
				sawPing = true
				if !published {
					published = true
					b.Publish("gateways", "added")
				}
			}
			if line == "event: topology_updated" {
				sawUpdate = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE frames (connected=%v ping=%v update=%v)", sawConnected, sawPing, sawUpdate)
		}
	}

	// Graceful shutdown must close active SSE stream immediately.
	b.Close()
	select {
	case _, open := <-linesCh:
		if open {
			// Drain any buffered trailing lines until EOF.
			for range linesCh {
			}
		}
	case <-time.After(1 * time.Second):
		t.Fatal("SSE stream did not close cleanly after Broker.Close()")
	}

	if b.ClientCount() != 0 {
		t.Errorf("ClientCount after Close = %d, want 0", b.ClientCount())
	}
}
