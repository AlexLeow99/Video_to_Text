package web

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"summavox/internal/ai"
	"summavox/internal/config"
	"summavox/internal/store"
)

// handleComments lists (GET) or stores (POST) comments, optionally with an
// image/GIF attachment (multipart field "image").
func (s *server) handleComments(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if _, ok := visibleUploadForAPI(w, r, filename); !ok {
		return
	}
	if r.Method == http.MethodGet {
		rows, _ := store.ListComments(filename)
		writeJSON(w, http.StatusOK, rows)
		return
	}
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in to comment."})
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil && err != http.ErrNotMultipart {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Could not parse the form."})
		return
	}
	content := strings.TrimSpace(r.FormValue("content"))
	if runes := []rune(content); len(runes) > 500 {
		content = string(runes[:500])
	}
	imageRel := ""
	file, header, err := r.FormFile("image")
	if err == nil && header != nil && header.Filename != "" {
		defer file.Close()
		ext := strings.ToLower(filepath.Ext(header.Filename))
		if !config.AllowedImageExts[ext] {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": "Only PNG, JPG, GIF or WebP images are allowed."})
			return
		}
		blob, _ := io.ReadAll(io.LimitReader(file, config.MaxCommentImageBytes+1))
		if len(blob) > config.MaxCommentImageBytes {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": "Image is too large (max 8 MB)."})
			return
		}
		if len(blob) == 0 || !validImageBlob(blob) {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": "The uploaded file is not a valid image."})
			return
		}
		name := randomHex(16) + ext
		if err := os.WriteFile(filepath.Join(config.CommentsDir, name), blob, 0o644); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		imageRel = "uploads/comments/" + name
	}
	if content == "" && imageRel == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Comment is empty."})
		return
	}
	comment := &store.Comment{
		Filename: filename, Username: user, Content: content,
		Image: imageRel, CreatedAt: store.Now(),
	}
	if err := store.InsertComment(comment); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": comment.ID, "filename": filename, "username": user,
		"content": content, "image": imageRel, "created_at": comment.CreatedAt,
	})
}

// handleCommentDelete removes one comment (author only).
func (s *server) handleCommentDelete(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in first."})
		return
	}
	filename := r.PathValue("filename")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad id"})
		return
	}
	comment, err := store.CommentByID(filename, id)
	if err != nil || comment == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Comment not found."})
		return
	}
	if comment.Username != user {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "You can only delete your own comments."})
		return
	}
	if comment.Image != "" {
		_ = os.Remove(filepath.Join(config.StaticDir, filepath.FromSlash(comment.Image)))
	}
	store.DeleteComment(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleAsk answers a question about a video using its subtitle transcript.
func (s *server) handleAsk(w http.ResponseWriter, r *http.Request) {
	if _, ok := visibleUploadForAPI(w, r, r.PathValue("filename")); !ok {
		return
	}
	filename := r.PathValue("filename")
	var body struct {
		Question string `json:"question"`
	}
	_ = decodeJSON(r, &body)
	question := strings.TrimSpace(body.Question)
	if question == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Question is empty."})
		return
	}
	if runes := []rune(question); len(runes) > 500 {
		question = string(runes[:500])
	}
	subtitle := readSubtitle(filename)
	if strings.TrimSpace(subtitle) == "" {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"error": "This video has no subtitle to answer from yet."})
		return
	}
	answer, err := ai.Ask(subtitle, question)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"answer": answer})
}
