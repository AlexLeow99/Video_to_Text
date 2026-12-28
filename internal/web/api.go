package web

import (
	"net/http"
	"regexp"
	"strings"

	"summavox/internal/store"
)

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// handleStatus is polled by the player page while a job is running.
func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	record, err := store.UploadByFilename(r.PathValue("filename"))
	if err != nil || record == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": record.Status, "progress": record.Progress,
		"stage": record.Stage, "error": record.Error,
	})
}

// handleDanmaku lists (GET) or stores (POST) bullet comments.
func (s *server) handleDanmaku(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if r.Method == http.MethodGet {
		rows, _ := store.ListDanmaku(filename)
		writeJSON(w, http.StatusOK, rows)
		return
	}
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in to send danmaku."})
		return
	}
	var body struct {
		Content string  `json:"content"`
		Color   string  `json:"color"`
		Mode    string  `json:"mode"`
		Size    string  `json:"size"`
		Time    float64 `json:"time"`
	}
	_ = decodeJSON(r, &body)
	content := strings.TrimSpace(body.Content)
	if content == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Danmaku text is empty."})
		return
	}
	if runes := []rune(content); len(runes) > 100 {
		content = string(runes[:100])
	}
	color := body.Color
	if !colorRe.MatchString(color) {
		color = "#ffffff"
	}
	mode := body.Mode
	if mode != "top" && mode != "bottom" {
		mode = "scroll"
	}
	size := body.Size
	if size != "s" && size != "l" {
		size = "m"
	}
	timePoint := body.Time
	if timePoint < 0 {
		timePoint = 0
	}
	item := &store.Danmaku{
		Filename: filename, Username: user, Content: content,
		Color: color, Mode: mode, Size: size, Time: timePoint, CreatedAt: store.Now(),
	}
	if err := store.InsertDanmaku(item); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": item.ID, "username": user, "content": content,
		"color": color, "mode": mode, "size": size, "time": timePoint,
		"created_at": item.CreatedAt,
	})
}
