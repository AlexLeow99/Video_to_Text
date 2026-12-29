package web

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

var _ http.Flusher = (*statusRecorder)(nil)

func TestEventHubRoutesMessagesByVideo(t *testing.T) {
	hub := newEventHub()
	videoA, cancelA := hub.subscribe("video-a")
	defer cancelA()
	videoB, cancelB := hub.subscribe("video-b")
	defer cancelB()

	hub.publish("video-a", map[string]any{"type": "comment-new", "comment_id": 7, "parent_id": 0, "username": "alice"})

	select {
	case msg := <-videoA:
		var payload struct {
			Type      string `json:"type"`
			CommentID int64  `json:"comment_id"`
			Username  string `json:"username"`
		}
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		if payload.Type != "comment-new" || payload.CommentID != 7 || payload.Username != "alice" {
			t.Fatalf("unexpected event payload: %+v", payload)
		}
		if msg.ID == 0 {
			t.Fatal("event should carry a stream id")
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber for video-a did not receive its event")
	}
	select {
	case msg := <-videoB:
		t.Fatalf("video-b subscriber received another video's event: %s", msg.Data)
	default:
	}

	// Cancelling removes the listener; later events must not panic or block.
	cancelA()
	hub.publish("video-a", map[string]any{"type": "danmaku-delete", "id": 7})
	select {
	case msg := <-videoA:
		t.Fatalf("cancelled subscriber still received an event: %s", msg.Data)
	default:
	}
}

func TestEventHubDisconnectsSlowSubscriber(t *testing.T) {
	hub := newEventHub()
	ch, cancel := hub.subscribe("video-a")
	defer cancel()

	// Never read from ch: once its buffer fills, the hub must close the slow
	// subscriber instead of blocking publishers. EventSource will reconnect.
	for i := 0; i < sseSubscriberBuffer+4; i++ {
		hub.publish("video-a", map[string]any{"type": "comment-new", "n": i})
	}
	deadline := time.After(time.Second)
	drained := 0
	for {
		select {
		case _, open := <-ch:
			if !open {
				if drained != sseSubscriberBuffer {
					t.Fatalf("expected %d buffered messages before close, got %d", sseSubscriberBuffer, drained)
				}
				return
			}
			drained++
		case <-deadline:
			t.Fatal("slow subscriber channel was not closed")
		}
	}
}
