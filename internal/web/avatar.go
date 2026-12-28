package web

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"summavox/internal/config"
	"summavox/internal/store"
)

const (
	avatarSize            = 512
	maxAvatarUploadBytes  = 8 << 20
	maxAvatarInputPixels  = 25_000_000
	maxAvatarRequestBytes = maxAvatarUploadBytes + 1<<20
)

var (
	errAvatarTooLarge  = errors.New("avatar: image is too large")
	errAvatarInvalid   = errors.New("avatar: invalid image")
	errAvatarTooManyPx = errors.New("avatar: too many pixels")
)

// normalizeAvatar validates and decodes an uploaded picture, center-crops it
// to a square, scales it to 512×512 and re-encodes it as a clean PNG. Besides
// normalizing sizes it strips EXIF/metadata and never trusts a supplied MIME
// type or file extension.
func normalizeAvatar(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errAvatarInvalid
	}
	if len(data) > maxAvatarUploadBytes {
		return nil, errAvatarTooLarge
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, fmt.Errorf("%w: %v", errAvatarInvalid, err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxAvatarInputPixels {
		return nil, errAvatarTooManyPx
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errAvatarInvalid, err)
	}
	bounds := src.Bounds()
	side := bounds.Dx()
	if bounds.Dy() < side {
		side = bounds.Dy()
	}
	if side < 1 {
		return nil, errAvatarInvalid
	}
	crop := image.Rect(
		bounds.Min.X+(bounds.Dx()-side)/2,
		bounds.Min.Y+(bounds.Dy()-side)/2,
		bounds.Min.X+(bounds.Dx()-side)/2+side,
		bounds.Min.Y+(bounds.Dy()-side)/2+side,
	)
	var finished image.Image = src
	// The browser cropper already uploads a 512px square; in that common case
	// skip the expensive scaler and only do the validating decode + clean PNG
	// re-encode.
	if bounds.Dx() != avatarSize || bounds.Dy() != avatarSize {
		dst := image.NewRGBA(image.Rect(0, 0, avatarSize, avatarSize))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, xdraw.Src, nil)
		finished = dst
	}

	var out bytes.Buffer
	if err := png.Encode(&out, finished); err != nil {
		return nil, fmt.Errorf("encode avatar: %w", err)
	}
	return out.Bytes(), nil
}

// avatarPath uses the immutable numeric user ID. The leading "@" can never be
// part of a registered username, so it cannot collide with legacy username.png
// files (even on Windows' case-insensitive filesystem).
func avatarPath(userID int64) string {
	return filepath.Join(config.UserDir, fmt.Sprintf("@u%d.png", userID))
}

func legacyAvatarPath(username string) string {
	if !pathNameRe.MatchString(username) {
		return ""
	}
	return filepath.Join(config.UserDir, username+".png")
}

func isNonEmptyFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

// resolveAvatarPath prefers the ID-addressed avatar and falls back to a legacy
// username.png file until that account uploads or resets its picture.
func resolveAvatarPath(userID int64, username string) string {
	path := avatarPath(userID)
	if isNonEmptyFile(path) {
		return path
	}
	legacy := legacyAvatarPath(username)
	if isNonEmptyFile(legacy) {
		return legacy
	}
	return ""
}

func hasCustomAvatar(userID int64, username string) bool {
	return resolveAvatarPath(userID, username) != ""
}

// saveNormalizedAvatar writes the finished PNG to a same-directory temp file
// and renames it over the current avatar, so a failed upload can never leave a
// partially-written avatar behind.
func saveNormalizedAvatar(userID int64, username string, data []byte) error {
	if userID <= 0 {
		return fmt.Errorf("invalid avatar user id")
	}
	if err := os.MkdirAll(config.UserDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(config.UserDir, ".avatar-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed, committed := false, false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	closed = true
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, avatarPath(userID)); err != nil {
		return err
	}
	committed = true
	// Old username-addressed avatars may be shared by two differently-cased
	// accounts on Windows. Once this account has its ID-addressed copy, archive
	// the legacy file so it cannot resurface after a later reset.
	if legacy := legacyAvatarPath(username); legacy != "" && isNonEmptyFile(legacy) {
		if err := archiveAvatarFile(legacy); err != nil {
			log.Printf("archive legacy avatar for %s: %v", username, err)
		}
	}
	return nil
}

// archiveAvatarFile keeps a removed picture as a timestamped sibling instead
// of deleting it. The public /avatar route ignores these archive files, so the
// user immediately falls back to the generated initial while the old file
// remains recoverable.
func archiveAvatarFile(path string) error {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("avatar path is a directory")
	}
	archive := filepath.Join(config.UserDir,
		fmt.Sprintf(".removed-%s-%d.png", strings.TrimSuffix(filepath.Base(path), ".png"), time.Now().UnixNano()))
	return os.Rename(path, archive)
}

