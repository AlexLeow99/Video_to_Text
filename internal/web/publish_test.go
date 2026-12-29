package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"summavox/internal/store"
)

func TestPublishFromPreviewStaysPrivateUntilOwnerPublishes(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "fresh", "Fresh Ready Video", "alice", true, false)
	seedFavoriteUpload(t, "proc", "Still Processing Video", "alice", false, false)
	seedFavoriteUpload(t, "bobready", "Bob Ready Video", "bob", true, false)
	alice := env.newClient(t)
	bob := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	formHeaders := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	publishForm := func(filename, published, next string) string {
		values := url.Values{"filename": {filename}, "published": {published}}
		if next != "" {
			values.Set("next", next)
		}
		return values.Encode()
	}

	// A finished-but-never-published video is invisible to guests.
	if resp, _ := env.request(t, guest, http.MethodGet, "/player/fresh", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("guest player before publish = %d, want 404", resp.StatusCode)
	}
	if _, index := env.request(t, guest, http.MethodGet, "/", "", nil); strings.Contains(index, "Fresh Ready Video") {
		t.Fatal("guest index must not contain an unpublished upload")
	}

	// The owner's preview explains that the video is private and offers a
	// publish form that returns to the preview after publishing.
	resp, page := env.request(t, alice, http.MethodGet, "/player/fresh", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("owner preview = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`id="ownerPublishBanner"`,
		"not published yet",
		`action="/manageVideo/publish"`,
		`name="next" value="/player/fresh"`,
		`id="publishVideoBtn"`,
		"Publish video",
		`<span class="chip yellow">Unpublished preview</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("owner preview missing %q", want)
		}
	}
	// Processing videos have no publish banner (only ready videos can publish).
	if _, processingPage := env.request(t, alice, http.MethodGet, "/player/proc", "", nil); strings.Contains(processingPage, "ownerPublishBanner") {
		t.Fatal("processing preview must not offer publishing")
	}

	// Another signed-in user cannot publish Alice's video and cannot even load
	// its preview; the stored state stays private.
	resp, _ = env.request(t, bob, http.MethodPost, "/manageVideo/publish", publishForm("fresh", "1", "/player/fresh"), formHeaders)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bob publishing alice's video = %d, want 403", resp.StatusCode)
	}
	if record, _ := store.UploadByFilename("fresh"); record == nil || record.Published {
		t.Fatalf("failed publish attempt changed state: %+v", record)
	}

	// Publishing a non-ready video is rejected and returns to the requested page.
	resp, _ = env.request(t, alice, http.MethodPost, "/manageVideo/publish", publishForm("proc", "1", "/player/proc"), formHeaders)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/player/proc" {
		t.Fatalf("non-ready publish = %d location=%q, want 303 /player/proc", resp.StatusCode, resp.Header.Get("Location"))
	}
	if record, _ := store.UploadByFilename("proc"); record == nil || record.Published {
		t.Fatalf("non-ready video must stay private: %+v", record)
	}

	// The owner's explicit publish makes the video public and returns to the
	// player, where the private banner is gone.
	resp, _ = env.request(t, alice, http.MethodPost, "/manageVideo/publish", publishForm("fresh", "1", "/player/fresh"), formHeaders)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/player/fresh" {
		t.Fatalf("owner publish = %d location=%q, want 303 /player/fresh", resp.StatusCode, resp.Header.Get("Location"))
	}
	if record, _ := store.UploadByFilename("fresh"); record == nil || !record.Published {
		t.Fatalf("explicit publish did not set published: %+v", record)
	}
	if resp, _ := env.request(t, guest, http.MethodGet, "/player/fresh", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("guest player after publish = %d, want 200", resp.StatusCode)
	}
	_, index := env.request(t, guest, http.MethodGet, "/", "", nil)
	if !strings.Contains(index, "Fresh Ready Video") {
		t.Fatal("published video should appear on the guest index")
	}
	_, page = env.request(t, alice, http.MethodGet, "/player/fresh", "", nil)
	if strings.Contains(page, "ownerPublishBanner") || strings.Contains(page, `<span class="chip yellow">Unpublished preview</span>`) {
		t.Fatal("published preview should not show the private banner/badge")
	}

	// A plain manage-page POST (no next) still returns to Manage Videos.
	resp, _ = env.request(t, alice, http.MethodPost, "/manageVideo/publish", publishForm("fresh", "0", ""), formHeaders)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("unpublish from manage = %d location=%q, want 303 /manageVideo", resp.StatusCode, resp.Header.Get("Location"))
	}
	if record, _ := store.UploadByFilename("fresh"); record == nil || record.Published {
		t.Fatalf("unpublish did not hide the video: %+v", record)
	}
	// The owner can publish again directly from the preview; next=/manageVideo
	// is also accepted, while external URLs fall back to Manage Videos.
	resp, _ = env.request(t, alice, http.MethodPost, "/manageVideo/publish", publishForm("fresh", "1", "/manageVideo"), formHeaders)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("publish with next=/manageVideo = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = env.request(t, bob, http.MethodPost, "/manageVideo/publish", publishForm("bobready", "1", "https://evil.example/player/bobready"), formHeaders)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("external next must fall back to /manageVideo; got %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if record, _ := store.UploadByFilename("bobready"); record == nil || !record.Published {
		t.Fatalf("bob's own explicit publish failed: %+v", record)
	}
}
