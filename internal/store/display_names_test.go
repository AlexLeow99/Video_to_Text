package store

import (
	"path/filepath"
	"testing"
)

// TestCommentReplyToNamesFollowTargetDisplayName covers InsertComment and the
// ListCommentsFor walk: replies expose the target's public display name next to
// the immutable username, blank display names fall back to the username, and
// top-level comments carry no reply target.
func TestCommentReplyToNamesFollowTargetDisplayName(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "reply-names.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	for _, username := range []string{"alice", "bob"} {
		if err := CreateUser(username, username+"@example.com", "hash", "2026-12-29 02:00"); err != nil {
			t.Fatal(err)
		}
	}
	if err := UpdateUserProfile("alice", "alice@example.com", "北魏网友", ""); err != nil {
		t.Fatal(err)
	}
	base := "2026-12-29 02:00"
	parent := &Comment{Filename: "v", Username: "alice", Content: "parent", CreatedAt: base}
	if err := InsertComment(parent); err != nil {
		t.Fatal(err)
	}
	if parent.ReplyTo != "" || parent.ReplyToName != "" {
		t.Fatalf("top-level InsertComment reply fields = %q/%q, want empty", parent.ReplyTo, parent.ReplyToName)
	}
	other := &Comment{Filename: "v", Username: "bob", Content: "other", CreatedAt: base}
	if err := InsertComment(other); err != nil {
		t.Fatal(err)
	}
	namedReply := &Comment{
		Filename: "v", Username: "bob", Content: "named reply", CreatedAt: base,
		ParentID: parent.ID, ReplyTo: "alice",
	}
	if err := InsertComment(namedReply); err != nil {
		t.Fatal(err)
	}
	if namedReply.ReplyTo != "alice" || namedReply.ReplyToName != "北魏网友" {
		t.Fatalf("named reply after insert: reply_to=%q reply_to_name=%q", namedReply.ReplyTo, namedReply.ReplyToName)
	}
	fallbackReply := &Comment{
		Filename: "v", Username: "alice", Content: "fallback reply", CreatedAt: base,
		ParentID: other.ID, ReplyTo: "bob",
	}
	if err := InsertComment(fallbackReply); err != nil {
		t.Fatal(err)
	}
	if fallbackReply.ReplyTo != "bob" || fallbackReply.ReplyToName != "bob" {
		t.Fatalf("fallback reply after insert: reply_to=%q reply_to_name=%q", fallbackReply.ReplyTo, fallbackReply.ReplyToName)
	}

	top, err := ListCommentsFor("v", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 {
		t.Fatalf("top-level comments = %d, want 2", len(top))
	}
	byID := map[int64]Comment{}
	for _, c := range top {
		byID[c.ID] = c
		if c.ReplyTo != "" || c.ReplyToName != "" {
			t.Fatalf("listed top-level comment %d reply fields = %q/%q, want empty", c.ID, c.ReplyTo, c.ReplyToName)
		}
	}
	listedParent, ok := byID[parent.ID]
	if !ok || len(listedParent.Replies) != 1 {
		t.Fatalf("listed parent = %+v, want one reply", listedParent)
	}
	if listedParent.DisplayName != "北魏网友" {
		t.Fatalf("listed parent display_name = %q", listedParent.DisplayName)
	}
	if reply := listedParent.Replies[0]; reply.ReplyTo != "alice" || reply.ReplyToName != "北魏网友" {
		t.Fatalf("listed named reply: reply_to=%q reply_to_name=%q", reply.ReplyTo, reply.ReplyToName)
	}
	listedOther, ok := byID[other.ID]
	if !ok || len(listedOther.Replies) != 1 {
		t.Fatalf("listed other = %+v, want one reply", listedOther)
	}
	if reply := listedOther.Replies[0]; reply.ReplyTo != "bob" || reply.ReplyToName != "bob" {
		t.Fatalf("listed fallback reply: reply_to=%q reply_to_name=%q", reply.ReplyTo, reply.ReplyToName)
	}
}
