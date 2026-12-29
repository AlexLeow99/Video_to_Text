package store

import (
	"path/filepath"
	"testing"
)

func TestEngagementViewsPublishAndReactionRules(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "engagement.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	for _, u := range []*Upload{
		{Filename: "published", Title: "Published", Username: "alice", Status: "ready", Progress: 100, Stage: "done", Published: true},
		{Filename: "failed", Title: "Failed", Username: "alice", Status: "failed", Progress: 10, Stage: "failed"},
	} {
		if err := InsertUpload(u); err != nil {
			t.Fatalf("insert %s: %v", u.Filename, err)
		}
	}
	got, err := UploadByFilename("published")
	if err != nil || got == nil || !got.Published || got.Views != 0 {
		t.Fatalf("explicitly published rows should keep their flag with 0 views: %+v err=%v", got, err)
	}
	for i := 1; i <= 2; i++ {
		views, err := IncrementViews("published")
		if err != nil || views != i {
			t.Fatalf("view %d: views=%d err=%v", i, views, err)
		}
	}
	public, _ := ListUploads("")
	if len(public) != 1 || public[0].Filename != "published" || public[0].Views != 2 {
		t.Fatalf("public list should contain only ready+published: %+v", public)
	}
	if err := SetPublished("published", false); err != nil {
		t.Fatal(err)
	}
	if list, _ := ListUploads(""); len(list) != 0 {
		t.Fatalf("unpublished video must disappear from public list: %+v", list)
	}
	if list, _ := ListUploads("Published"); len(list) != 0 {
		t.Fatalf("unpublished video must disappear from search: %+v", list)
	}
	if list, _ := RelatedUploads("other", 10); len(list) != 0 {
		t.Fatalf("unpublished video must disappear from recommendations: %+v", list)
	}
	if publicStats, _ := PublicProfileStatsFor("alice"); publicStats.Videos != 0 {
		t.Fatalf("unpublished video should not count publicly: %+v", publicStats)
	}
	if all, _ := UploadsByUser("alice"); len(all) != 2 {
		t.Fatalf("owner manage list must still include unpublished/processing records: %+v", all)
	}
	if err := SetPublished("published", true); err != nil {
		t.Fatal(err)
	}
	if list, _ := ListUploads(""); len(list) != 1 {
		t.Fatalf("republished video should return: %+v", list)
	}
	if err := SetPublished("missing", true); !IsNoRows(err) {
		t.Fatalf("missing video publish error = %v", err)
	}

	summary, err := ReactionSummaryFor("published", "")
	if err != nil || summary.Likes != 0 || summary.Dislikes != 0 || summary.UserReaction != 0 {
		t.Fatalf("empty reaction summary: %+v err=%v", summary, err)
	}
	if err := SetReaction("published", "bob", 1); err != nil {
		t.Fatal(err)
	}
	summary, _ = ReactionSummaryFor("published", "bob")
	if summary.Likes != 1 || summary.Dislikes != 0 || summary.UserReaction != 1 {
		t.Fatalf("bob like: %+v", summary)
	}
	if err := SetReaction("published", "carol", -1); err != nil {
		t.Fatal(err)
	}
	summary, _ = ReactionSummaryFor("published", "carol")
	if summary.Likes != 1 || summary.Dislikes != 1 || summary.UserReaction != -1 {
		t.Fatalf("carol dislike: %+v", summary)
	}
	// Switching a reaction replaces the old one; a user can never hold both.
	if err := SetReaction("published", "bob", -1); err != nil {
		t.Fatal(err)
	}
	summary, _ = ReactionSummaryFor("published", "bob")
	if summary.Likes != 0 || summary.Dislikes != 2 || summary.UserReaction != -1 {
		t.Fatalf("bob switched to dislike: %+v", summary)
	}
	if err := SetReaction("published", "bob", 0); err != nil {
		t.Fatal(err)
	}
	summary, _ = ReactionSummaryFor("published", "bob")
	if summary.Likes != 0 || summary.Dislikes != 1 || summary.UserReaction != 0 {
		t.Fatalf("bob cleared reaction: %+v", summary)
	}
	if err := SetReaction("published", "bob", 2); err == nil {
		t.Fatal("invalid reaction value must be rejected")
	}
	DeleteReactionsFor("published")
	summary, _ = ReactionSummaryFor("published", "carol")
	if summary.Likes != 0 || summary.Dislikes != 0 || summary.UserReaction != 0 {
		t.Fatalf("reactions should be removed with video: %+v", summary)
	}
}
