package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"summavox/internal/store"
)

// TestCommentAPIReplyToNameSeparatesDisplayNameFromUsername verifies that a
// reply exposes the target's display name next to the immutable username in
// both the POST response and the list returned to the UI, while top-level
// comments omit the reply target entirely.
func TestCommentAPIReplyToNameSeparatesDisplayNameFromUsername(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "reply-video", "Reply Video", "owner", true, true)
	alice := env.newClient(t)
	env.register(t, alice, "alice")
	bob := env.newClient(t)
	env.register(t, bob, "bob")
	carol := env.newClient(t)
	env.register(t, carol, "carol")
	if err := store.UpdateUserProfile("alice", "alice@example.com", "北魏网友", ""); err != nil {
		t.Fatalf("set alice display name: %v", err)
	}

	post := func(client *http.Client, fields map[string]string) map[string]any {
		t.Helper()
		resp, body := postCommentMultipart(t, env, client, "reply-video", fields, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("post comment %v = %d %s", fields, resp.StatusCode, body)
		}
		return decodeJSONBody(t, body)
	}
	parentID := func(comment map[string]any) string {
		t.Helper()
		id, ok := comment["id"].(float64)
		if !ok {
			t.Fatalf("comment response has no numeric id: %v", comment)
		}
		return strconv.FormatInt(int64(id), 10)
	}

	aliceTop := post(alice, map[string]string{"content": "alice top"})
	if aliceTop["reply_to"] != "" || aliceTop["reply_to_name"] != "" {
		t.Fatalf("top-level POST reply fields = reply_to %v reply_to_name %v, want empty", aliceTop["reply_to"], aliceTop["reply_to_name"])
	}
	namedReply := post(bob, map[string]string{
		"content": "回复 @北魏网友", "parent_id": parentID(aliceTop), "reply_to": "alice",
	})
	if namedReply["reply_to"] != "alice" || namedReply["reply_to_name"] != "北魏网友" {
		t.Fatalf("named reply POST = reply_to %v reply_to_name %v", namedReply["reply_to"], namedReply["reply_to_name"])
	}

	carolTop := post(carol, map[string]string{"content": "carol top"})
	fallbackReply := post(bob, map[string]string{
		"content": "fallback reply", "parent_id": parentID(carolTop), "reply_to": "carol",
	})
	if fallbackReply["reply_to"] != "carol" || fallbackReply["reply_to_name"] != "carol" {
		t.Fatalf("fallback reply POST = reply_to %v reply_to_name %v", fallbackReply["reply_to"], fallbackReply["reply_to_name"])
	}

	getResp, getBody := env.request(t, env.newClient(t), http.MethodGet, "/api/comments/reply-video", "", nil)
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("get comments = %d %s", getResp.StatusCode, getBody)
	}
	var listed []map[string]any
	if err := json.Unmarshal([]byte(getBody), &listed); err != nil {
		t.Fatalf("decode comments: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("top-level comments = %d, want 2: %s", len(listed), getBody)
	}
	repliesByParent := map[string]map[string]any{}
	for _, top := range listed {
		if _, present := top["reply_to_name"]; present {
			t.Fatalf("top-level comment should omit reply_to_name: %v", top)
		}
		if top["reply_to"] != "" {
			t.Fatalf("top-level comment reply_to = %v, want empty", top["reply_to"])
		}
		replies, _ := top["replies"].([]any)
		if len(replies) != 1 {
			t.Fatalf("top-level comment %v replies = %v, want 1", top["content"], top["replies"])
		}
		reply, _ := replies[0].(map[string]any)
		content, _ := top["content"].(string)
		repliesByParent[content] = reply
	}
	if reply := repliesByParent["alice top"]; reply["reply_to"] != "alice" || reply["reply_to_name"] != "北魏网友" {
		t.Fatalf("listed named reply = %v", reply)
	}
	if reply := repliesByParent["carol top"]; reply["reply_to"] != "carol" || reply["reply_to_name"] != "carol" {
		t.Fatalf("listed fallback reply = %v", reply)
	}
}
