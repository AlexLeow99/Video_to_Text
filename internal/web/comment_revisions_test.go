package web

import "testing"

func TestCommentETagChangesForEveryRenderedInput(t *testing.T) {
	base := formatCommentETag("instance-a", 1, 2, "video-a", "alice")
	cases := []struct {
		name string
		etag string
	}{
		{"instance", formatCommentETag("instance-b", 1, 2, "video-a", "alice")},
		{"epoch", formatCommentETag("instance-a", 2, 2, "video-a", "alice")},
		{"video version", formatCommentETag("instance-a", 1, 3, "video-a", "alice")},
		{"filename", formatCommentETag("instance-a", 1, 2, "video-b", "alice")},
		{"viewer", formatCommentETag("instance-a", 1, 2, "video-a", "bob")},
		{"guest", formatCommentETag("instance-a", 1, 2, "video-a", "")},
	}
	seen := map[string]string{"base": base}
	for _, tc := range cases {
		if tc.etag == base {
			t.Errorf("%s did not change the ETag", tc.name)
		}
		if prev, ok := seen[tc.etag]; ok {
			t.Errorf("%s collided with %s", tc.name, prev)
		}
		seen[tc.etag] = tc.name
	}
	if base != formatCommentETag("instance-a", 1, 2, "video-a", "alice") {
		t.Fatal("ETag should be deterministic")
	}
	if base[0] != '"' || base[len(base)-1] != '"' {
		t.Fatalf("ETag must be a quoted string: %q", base)
	}
}

func TestCommentRevisionsUsePerProcessInstance(t *testing.T) {
	first, second := newCommentRevisions(), newCommentRevisions()
	if first.instance == "" || second.instance == "" {
		t.Fatal("revision tracker must carry a process instance id")
	}
	if first.instance == second.instance {
		t.Fatal("process instances should not collide")
	}
	if formatCommentETag(first.instance, 0, 0, "video-a", "alice") ==
		formatCommentETag(second.instance, 0, 0, "video-a", "alice") {
		t.Fatal("identical zero counters on two instances must not share an ETag")
	}
}

func TestCommentRevisionsBumpScopes(t *testing.T) {
	revs := newCommentRevisions()
	epoch, a := revs.snapshot("video-a")
	_, b := revs.snapshot("video-b")
	if epoch != 0 || a != 0 || b != 0 {
		t.Fatalf("new revisions should start at zero, got epoch=%d a=%d b=%d", epoch, a, b)
	}

	revs.bump("video-a")
	epoch, a = revs.snapshot("video-a")
	_, b = revs.snapshot("video-b")
	if epoch != 0 || a != 1 || b != 0 {
		t.Fatalf("per-video bump leaked: epoch=%d a=%d b=%d", epoch, a, b)
	}

	revs.bumpAll()
	epoch, a = revs.snapshot("video-a")
	_, b = revs.snapshot("video-b")
	if epoch != 1 || a != 1 || b != 0 {
		t.Fatalf("global bump should only advance epoch: epoch=%d a=%d b=%d", epoch, a, b)
	}
}

func TestETagMatches(t *testing.T) {
	tag := `"abc123"`
	cases := []struct {
		header string
		want   bool
	}{
		{"", false},
		{tag, true},
		{"W/" + tag, true},
		{`"other", ` + tag, true},
		{`*`, true},
		{`"other"`, false},
		{`abc123`, false},
	}
	for _, tc := range cases {
		if got := etagMatches(tc.header, tag); got != tc.want {
			t.Errorf("etagMatches(%q, %q) = %v, want %v", tc.header, tag, got, tc.want)
		}
	}
}
