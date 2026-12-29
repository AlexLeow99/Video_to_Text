package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"summavox/internal/config"
	"summavox/internal/store"
)

// favoritesTestEnv wires a real HTTP handler to an isolated database and the
// real templates/static sources. Runtime media folders stay in a temp dir so
// delete tests can never touch repository files.
type favoritesTestEnv struct {
	server *httptest.Server
}

func newFavoritesTestEnv(t *testing.T) *favoritesTestEnv {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	old := struct {
		staticDir, templatesDir, videosDir, audiosDir, subtitlesDir, imagesDir, userDir, commentsDir, secretKey string
	}{
		config.StaticDir, config.TemplatesDir, config.VideosDir, config.AudiosDir,
		config.SubtitlesDir, config.ImagesDir, config.UserDir, config.CommentsDir, config.SecretKey,
	}
	t.Cleanup(func() {
		config.StaticDir = old.staticDir
		config.TemplatesDir = old.templatesDir
		config.VideosDir = old.videosDir
		config.AudiosDir = old.audiosDir
		config.SubtitlesDir = old.subtitlesDir
		config.ImagesDir = old.imagesDir
		config.UserDir = old.userDir
		config.CommentsDir = old.commentsDir
		config.SecretKey = old.secretKey
	})

	config.StaticDir = filepath.Join(repoRoot, "static")
	config.TemplatesDir = filepath.Join(repoRoot, "templates")
	config.SecretKey = "unit-test-only-session-secret"
	runtime := t.TempDir()
	config.VideosDir = filepath.Join(runtime, "videos")
	config.AudiosDir = filepath.Join(runtime, "audios")
	config.SubtitlesDir = filepath.Join(runtime, "subtitles")
	config.ImagesDir = filepath.Join(runtime, "images")
	config.UserDir = filepath.Join(runtime, "user")
	config.CommentsDir = filepath.Join(runtime, "uploads", "comments")
	for _, dir := range []string{
		config.VideosDir, config.AudiosDir, config.SubtitlesDir,
		config.ImagesDir, config.UserDir, config.CommentsDir,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Init(filepath.Join(runtime, "favorites-test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	server := httptest.NewServer(New())
	t.Cleanup(server.Close)
	return &favoritesTestEnv{server: server}
}

func (e *favoritesTestEnv) newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (e *favoritesTestEnv) request(t *testing.T, client *http.Client, method, path, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return resp, string(data)
}

func (e *favoritesTestEnv) register(t *testing.T, client *http.Client, username string) {
	t.Helper()
	form := url.Values{
		"username":   {username},
		"email":      {username + "@example.com"},
		"password":   {"FavoritePass123!"},
		"repassword": {"FavoritePass123!"},
	}
	resp, body := e.request(t, client, http.MethodPost, "/register", form.Encode(), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "application/json",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register %s: %d %s", username, resp.StatusCode, body)
	}
}

func (e *favoritesTestEnv) login(t *testing.T, client *http.Client, username string) {
	t.Helper()
	form := url.Values{"username": {username}, "password": {"FavoritePass123!"}}
	resp, body := e.request(t, client, http.MethodPost, "/login", form.Encode(), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "application/json",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, resp.StatusCode, body)
	}
}

func seedFavoriteUpload(t *testing.T, filename, title, owner string, ready, published bool) {
	t.Helper()
	u := &store.Upload{
		Filename: filename, Title: title, Username: owner,
		Status: "ready", Progress: 100, Stage: "done",
	}
	if !ready {
		u.Status, u.Progress, u.Stage = "processing", 35, "converting"
	}
	if err := store.InsertUpload(u); err != nil {
		t.Fatalf("insert %s: %v", filename, err)
	}
	if !published {
		if err := store.SetPublished(filename, false); err != nil {
			t.Fatalf("unpublish %s: %v", filename, err)
		}
	}
}

func decodeJSONBody(t *testing.T, body string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode JSON %q: %v", body, err)
	}
	return out
}

func favoriteJSON(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, favorited bool) (int, map[string]any) {
	t.Helper()
	resp, body := env.request(t, client, http.MethodPost, "/api/videos/"+filename+"/favorite",
		`{"favorited":`+map[bool]string{true: "true", false: "false"}[favorited]+`}`,
		map[string]string{"Content-Type": "application/json"})
	var decoded map[string]any
	if body != "" {
		decoded = decodeJSONBody(t, body)
	}
	return resp.StatusCode, decoded
}

func favoriteState(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string) (int, map[string]any) {
	t.Helper()
	resp, body := env.request(t, client, http.MethodGet, "/api/videos/"+filename+"/favorite", "", nil)
	var decoded map[string]any
	if body != "" {
		decoded = decodeJSONBody(t, body)
	}
	return resp.StatusCode, decoded
}

func favoritesList(t *testing.T, env *favoritesTestEnv, client *http.Client) (int, []string, int) {
	t.Helper()
	resp, body := env.request(t, client, http.MethodGet, "/api/favorites", "", nil)
	decoded := decodeJSONBody(t, body)
	raw, _ := decoded["favorites"].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	count, _ := decoded["count"].(float64)
	return resp.StatusCode, out, int(count)
}

func TestFavoriteAPIValidationAndPermissions(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "v1", "Favorite One", "alice", true, true)
	seedFavoriteUpload(t, "hidden", "Alice Draft", "alice", true, false)
	seedFavoriteUpload(t, "proc", "Processing Video", "alice", false, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	// Guests are redirected from the page and rejected by every API.
	resp, _ := env.request(t, guest, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
		t.Fatalf("guest /favorites = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	for _, tc := range []struct{ method, path, body, ct string }{
		{http.MethodGet, "/api/favorites", "", ""},
		{http.MethodGet, "/api/videos/v1/favorite", "", ""},
		{http.MethodPost, "/api/videos/v1/favorite", `{"favorited":true}`, "application/json"},
	} {
		resp, body := env.request(t, guest, tc.method, tc.path, tc.body, map[string]string{"Content-Type": tc.ct})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("guest %s %s = %d %s, want 401", tc.method, tc.path, resp.StatusCode, body)
		}
	}

	// Another user's unpublished video and a processing video cannot be
	// favorited; the owner can favorite their own ready unpublished preview.
	if status, _ := favoriteJSON(t, env, bob, "hidden", true); status != http.StatusNotFound {
		t.Fatalf("bob favorite hidden = %d, want 404", status)
	}
	if status, body := favoriteState(t, env, bob, "hidden"); status != http.StatusNotFound {
		t.Fatalf("bob state hidden = %d %v, want 404", status, body)
	}
	if status, _ := favoriteJSON(t, env, alice, "hidden", true); status != http.StatusOK {
		t.Fatalf("alice favorite own hidden = %d, want 200", status)
	}
	if status, _ := favoriteJSON(t, env, alice, "proc", true); status != http.StatusConflict {
		t.Fatalf("favorite processing = %d, want 409", status)
	}
	if status, _ := favoriteState(t, env, alice, "proc"); status != http.StatusConflict {
		t.Fatalf("state processing = %d, want 409", status)
	}
	if status, _ := favoriteJSON(t, env, alice, "missing", true); status != http.StatusNotFound {
		t.Fatalf("favorite missing = %d, want 404", status)
	}

	// Writes must be same-origin JSON with exactly one boolean "favorited".
	valid := `{"favorited":true}`
	for name, tc := range map[string]struct {
		body    string
		headers map[string]string
		status  int
	}{
		"base":             {valid, map[string]string{"Content-Type": "application/json"}, http.StatusOK},
		"missing field":    {`{}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"unknown field":    {`{"favorited":true,"extra":1}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"wrong type":       {`{"favorited":"yes"}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"malformed":        {`{`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"trailing payload": {`{"favorited":true}{"favorited":false}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"not JSON":         {valid, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		"cross origin":     {valid, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			// Use a separate video for the base call so invalid attempts can be
			// checked for side effects before the final true state.
			target := "v1"
			resp, body := env.request(t, alice, http.MethodPost, "/api/videos/"+target+"/favorite", tc.body, tc.headers)
			if resp.StatusCode != tc.status {
				t.Fatalf("%s: status %d body %s, want %d", name, resp.StatusCode, body, tc.status)
			}
		})
	}
	// Only the valid call should have changed state; it set v1 to true.
	if status, body := favoriteState(t, env, alice, "v1"); status != http.StatusOK || body["favorited"] != true {
		t.Fatalf("state v1 after validation = %d %v, want true", status, body)
	}
	if status, _ := favoriteJSON(t, env, alice, "v1", true); status != http.StatusOK {
		t.Fatalf("repeat favorite = %d, want 200", status)
	}
	if status, body := favoriteState(t, env, bob, "v1"); status != http.StatusOK || body["favorited"] != false {
		t.Fatalf("bob state v1 = %d %v, want false", status, body)
	}
	if status, body := favoriteJSON(t, env, alice, "v1", false); status != http.StatusOK || body["favorited"] != false {
		t.Fatalf("unfavorite = %d %v", status, body)
	}
	if status, body := favoriteState(t, env, alice, "v1"); status != http.StatusOK || body["favorited"] != false {
		t.Fatalf("state after unfavorite = %d %v", status, body)
	}

	// The list API is scoped to the signed-in user and reports its count.
	if status, names, count := favoritesList(t, env, alice); status != http.StatusOK || count != 1 || len(names) != 1 || names[0] != "hidden" {
		t.Fatalf("alice favorites list = %d %v count=%d", status, names, count)
	}
	if status, names, count := favoritesList(t, env, bob); status != http.StatusOK || count != 0 || len(names) != 0 {
		t.Fatalf("bob favorites list = %d %v count=%d", status, names, count)
	}
	if resp, _ := env.request(t, guest, http.MethodGet, "/api/favorites", "", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("guest favorites list = %d, want 401", resp.StatusCode)
	}
}

func TestFavoritesPageOrderingAndDeletionCleanup(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "v1", "First Favorite", "alice", true, true)
	seedFavoriteUpload(t, "v2", "Second Favorite", "bob", true, true)
	seedFavoriteUpload(t, "draft", "Alice Draft", "alice", true, false)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	// Alice's newest favorite comes first; re-adding v1 is idempotent and must
	// not bump it ahead of the others.
	for _, name := range []string{"v1", "v2", "draft", "v1"} {
		if status, _ := favoriteJSON(t, env, alice, name, true); status != http.StatusOK {
			t.Fatalf("alice favorite %s = %d", name, status)
		}
	}
	if status, names, count := favoritesList(t, env, alice); status != http.StatusOK || count != 3 || strings.Join(names, ",") != "draft,v2,v1" {
		t.Fatalf("alice favorites = %v count=%d status=%d", names, count, status)
	}
	if status, _ := favoriteJSON(t, env, bob, "v2", true); status != http.StatusOK {
		t.Fatalf("bob favorite v2 = %d", status)
	}

	// The owner's page exposes her own ready unpublished preview; another
	// user's page only shows that user's visible favorites.
	resp, page := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice favorites page = %d", resp.StatusCode)
	}
	for _, want := range []string{"My favorites", "3 saved", `data-favorite-card="v1"`, `data-favorite-card="v2"`, `data-favorite-card="draft"`, "First Favorite", "Second Favorite", "Alice Draft", "href=\"/favorites\""} {
		if !strings.Contains(page, want) {
			t.Fatalf("alice favorites page missing %q", want)
		}
	}
	resp, bobPage := env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bob favorites page = %d", resp.StatusCode)
	}
	if !strings.Contains(bobPage, `data-favorite-card="v2"`) || strings.Contains(bobPage, `data-favorite-card="v1"`) || strings.Contains(bobPage, `data-favorite-card="draft"`) {
		t.Fatalf("bob page should contain only his own favorite: %s", bobPage)
	}
	if !strings.Contains(bobPage, "1 saved") {
		t.Fatalf("bob page missing count: %s", bobPage)
	}
	// Bob can favorite a public video by someone else, then it appears.
	if status, _ := favoriteJSON(t, env, bob, "v1", true); status != http.StatusOK {
		t.Fatalf("bob favorite v1 = %d", status)
	}
	_, bobPage = env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if !strings.Contains(bobPage, `data-favorite-card="v1"`) || !strings.Contains(bobPage, "2 saved") {
		t.Fatalf("bob page after favoriting v1 is missing v1/count: %s", bobPage)
	}

	// Unpublishing hides the video from Bob (including his existing favorite)
	// while Alice, its owner, still sees it.
	if err := store.SetPublished("v1", false); err != nil {
		t.Fatal(err)
	}
	if status, names, _ := favoritesList(t, env, bob); status != http.StatusOK || strings.Join(names, ",") != "v2" {
		t.Fatalf("bob favorites after unpublish = %v status=%d", names, status)
	}
	if status, _ := favoriteState(t, env, bob, "v1"); status != http.StatusNotFound {
		t.Fatalf("bob state of unpublished v1 = %d, want 404", status)
	}
	_, bobPage = env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if strings.Contains(bobPage, `data-favorite-card="v1"`) || !strings.Contains(bobPage, "1 saved") {
		t.Fatalf("bob page should drop unpublished v1: %s", bobPage)
	}
	_, alicePage := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if !strings.Contains(alicePage, `data-favorite-card="v1"`) || !strings.Contains(alicePage, "3 saved") {
		t.Fatalf("owner page should keep her unpublished ready video: %s", alicePage)
	}

	// Deleting the owner's video removes favorites rows for every user; the
	// list endpoint reads rows directly, so a missing cleanup would still show
	// v1 here.
	resp, _ = env.request(t, alice, http.MethodPost, "/delete", url.Values{"filename": {"v1"}}.Encode(),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("delete v1 = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if _, names, _ := favoritesList(t, env, alice); strings.Join(names, ",") != "draft,v2" {
		t.Fatalf("alice favorites after delete = %v, want draft,v2", names)
	}
	if _, names, _ := favoritesList(t, env, bob); strings.Join(names, ",") != "v2" {
		t.Fatalf("bob favorites after delete = %v, want v2", names)
	}
	if resp, _ := env.request(t, alice, http.MethodGet, "/player/v1", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted player = %d, want 404", resp.StatusCode)
	}

	// The Chinese page uses the same account data and translated headings.
	u, _ := url.Parse(env.server.URL)
	alice.Jar.SetCookies(u, []*http.Cookie{{Name: "lang", Value: "zh", Path: "/"}})
	_, zhPage := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	for _, want := range []string{"我的收藏", "收藏的视频", "2 个", "取消收藏", "本机缓存", "打开离线播放器"} {
		if !strings.Contains(zhPage, want) {
			t.Fatalf("zh favorites page missing %q", want)
		}
	}
}

func TestFavoriteStateOnIndexAndPlayer(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "ui1", "Index Favorite One", "creator", true, true)
	seedFavoriteUpload(t, "ui2", "Index Favorite Two", "creator", true, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")
	if status, _ := favoriteJSON(t, env, alice, "ui1", true); status != http.StatusOK {
		t.Fatalf("alice favorite ui1 = %d", status)
	}
	if status, _ := favoriteJSON(t, env, bob, "ui2", true); status != http.StatusOK {
		t.Fatalf("bob favorite ui2 = %d", status)
	}

	countActive := func(body string) int { return strings.Count(body, "card-favorite-btn is-favorited") }
	_, guestIndex := env.request(t, guest, http.MethodGet, "/", "", nil)
	_, aliceIndex := env.request(t, alice, http.MethodGet, "/", "", nil)
	_, bobIndex := env.request(t, bob, http.MethodGet, "/", "", nil)
	if countActive(guestIndex) != 0 {
		t.Fatalf("guest index should have no active favorite stars")
	}
	if countActive(aliceIndex) != 1 || !strings.Contains(aliceIndex, `data-favorite-filename="ui1"`) {
		t.Fatalf("alice index should mark exactly ui1 as favorite (active=%d)", countActive(aliceIndex))
	}
	if countActive(bobIndex) != 1 {
		t.Fatalf("bob index should mark exactly ui2 as favorite (active=%d)", countActive(bobIndex))
	}
	if strings.Count(aliceIndex, "card-favorite-btn") < 2 {
		t.Fatalf("index cards should expose favorite quick actions")
	}
	for _, want := range []string{`data-cache-filename="ui1"`, "/static/favorites.js", "/static/cache.js", `href="/favorites"`} {
		if !strings.Contains(aliceIndex, want) {
			t.Fatalf("index missing %q", want)
		}
	}

	// Player buttons are server-rendered for the viewer and keep the login/action context.
	_, alicePlayer := env.request(t, alice, http.MethodGet, "/player/ui1", "", nil)
	_, bobPlayer := env.request(t, bob, http.MethodGet, "/player/ui1", "", nil)
	_, guestPlayer := env.request(t, guest, http.MethodGet, "/player/ui1", "", nil)
	if !strings.Contains(alicePlayer, `class="library-btn favorite-btn is-favorited"`) || !strings.Contains(alicePlayer, `id="favoriteBtn"`) {
		t.Fatalf("alice player should render an active favorite button")
	}
	if strings.Contains(bobPlayer, `class="library-btn favorite-btn is-favorited"`) {
		t.Fatalf("bob player must not render ui1 as favorited")
	}
	if strings.Contains(guestPlayer, `class="library-btn favorite-btn is-favorited"`) {
		t.Fatalf("guest player must not render ui1 as favorited")
	}
	for _, body := range []string{alicePlayer, bobPlayer, guestPlayer} {
		for _, want := range []string{`id="favoriteBtn"`, `id="cacheBtn"`, `data-cache-filename="ui1"`, "/static/favorites.js", "/static/cache.js", "favorites.js", "cache.js"} {
			if !strings.Contains(body, want) {
				t.Fatalf("player missing %q", want)
			}
		}
	}
	// The active state is per user and appears after Bob favorites ui1 too.
	if status, _ := favoriteJSON(t, env, bob, "ui1", true); status != http.StatusOK {
		t.Fatalf("bob favorite ui1 = %d", status)
	}
	_, bobPlayer = env.request(t, bob, http.MethodGet, "/player/ui1", "", nil)
	if !strings.Contains(bobPlayer, `class="library-btn favorite-btn is-favorited"`) {
		t.Fatalf("bob player should update after favoriting ui1")
	}
}
