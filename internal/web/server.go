package web

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"summavox/internal/config"
)

type server struct {
	events      *eventHub
	commentRevs *commentRevisions
}

// New builds the HTTP handler with every route registered.
func New() http.Handler {
	s := &server{events: newEventHub(), commentRevs: newCommentRevisions()}
	mux := http.NewServeMux()

	// static files (css/js/languages + runtime media/uploads)
	mux.Handle("GET /static/", staticFileHandler(config.StaticDir))

	// pages
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /login", s.handleLogin)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("GET /register", s.handleRegister)
	mux.HandleFunc("POST /register", s.handleRegister)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("GET /set-language/{lang}", s.handleSetLanguage)
	mux.HandleFunc("GET /avatar/{username}", s.handleAvatar)
	mux.HandleFunc("GET /profile", s.handleProfile)
	mux.HandleFunc("GET /favorites", s.handleFavorites)
	mux.HandleFunc("GET /watch-later", s.handleWatchLater)
	mux.HandleFunc("GET /u/{username}", s.handlePublicProfile)
	mux.HandleFunc("GET /upload", s.handleUpload)
	mux.HandleFunc("POST /upload", s.handleUpload)
	mux.HandleFunc("GET /youtube", s.handleYouTube)
	mux.HandleFunc("POST /youtube", s.handleYouTube)
	mux.HandleFunc("GET /manageVideo", s.handleManage)
	mux.HandleFunc("POST /manageVideo", s.handleManage)
	mux.HandleFunc("POST /manageVideo/publish", s.handlePublish)
	mux.HandleFunc("POST /videoInfo", s.handleVideoInfo)
	mux.HandleFunc("POST /resummarize", s.handleResummarize)
	mux.HandleFunc("POST /regenerateTags", s.handleRegenerateTags)
	mux.HandleFunc("POST /generateSubtitle", s.handleGenerateSubtitle)
	mux.HandleFunc("POST /videoInfo/cover", s.handleCoverUpload)
	mux.HandleFunc("POST /videoInfo/cover/delete", s.handleCoverDelete)
	mux.HandleFunc("GET /addSubtitle", s.handleAddSubtitle)
	mux.HandleFunc("POST /addSubtitle", s.handleAddSubtitle)
	mux.HandleFunc("POST /refreshSubtitle", s.handleRefreshSubtitle)
	mux.HandleFunc("POST /addSub", s.handleAddSub)
	mux.HandleFunc("POST /delete", s.handleDelete)
	mux.HandleFunc("GET /player/{filename}", s.handlePlayer)
	mux.HandleFunc("GET /cover/{filename}", s.handleCover)
	mux.HandleFunc("GET /offline", s.handleOfflinePage)
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)

	// JSON APIs
	mux.HandleFunc("GET /api/status/{filename}", s.handleStatus)
	mux.HandleFunc("GET /api/events/{filename}", s.handleEvents)
	mux.HandleFunc("GET /api/danmaku/{filename}", s.handleDanmaku)
	mux.HandleFunc("POST /api/danmaku/{filename}", s.handleDanmaku)
	mux.HandleFunc("DELETE /api/danmaku/{filename}/{id}", s.handleDanmakuDelete)
	mux.HandleFunc("GET /api/comments/{filename}", s.handleComments)
	mux.HandleFunc("POST /api/comments/{filename}", s.handleComments)
	mux.HandleFunc("POST /api/comments/{filename}/{id}/delete", s.handleCommentDelete)
	mux.HandleFunc("POST /api/comments/{filename}/{id}/react", s.handleCommentReact)
	mux.HandleFunc("POST /api/comments/{filename}/{id}/pin", s.handleCommentPin)
	mux.HandleFunc("POST /api/ask/{filename}", s.handleAsk)
	mux.HandleFunc("POST /api/profile", s.handleProfileUpdate)
	mux.HandleFunc("POST /api/profile/avatar", s.handleAvatarUpload)
	mux.HandleFunc("DELETE /api/profile/avatar", s.handleAvatarRemove)
	mux.HandleFunc("POST /api/profile/password", s.handleProfilePassword)
	mux.HandleFunc("GET /api/users/{username}/preview", s.handlePublicProfilePreview)
	mux.HandleFunc("GET /api/videos/{filename}/reaction", s.handleReaction)
	mux.HandleFunc("POST /api/videos/{filename}/reaction", s.handleReaction)
	mux.HandleFunc("GET /api/favorites", s.handleFavoritesList)
	mux.HandleFunc("GET /api/favorite-folders", s.handleFavoriteFoldersList)
	mux.HandleFunc("POST /api/favorite-folders", s.handleFavoriteFolderCreate)
	mux.HandleFunc("POST /api/favorite-folders/reorder", s.handleFavoriteFolderReorder)
	mux.HandleFunc("POST /api/favorite-folders/{id}/rename", s.handleFavoriteFolderRename)
	mux.HandleFunc("POST /api/favorite-folders/{id}/delete", s.handleFavoriteFolderDelete)
	mux.HandleFunc("GET /api/videos/{filename}/favorite", s.handleFavorite)
	mux.HandleFunc("POST /api/videos/{filename}/favorite", s.handleFavorite)
	mux.HandleFunc("GET /api/watch-later", s.handleWatchLaterList)
	mux.HandleFunc("GET /api/videos/{filename}/watch-later", s.handleWatchLaterItem)
	mux.HandleFunc("POST /api/videos/{filename}/watch-later", s.handleWatchLaterItem)
	mux.HandleFunc("GET /api/videos/{filename}/qualities", s.handleVideoQualities)
	mux.HandleFunc("GET /api/videos/{filename}/subtitles", s.handleVideoSubtitles)

	return logRequests(withSessionRefresh(mux))
}

// staticFileHandler serves files only: directories and dot-files (temporary or
// archived avatars) are never listed or exposed. This keeps /static/user/ from
// becoming a username list while preserving all existing media URLs.
func staticFileHandler(root string) http.Handler {
	files := http.FileServer(http.Dir(root))
	return http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") || strings.ContainsAny(r.URL.Path, "\\:\x00") {
			http.NotFound(w, r)
			return
		}
		cleaned := path.Clean("/" + r.URL.Path)
		relative := strings.TrimPrefix(cleaned, "/")
		if relative == "" {
			http.NotFound(w, r)
			return
		}
		for _, part := range strings.Split(relative, "/") {
			if strings.HasPrefix(part, ".") {
				http.NotFound(w, r)
				return
			}
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		switch strings.ToLower(path.Ext(relative)) {
		case ".js", ".css":
			// The templates add a mtime version query; no-cache also makes
			// ordinary refreshes revalidate these assets instead of running
			// a stale script against freshly deployed HTML.
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	}))
}

// logRequests is a tiny request logger (method, path, status, duration).
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(recorder, r)
		if r.URL.Path != "/api/status/" && true { // keep log compact but complete
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path,
				recorder.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Flush keeps streaming responses (SSE) working through the request logger.
func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func decodeJSON(r *http.Request, target any) error {
	return json.NewDecoder(r.Body).Decode(target)
}