func archiveAvatar(userID int64, username string) error {
	for _, path := range []string{avatarPath(userID), legacyAvatarPath(username)} {
		if err := archiveAvatarFile(path); err != nil {
			return err
		}
	}
	return nil
}

func freshAvatarURL(username string) string {
	return "/avatar/" + url.PathEscape(username) + "?v=" + strconv.FormatInt(time.Now().UnixNano(), 10)
}

func (s *server) handleAvatarUpload(w http.ResponseWriter, r *http.Request) {
	account, ok := profileAPIUser(w, r)
	if !ok {
		return
	}
	username := account.Username
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": T(r, "profile.choose_image")})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarRequestBytes)
	parseErr := r.ParseMultipartForm(1 << 20)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if parseErr != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(parseErr, &tooLarge) || strings.Contains(parseErr.Error(), "request body too large") {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": T(r, "profile.avatar_upload_too_large")})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.choose_image")})
		return
	}
	file, _, err := r.FormFile("avatar")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.choose_image")})
		return
	}
	raw, readErr := io.ReadAll(io.LimitReader(file, maxAvatarUploadBytes+1))
	_ = file.Close()
	if readErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.choose_image")})
		return
	}
	if len(raw) > maxAvatarUploadBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": T(r, "profile.avatar_upload_too_large")})
		return
	}
	normalized, err := normalizeAvatar(raw)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errAvatarTooLarge) || errors.Is(err, errAvatarTooManyPx) {
			status = http.StatusRequestEntityTooLarge
		}
		writeJSON(w, status, map[string]string{"error": T(r, "profile.avatar_invalid")})
		return
	}
	if err := saveNormalizedAvatar(account.ID, username, normalized); err != nil {
		log.Printf("save avatar for %s: %v", username, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "profile.avatar_failed")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "avatar_url": freshAvatarURL(username), "has_custom": true,
	})
}

func (s *server) handleAvatarRemove(w http.ResponseWriter, r *http.Request) {
	account, ok := profileAPIUser(w, r)
	if !ok {
		return
	}
	username := account.Username
	if err := archiveAvatar(account.ID, username); err != nil {
		log.Printf("archive avatar for %s: %v", username, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "profile.avatar_remove_failed")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "avatar_url": freshAvatarURL(username), "has_custom": false,
	})
}

// handleAvatar serves the uploaded avatar or a generated SVG initial.
func (s *server) handleAvatar(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	account, err := store.UserByUsername(username)
	if err != nil {
		log.Printf("load avatar account %s: %v", username, err)
		http.Error(w, "Could not load avatar.", http.StatusInternalServerError)
		return
	}
	if account == nil {
		http.NotFound(w, r)
		return
	}
	// The URL is stable while its content can change; never let a browser keep
	// a stale picture after uploading or removing an avatar.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	path := resolveAvatarPath(account.ID, account.Username)
	if path != "" {
		w.Header().Set("Content-Type", "image/png")
		http.ServeFile(w, r, path)
		return
	}
	initial := strings.TrimSpace(account.DisplayName)
	if initial == "" {
		initial = account.Username
	}
	palette := []string{"#fb7299", "#00a1d6", "#7bd88f", "#ffd166", "#c084fc", "#60a5fa"}
	sum := 0
	for _, ch := range initial {
		sum += int(ch)
	}
	color := palette[sum%len(palette)]
	runes := []rune(initial)
	letter := strings.ToUpper(string(runes[:1]))
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96">`+
		`<rect width="96" height="96" rx="48" fill="%s"/>`+
		`<text x="48" y="62" font-family="Arial, sans-serif" font-size="42" fill="#ffffff" `+
		`text-anchor="middle">%s</text></svg>`, color, html.EscapeString(letter))
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}
