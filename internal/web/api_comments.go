package web

import (
	"encoding/json"
	"errors"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"summavox/internal/config"
	"summavox/internal/store"
)

// handleComments lists (GET) or stores (POST) comments. A comment can carry up
// to config.MaxCommentImages images, sent as repeated "images" multipart
// fields; the legacy single "image" field is still accepted. Originals are kept
// for explicit viewing while compressed thumb/preview files drive the UI.
func (s *server) handleComments(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		viewer := sessionUser(r)
		etag := s.commentETag(filename, viewer)
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("Vary", "Cookie")
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		rows, err := store.ListCommentsFor(filename, viewer)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Could not load comments."})
			return
		}
		decorateComments(rows, viewer, record.Username)
		w.Header().Set("ETag", etag)
		writeJSON(w, http.StatusOK, rows)
		return
	}
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Please log in to comment."})
		return
	}
	// Cap the whole request before multipart parsing can buffer arbitrary
	// amounts of image data. ParseMultipartForm then spills large files to
	// temporary storage, which RemoveAll reclaims before this handler returns.
	r.Body = http.MaxBytesReader(w, r.Body, config.MaxCommentRequestBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil && err != http.ErrNotMultipart {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
				"error": T(r, "comments.image_total_too_large", "count", config.MaxCommentImages, "size", config.MaxCommentImageBytes>>20),
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "comments.form_invalid")})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	content := strings.TrimSpace(r.FormValue("content"))
	if runes := []rune(content); len(runes) > 500 {
		content = string(runes[:500])
	}

	// Validate thread placement before doing any expensive image decoding.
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

	uploads := commentUploadHeaders(r)
	if len(uploads) > config.MaxCommentImages {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": T(r, "comments.image_limit", "count", config.MaxCommentImages),
		})
		return
	}
	if content == "" && len(uploads) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Comment is empty."})
		return
	}
	images := []store.CommentImage{}
	var writtenFiles []string
	if len(uploads) > 0 {
		saved, written, err := saveCommentImageUploads(uploads)
		if err != nil {
			status, message := commentImageError(r, filename, err)
			writeJSON(w, status, map[string]string{"error": message})
			return
		}
		images, writtenFiles = saved, written
	}
	imageRel := ""
	if len(images) > 0 {
		imageRel = images[0].Original
	}
	comment := &store.Comment{
		Filename: filename, Username: user, Content: content,
		Image: imageRel, Images: images, CreatedAt: store.Now(), ParentID: parentID, ReplyTo: replyTo,
	}
	if err := store.InsertComment(comment); err != nil {
		removeFiles(writtenFiles)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// The version bump happens before the hint is published, so a viewer who
	// reacts to the hint immediately can never receive a matching 304 for the
	// pre-insert list.
	s.commentRevs.bump(filename)
	s.events.publish(filename, map[string]any{
		"type": "comment-new", "comment_id": comment.ID, "parent_id": parentID, "username": user,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"id": comment.ID, "filename": filename, "username": user,
		"display_name": comment.DisplayName,
		"content":      content, "image": imageRel, "images": images, "created_at": comment.CreatedAt,
		"parent_id": parentID, "reply_to": replyTo, "reply_to_name": comment.ReplyToName, "pinned": false,
		"likes": 0, "dislikes": 0, "user_reaction": 0,
		"can_pin": parentID == 0 && user == record.Username, "can_delete": true,
		"replies": []store.Comment{},
	})
}

// commentUploadHeaders gathers image files in display order. New clients send
// repeated "images" fields; older clients still send one "image" field.
func commentUploadHeaders(r *http.Request) []*multipart.FileHeader {
	if r.MultipartForm == nil {
		return nil
	}
	headers := []*multipart.FileHeader{}
	for _, field := range []string{"images", "image"} {
		for _, header := range r.MultipartForm.File[field] {
			if header == nil {
				continue
			}
			if header.Filename == "" && header.Size == 0 {
				continue
			}
			headers = append(headers, header)
		}
	}
	return headers
}

// commentImageError maps image processing failures to a status code and a
// localized, user-safe message. Internal write/decode errors are logged and
// reported generically.
func commentImageError(r *http.Request, filename string, err error) (int, string) {
	switch {
	case errors.Is(err, errCommentImageTooBig):
		return http.StatusRequestEntityTooLarge,
			T(r, "comments.image_too_large", "size", config.MaxCommentImageBytes>>20)
	case errors.Is(err, errCommentImageTooManyPixels):
		return http.StatusBadRequest,
			T(r, "comments.image_too_many_pixels", "megapixels", config.MaxCommentImagePixels/1_000_000)
	case errors.Is(err, errCommentImageInvalid):
		return http.StatusBadRequest, T(r, "comments.image_invalid")
	default:
		log.Printf("comment image processing %s: %v", filename, err)
		return http.StatusInternalServerError, T(r, "comments.image_process_failed")
	}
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
	removeCommentImagePaths(images)
	if deleted > 0 {
		s.commentRevs.bump(filename)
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
	s.commentRevs.bump(filename)
	likes, dislikes, userReaction, err := store.CommentReactionSummaryFor(id, user)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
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
	s.commentRevs.bump(filename)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "pinned": body.Pinned})
}

// handleAsk answers a question about a video using its subtitle transcript.
// Subtitles are the master switch for the AI Q&A feature: a dormant AI ask
// flag is not enough while subtitles are off. The gate runs before question
// validation so a disabled video always gets the localized 403.
func (s *server) handleAsk(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if !record.FeatureSubtitles || !record.FeatureAIAsk {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": T(r, "flash.ai_ask_disabled")})
		return
	}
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
	answer, err := askVideo(subtitle, question)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"answer": answer})
}
