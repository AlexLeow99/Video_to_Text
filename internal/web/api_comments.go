package web

import (
	"encoding/json"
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
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		viewer := sessionUser(r)
		rows, err := store.ListCommentsFor(filename, viewer)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load comments."})
			return
		}
		decorateComments(rows, viewer, record.Username)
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
	parentID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("parent_id")), 10, 64)
	replyTo := strings.TrimSpace(r.FormValue("reply_to"))
	if parentID > 0 {
		parent, err := store.CommentByID(filename, parentID)
		if err != nil || parent == nil || parent.ParentID != 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Parent comment not found."})
			return
		}
		if runes := []rune(replyTo); len(runes) > 64 {
			replyTo = string(runes[:64])
		}
	} else {
		parentID = 0
		replyTo = ""
	}
	comment := &store.Comment{
		Filename: filename, Username: user, Content: content,
		Image: imageRel, CreatedAt: store.Now(), ParentID: parentID, ReplyTo: replyTo,
	}
	if err := store.InsertComment(comment); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.events.publish(filename, map[string]any{
		"type": "comment-new",
		"comment": map[string]any{
			"id": comment.ID, "filename": filename, "username": user,
			"display_name": comment.DisplayName, "content": content, "image": imageRel,
			"created_at": comment.CreatedAt, "parent_id": parentID, "reply_to": replyTo,
			"pinned": false, "likes": 0, "dislikes": 0, "user_reaction": 0,
			"replies": []store.Comment{},
		},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"id": comment.ID, "filename": filename, "username": user,
		"display_name": comment.DisplayName,
		"content":      content, "image": imageRel, "created_at": comment.CreatedAt,
		"parent_id": parentID, "reply_to": replyTo, "pinned": false,
		"likes": 0, "dislikes": 0, "user_reaction": 0,
		"can_pin": parentID == 0 && user == record.Username, "can_delete": true,
		"replies": []store.Comment{},
	})
}

// decorateComments fills the viewer-dependent permission flags used by both
// the server template and the JSON API.
func decorateComments(comments []store.Comment, viewer, owner string) {
	for i := range comments {
		c := &comments[i]
		c.CanDelete = viewer != "" && (viewer == c.Username || (owner != "" && viewer == owner))
		c.CanPin = viewer != "" && owner != "" && viewer == owner && c.ParentID == 0
		decorateComments(c.Replies, viewer, owner)
	}
}

// handleCommentDelete removes a comment and its replies. The comment author
// and the video owner may delete.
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
	record, _ := store.UploadByFilename(filename)
	if comment.Username != user && (record == nil || record.Username != user) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "You can only delete your own comments or comments on your videos."})
		return
	}
	images, deleted, err := store.DeleteCommentTree(filename, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for _, image := range images {
		_ = os.Remove(filepath.Join(config.StaticDir, filepath.FromSlash(image)))
	}
	if deleted > 0 {
		s.events.publish(filename, map[string]any{"type": "comment-delete", "comment_id": id})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted})
}

// handleCommentReact sets, switches or clears the signed-in viewer's like or
// dislike on one comment.
func (s *server) handleCommentReact(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in first."})
		return
	}
	filename := r.PathValue("filename")
	if _, ok := visibleUploadForAPI(w, r, filename); !ok {
		return
	}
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
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Expected a JSON request."})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var body struct {
		Reaction string `json:"reaction"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid reaction request."})
		return
	}
	value := 0
	switch body.Reaction {
	case "like":
		value = 1
	case "dislike":
		value = -1
	case "none":
		value = 0
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid reaction."})
		return
	}
	if err := store.SetCommentReaction(id, user, value); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	likes, dislikes, userReaction, err := store.CommentReactionSummaryFor(id, user)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.events.publish(filename, map[string]any{
		"type": "comment-reaction", "comment_id": id,
		"likes": likes, "dislikes": dislikes, "actor": user, "value": value,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"likes": likes, "dislikes": dislikes, "user_reaction": userReaction,
	})
}

// handleCommentPin lets the video owner pin or unpin one top-level comment.
func (s *server) handleCommentPin(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in first."})
		return
	}
	filename := r.PathValue("filename")
	record, err := store.UploadByFilename(filename)
	if err != nil || record == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Video not found."})
		return
	}
	if record.Username != user {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Only the video owner can pin comments."})
		return
	}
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
	if comment.ParentID != 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Only top-level comments can be pinned."})
		return
	}
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Expected a JSON request."})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var body struct {
		Pinned bool `json:"pinned"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid pin request."})
		return
	}
	if err := store.SetCommentPinned(filename, id, body.Pinned); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// Pinning one comment also unpins any previous one; clients apply the new
	// single-pin state and fall back to a refresh if they do not know the row.
	s.events.publish(filename, map[string]any{
		"type": "comment-pin", "comment_id": id, "pinned": body.Pinned,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "pinned": body.Pinned})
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
