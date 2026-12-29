package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	sseSubscriberBuffer = 64
	sseHeartbeat        = 20 * time.Second
)

type sseMessage struct {
	ID   uint64
	Data []byte
}

// eventHub fans out per-video change notifications to open player pages. It is
// in-memory because the app runs as a single process. Slow subscribers are
// disconnected so their browser reconnects and catches up instead of blocking
// writers.
type eventHub struct {
	mu     sync.Mutex
	nextID uint64
	subs   map[string]map[chan sseMessage]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{subs: make(map[string]map[chan sseMessage]struct{})}
}

// subscribe registers a listener for one video and returns its channel plus a
// cancel function. The channel is closed by publish when the listener cannot
// keep up; otherwise cancel only removes it from the hub.
func (h *eventHub) subscribe(filename string) (<-chan sseMessage, func()) {
	h.mu.Lock()
	ch := make(chan sseMessage, sseSubscriberBuffer)
	if h.subs[filename] == nil {
		h.subs[filename] = make(map[chan sseMessage]struct{})
	}
	h.subs[filename][ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			if subs := h.subs[filename]; subs != nil {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(h.subs, filename)
				}
			}
			h.mu.Unlock()
		})
	}
	return ch, cancel
}

// publish sends a JSON message to every listener of a video. The message type
// is carried in the payload's "type" field; clients switch on it.
func (h *eventHub) publish(filename string, payload map[string]any) {
	if h == nil {
		return
	}
	h.mu.Lock()
	if len(h.subs[filename]) == 0 {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	msg := sseMessage{ID: h.nextID, Data: encoded}
	for ch := range h.subs[filename] {
		select {
		case ch <- msg:
		default:
			// The client is not keeping up. Closing its channel makes the SSE
			// handler exit; EventSource reconnects and the page refreshes.
			delete(h.subs[filename], ch)
			close(ch)
		}
	}
	if len(h.subs[filename]) == 0 {
		delete(h.subs, filename)
	}
}

// handleEvents streams danmaku changes and lightweight "new comment" hints for
// one visible video using Server-Sent Events. Each page opens one connection
// shared by both features. Comment payloads are deliberately small: viewers
// refresh the comment list on their own schedule or when they click the hint.
func (s *server) handleEvents(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if _, ok := visibleUploadForAPI(w, r, filename); !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming is not supported", http.StatusInternalServerError)
		return
	}
	events, cancel := s.events.subscribe(filename)
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, "retry: 3000\n\n"); err != nil {
		return
	}
	flusher.Flush()

	heartbeat := time.NewTicker(sseHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := io.WriteString(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case msg, open := <-events:
			if !open {
				return
			}
			if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", msg.ID, msg.Data); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
