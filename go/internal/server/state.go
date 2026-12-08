// Package server provides AutoFlow's HTTP REST API, Server-Sent Events (SSE)
// streaming, and background execution coordination built purely on Go's stdlib net/http.
package server

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/nodes"
	"github.com/autoflow/autoflow-go/internal/storage"
	"github.com/google/uuid"
)

const (
	defaultKeepAliveInterval = 15 * time.Second
	eventChannelCapacity     = 128
)

// AppState wires storage, node registry, execution engine, active cancellation
// controls, and SSE broadcast hubs across HTTP handlers and background runners.
type AppState struct {
	Storage           *storage.SqliteStorage
	Registry          *nodes.NodeRegistry
	Engine            *core.ExecutionEngine
	KeepAliveInterval time.Duration

	mu            sync.Mutex
	activeCancels map[uuid.UUID]context.CancelFunc
	eventHubs     map[uuid.UUID]*eventHub
	wg            sync.WaitGroup
}

// NewAppState constructs an AppState backed by store using NewDefaultRegistry and ExecutionEngine.
func NewAppState(store *storage.SqliteStorage) *AppState {
	registry := nodes.NewDefaultRegistry()
	engine := core.NewExecutionEngine(registry)

	return &AppState{
		Storage:           store,
		Registry:          registry,
		Engine:            engine,
		KeepAliveInterval: defaultKeepAliveInterval,
		activeCancels:     make(map[uuid.UUID]context.CancelFunc),
		eventHubs:         make(map[uuid.UUID]*eventHub),
	}
}

func (s *AppState) keepAliveInterval() time.Duration {
	if s.KeepAliveInterval > 0 {
		return s.KeepAliveInterval
	}
	return defaultKeepAliveInterval
}

func (s *AppState) insertActive(executionID uuid.UUID, cancel context.CancelFunc, hub *eventHub) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeCancels == nil {
		s.activeCancels = make(map[uuid.UUID]context.CancelFunc)
	}
	if s.eventHubs == nil {
		s.eventHubs = make(map[uuid.UUID]*eventHub)
	}
	s.activeCancels[executionID] = cancel
	s.eventHubs[executionID] = hub
}

func (s *AppState) removeActive(executionID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.activeCancels, executionID)
	delete(s.eventHubs, executionID)
}

func (s *AppState) cancelFunc(executionID uuid.UUID) (context.CancelFunc, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cancel, ok := s.activeCancels[executionID]
	return cancel, ok
}

func (s *AppState) subscribeEvents(executionID uuid.UUID) *eventSubscriber {
	// Snapshot the hub pointer under s.mu without holding s.mu while acquiring hub.mu.
	s.mu.Lock()
	hub := s.eventHubs[executionID]
	s.mu.Unlock()
	if hub == nil {
		return nil
	}
	return hub.subscribe()
}

// CancelAll cancels all currently active executions without holding AppState's mutex.
func (s *AppState) CancelAll() {
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.activeCancels))
	for _, cancel := range s.activeCancels {
		cancels = append(cancels, cancel)
	}
	s.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
}

// Wait blocks until all spawned background execution and event-consumer goroutines exit.
func (s *AppState) Wait() {
	s.wg.Wait()
}

// Shutdown cancels any active executions and waits for all background goroutines to finish.
func (s *AppState) Shutdown() {
	s.CancelAll()
	s.Wait()
}

type eventHub struct {
	mu          sync.Mutex
	closed      bool
	nextSubID   uint64
	subscribers map[uint64]*eventSubscriber
}

type eventSubscriber struct {
	id    uint64
	hub   *eventHub
	ch    chan core.ExecutionEvent
	lagCh chan struct{}
}

func newEventHub() *eventHub {
	return &eventHub{
		subscribers: make(map[uint64]*eventSubscriber),
	}
}

func (h *eventHub) subscribe() *eventSubscriber {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	h.nextSubID++
	sub := &eventSubscriber{
		id:    h.nextSubID,
		hub:   h,
		ch:    make(chan core.ExecutionEvent, eventChannelCapacity),
		lagCh: make(chan struct{}, 1),
	}
	h.subscribers[sub.id] = sub
	return sub
}

func (s *eventSubscriber) unsubscribe() {
	if s == nil || s.hub == nil {
		return
	}
	s.hub.unsubscribe(s.id)
}

func (h *eventHub) unsubscribe(id uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	delete(h.subscribers, id)
}

// publish fans out isolated copies of ev to every active subscriber without blocking on slow readers.
func (h *eventHub) publish(ev core.ExecutionEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	for _, sub := range h.subscribers {
		select {
		case sub.ch <- cloneEvent(ev):
		default:
			// Signal lag non-blockingly so the SSE reader catches up via SQLite.
			select {
			case sub.lagCh <- struct{}{}:
			default:
			}
		}
	}
}

func (h *eventHub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for id, sub := range h.subscribers {
		close(sub.ch)
		delete(h.subscribers, id)
	}
}

func cloneEvent(ev core.ExecutionEvent) core.ExecutionEvent {
	var nodeIDCopy *string
	if ev.NodeID != nil {
		s := *ev.NodeID
		nodeIDCopy = &s
	}
	ev.NodeID = nodeIDCopy
	ev.Payload = bytes.Clone(ev.Payload)
	return ev
}
