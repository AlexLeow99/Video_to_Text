package web

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"summavox/internal/store"
)

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// handleStatus is polled by the player page while a job is running.
func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	record, ok := visibleUploadForAPI(w, r, r.PathValue("filename"))
	if !ok {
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
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		rows, err := store.ListDanmaku(filename)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load danmaku."})
			return
		}
		writeJSON(w, http.StatusOK, danmakuDTOs(rows))
		return
	}
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in to send danmaku."})
		return
	}
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Expected application/json."})
		return
	}
	var body struct {
		Content string          `json:"content"`
		Color   string          `json:"color"`
		Mode    string          `json:"mode"`
		Size    string          `json:"size"`
		Time    float64         `json:"time"`
		Kind    string          `json:"kind"`
		Effect  json.RawMessage `json:"effect"`
		Bas     string          `json:"bas"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBASSourceBytes+maxAdvancedEffectBytes+(8<<10))
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid danmaku payload."})
		return
	}
	// Plain comments must remain publishable even while the owner previews an
	// unfinished upload. Visual/BAS effects require a finished video.
	kind := body.Kind
	if kind == "" {
		kind = "normal"
	}
	if kind != "normal" && record.Status != "ready" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Advanced danmaku are available on ready videos."})
		return
	}
	timePoint := body.Time
	if timePoint < 0 {
		timePoint = 0
	}
	item := &store.Danmaku{
		Filename: filename, Username: user, Color: "#ffffff", Mode: "scroll", Size: "m",
		Time: timePoint, CreatedAt: store.Now(), Kind: kind,
	}
	switch kind {
	case "normal":
		content := strings.TrimSpace(body.Content)
		if content == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Danmaku text is empty."})
			return
		}
		if runes := []rune(content); len(runes) > 100 {
			content = string(runes[:100])
		}
		item.Content = content
		if colorRe.MatchString(body.Color) {
			item.Color = body.Color
		}
		if body.Mode == "top" || body.Mode == "bottom" {
			item.Mode = body.Mode
		}
		if body.Size == "s" || body.Size == "l" {
			item.Size = body.Size
		}
	case "advanced":
		effect, canonical, err := parseAdvancedEffect(body.Effect)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		item.Content = effect.Content
		item.Color = effect.Keyframes[0].Color
		item.Mode = "advanced"
		item.Size = "custom"
		item.Effect = string(canonical)
	case "bas":
		source, err := validateBASSource(body.Bas)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		item.Content = "BAS"
		item.Mode = "bas"
		item.Bas = source
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported danmaku kind."})
		return
	}
	if err := store.InsertDanmaku(item); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	dto := danmakuDTOFrom(*item)
	s.events.publish(filename, map[string]any{"type": "danmaku-new", "danmaku": dto})
	writeJSON(w, http.StatusOK, dto)
}

// canDeleteDanmaku decides who may remove a particular bullet: its author, or
// the owner of the video it belongs to.
func canDeleteDanmaku(viewer string, record *store.Upload, item *store.Danmaku) bool {
	if viewer == "" || record == nil || item == nil {
		return false
	}
	if viewer == record.Username {
		return true
	}
	return item.Username != "" && viewer == item.Username
}

// handleDanmakuDelete removes one danmaku from a video. A signed-in user may
// delete their own danmaku; the video's owner may delete any danmaku on it.
func (s *server) handleDanmakuDelete(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in first."})
		return
	}
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid danmaku id."})
		return
	}
	item, err := store.DanmakuByID(filename, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load danmaku."})
		return
	}
	if item == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Danmaku not found."})
		return
	}
	if !canDeleteDanmaku(user, record, item) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "You can only delete your own danmaku or danmaku on your videos."})
		return
	}
	deleted, err := store.DeleteDanmaku(filename, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not delete danmaku."})
		return
	}
	if !deleted {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Danmaku not found."})
		return
	}
	s.events.publish(filename, map[string]any{"type": "danmaku-delete", "id": id})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}
