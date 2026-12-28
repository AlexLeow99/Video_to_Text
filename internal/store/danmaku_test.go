package store

import (
	"path/filepath"
	"testing"
)

func TestDanmakuByIDAndDeleteAreScopedToVideo(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "danmaku.db")); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	for _, stmt := range []string{
		`INSERT INTO uploads (filename, title, username) VALUES ('video-a', 'Video A', 'owner')`,
		`INSERT INTO uploads (filename, title, username) VALUES ('video-b', 'Video B', 'owner')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed upload: %v", err)
		}
	}
	first := &Danmaku{Filename: "video-a", Username: "alice", Content: "first", Time: 1.25, CreatedAt: "2026-12-29 12:00", Kind: "normal"}
	second := &Danmaku{Filename: "video-a", Username: "bob", Content: "second", Time: 2, CreatedAt: "2026-12-29 12:01", Kind: "normal"}
	other := &Danmaku{Filename: "video-b", Username: "alice", Content: "other", Time: 1, CreatedAt: "2026-12-29 12:02", Kind: "bas", Bas: "def text x { content = \"other\" }"}
	for _, item := range []*Danmaku{first, second, other} {
		if err := InsertDanmaku(item); err != nil {
			t.Fatalf("InsertDanmaku(%s): %v", item.Content, err)
		}
	}

	got, err := DanmakuByID("video-a", first.ID)
	if err != nil || got == nil {
		t.Fatalf("DanmakuByID own row: got=%v err=%v", got, err)
	}
	if got.Filename != "video-a" || got.Username != "alice" || got.Content != "first" || got.Time != 1.25 || got.Kind != "normal" {
		t.Fatalf("unexpected danmaku row: %+v", got)
	}
	gotOther, err := DanmakuByID("video-b", other.ID)
	if err != nil || gotOther == nil || gotOther.Kind != "bas" || gotOther.Bas == "" {
		t.Fatalf("DanmakuByID bas row: got=%v err=%v", gotOther, err)
	}
	// An id from one video must never resolve through another video.
	if crossed, err := DanmakuByID("video-b", first.ID); err != nil || crossed != nil {
		t.Fatalf("cross-video DanmakuByID: got=%v err=%v", crossed, err)
	}

	if deleted, err := DeleteDanmaku("video-b", first.ID); err != nil || deleted {
		t.Fatalf("cross-video delete: deleted=%v err=%v", deleted, err)
	}
	if still, _ := DanmakuByID("video-a", first.ID); still == nil {
		t.Fatal("cross-video delete removed a row from another video")
	}
	if deleted, err := DeleteDanmaku("video-a", first.ID); err != nil || !deleted {
		t.Fatalf("own delete: deleted=%v err=%v", deleted, err)
	}
	if gone, err := DanmakuByID("video-a", first.ID); err != nil || gone != nil {
		t.Fatalf("deleted row still resolves: got=%v err=%v", gone, err)
	}
	if deleted, err := DeleteDanmaku("video-a", first.ID); err != nil || deleted {
		t.Fatalf("repeated delete should report no row: deleted=%v err=%v", deleted, err)
	}
	rows, err := ListDanmaku("video-a")
	if err != nil || len(rows) != 1 || rows[0].ID != second.ID {
		t.Fatalf("remaining rows = %+v err=%v, want only second", rows, err)
	}
	if rowsB, err := ListDanmaku("video-b"); err != nil || len(rowsB) != 1 || rowsB[0].ID != other.ID {
		t.Fatalf("other video rows = %+v err=%v", rowsB, err)
	}
}
