package store

import (
	"path/filepath"
	"testing"
)

func TestCommentThreadsReactionsAndPin(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "comments.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	base := "2026-12-29 02:00"
	comments := []*Comment{
		{Filename: "v", Username: "alice", Content: "first", Image: "/static/first.png", CreatedAt: base},
		{Filename: "v", Username: "bob", Content: "second", CreatedAt: base},
		{Filename: "v", Username: "carol", Content: "third", CreatedAt: base},
	}
	for _, c := range comments {
		if err := InsertComment(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := InsertComment(&Comment{
		Filename: "v", Username: "bob", Content: "reply one", CreatedAt: base,
		ParentID: comments[0].ID, ReplyTo: "alice",
	}); err != nil {
		t.Fatal(err)
	}
	replyTwo := &Comment{Filename: "v", Username: "dave", Content: "reply two", CreatedAt: base, ParentID: comments[1].ID}
	if err := InsertComment(replyTwo); err != nil {
		t.Fatal(err)
	}
	if CountComments("v") != 5 {
		t.Fatalf("CountComments = %d, want 5", CountComments("v"))
	}
	// Reactions: alice likes first, bob dislikes first, bob likes reply.
	if err := SetCommentReaction(comments[0].ID, "alice", 1); err != nil {
		t.Fatal(err)
	}
	if err := SetCommentReaction(comments[0].ID, "bob", -1); err != nil {
		t.Fatal(err)
	}
	if err := SetCommentReaction(replyTwo.ID, "bob", 1); err != nil {
		t.Fatal(err)
	}
	top, err := ListCommentsFor("v", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 3 || top[0].ID != comments[2].ID || top[2].ID != comments[0].ID {
		t.Fatalf("top-level order/replies wrong: %+v", top)
	}
	first := top[2]
	if first.Likes != 1 || first.Dislikes != 1 || first.UserReaction != 1 {
		t.Fatalf("first reaction summary = %+v", first)
	}
	if len(first.Replies) != 1 || first.Replies[0].Content != "reply one" || first.Replies[0].ReplyTo != "alice" {
		t.Fatalf("first replies = %+v", first.Replies)
	}
	second := top[1]
	if len(second.Replies) != 1 || second.Replies[0].ID != replyTwo.ID || second.Replies[0].Likes != 1 || second.Replies[0].UserReaction != 0 {
		t.Fatalf("second replies = %+v", second.Replies)
	}
	// Switching and clearing reactions.
	if err := SetCommentReaction(comments[0].ID, "alice", -1); err != nil {
		t.Fatal(err)
	}
	likes, dislikes, mine, err := CommentReactionSummaryFor(comments[0].ID, "alice")
	if err != nil || likes != 0 || dislikes != 2 || mine != -1 {
		t.Fatalf("after switch = %d/%d/%d err=%v", likes, dislikes, mine, err)
	}
	if err := SetCommentReaction(comments[0].ID, "alice", 0); err != nil {
		t.Fatal(err)
	}
	likes, dislikes, mine, _ = CommentReactionSummaryFor(comments[0].ID, "alice")
	if likes != 0 || dislikes != 1 || mine != 0 {
		t.Fatalf("after clear = %d/%d/%d", likes, dislikes, mine)
	}
	// Only one top-level comment stays pinned at a time.
	if err := SetCommentPinned("v", comments[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := SetCommentPinned("v", comments[1].ID, true); err != nil {
		t.Fatal(err)
	}
	top, _ = ListCommentsFor("v", "")
	if len(top) != 3 || top[0].ID != comments[1].ID || !top[0].Pinned || top[1].Pinned || top[2].Pinned {
		t.Fatalf("pin ordering wrong: %+v", top)
	}
	if err := SetCommentPinned("v", comments[1].ID, false); err != nil {
		t.Fatal(err)
	}
	top, _ = ListCommentsFor("v", "")
	if top[0].Pinned || top[0].ID != comments[2].ID {
		t.Fatalf("unpin did not restore newest-first order: %+v", top)
	}
}

func TestDeleteCommentTreeCascadesRepliesAndReactions(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "comments-delete.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	parent := &Comment{Filename: "v", Username: "alice", Content: "parent", Image: "uploads/comments/parent.png", CreatedAt: "2026-12-29 02:00"}
	if err := InsertComment(parent); err != nil {
		t.Fatal(err)
	}
	reply := &Comment{Filename: "v", Username: "bob", Content: "reply", Image: "uploads/comments/reply.png", CreatedAt: "2026-12-29 02:01", ParentID: parent.ID}
	if err := InsertComment(reply); err != nil {
		t.Fatal(err)
	}
	other := &Comment{Filename: "v", Username: "carol", Content: "other", CreatedAt: "2026-12-29 02:02"}
	if err := InsertComment(other); err != nil {
		t.Fatal(err)
	}
	_ = SetCommentReaction(parent.ID, "bob", 1)
	_ = SetCommentReaction(reply.ID, "alice", -1)
	images, deleted, err := DeleteCommentTree("v", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 || len(images) != 2 {
		t.Fatalf("deleted=%d images=%v", deleted, images)
	}
	if CountComments("v") != 1 {
		t.Fatalf("comments left = %d, want 1", CountComments("v"))
	}
	if _, ok := commentReactionCount(t, reply.ID); ok {
		t.Fatalf("reply reactions were not removed")
	}
	// Deleting a single reply leaves its parent intact.
	reply2 := &Comment{Filename: "v", Username: "bob", Content: "reply 2", CreatedAt: "2026-12-29 02:03", ParentID: other.ID}
	_ = InsertComment(reply2)
	_, deleted, err = DeleteCommentTree("v", reply2.ID)
	if err != nil || deleted != 1 || CountComments("v") != 1 {
		t.Fatalf("delete single reply: deleted=%d count=%d err=%v", deleted, CountComments("v"), err)
	}
}

func commentReactionCount(t *testing.T, commentID int64) (int, bool) {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM comment_reactions WHERE comment_id = ?`, commentID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n, n > 0
}
