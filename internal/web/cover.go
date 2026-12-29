package web

import (
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"summavox/internal/config"
	"summavox/internal/store"
)

const maxCoverBytes = 8 << 20 // 8 MB, same ceiling as comment images

var coverFilenameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,199}$`)

// safeCoverFilename limits cover paths to the simple names generated for
// uploads, so a request cannot escape the images directory.
func safeCoverFilename(name string) bool {
	return name != "" && filepath.Base(name) == name &&
		!strings.Contains(name, "..") && coverFilenameRe.MatchString(name)
}

// coverImageExt sniffs the image format from its bytes and returns the
// extension used for the stored cover. Unknown data is rejected.
func coverImageExt(blob []byte) string {
	if len(blob) < 12 {
		return ""
	}
	switch {
	case blob[0] == 0x89 && blob[1] == 'P' && blob[2] == 'N' && blob[3] == 'G':
		return ".png"
	case blob[0] == 0xFF && blob[1] == 0xD8 && blob[2] == 0xFF:
		return ".jpg"
	case string(blob[:6]) == "GIF87a" || string(blob[:6]) == "GIF89a":
		return ".gif"
	case string(blob[:4]) == "RIFF" && string(blob[8:12]) == "WEBP":
		return ".webp"
	}
	return ""
}

func customCoverFiles(filename string) []string {
	if !safeCoverFilename(filename) {
		return nil
	}
	matches, _ := filepath.Glob(filepath.Join(config.ImagesDir, filename+"-cover.*"))
	return matches
}

// hasCustomCover reports whether the upload has a user-uploaded cover. When
// false every surface falls back to the pipeline's auto-generated thumbnail.
func hasCustomCover(filename string) bool {
	return len(customCoverFiles(filename)) > 0
}

func removeCustomCover(filename string) {
	for _, path := range customCoverFiles(filename) {
		_ = os.Remove(path)
	}
}

// saveCustomCover atomically replaces any previous custom cover while leaving
// the auto-generated {filename}.png default untouched for "use default".
func saveCustomCover(filename, ext string, blob []byte) error {
	removeCustomCover(filename)
	tmp, err := os.CreateTemp(config.ImagesDir, filename+"-cover-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(blob); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	dest := filepath.Join(config.ImagesDir, filename+"-cover"+ext)
	if err := os.Rename(tmpName, dest); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// handleCover serves the custom cover when present, otherwise the default
// auto-generated thumbnail. no-store keeps a newly saved cover immediately
// visible without a cache-busting query string.
func (s *server) handleCover(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if !safeCoverFilename(filename) {
		http.NotFound(w, r)
		return
	}
	target := ""
	if files := customCoverFiles(filename); len(files) > 0 {
		target = files[0]
	} else {
		target = filepath.Join(config.ImagesDir, filename+".png")
	}
	if info, err := os.Stat(target); err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, target)
}

func (s *server) handleCoverUpload(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil && err != http.ErrNotMultipart {
		http.Error(w, T(r, "cover.invalid"), http.StatusBadRequest)
		return
	}
	filename := strings.TrimSpace(r.FormValue("filename"))
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	fail := func(key string) {
		renderVideoInfoPage(w, r, record, readSubtitle(filename),
			[][2]string{{"error", T(r, key)}})
	}
	file, header, err := r.FormFile("cover")
	if err != nil || header == nil || header.Filename == "" {
		fail("cover.empty")
		return
	}
	defer file.Close()
	blob, err := io.ReadAll(io.LimitReader(file, maxCoverBytes+1))
	if err != nil {
		fail("cover.save_failed")
		return
	}
	if len(blob) == 0 {
		fail("cover.empty")
		return
	}
	if len(blob) > maxCoverBytes {
		fail("cover.too_large")
		return
	}
	ext := coverImageExt(blob)
	if ext == "" {
		fail("cover.invalid")
		return
	}
	if err := saveCustomCover(filename, ext, blob); err != nil {
		log.Printf("save cover %s: %v", filename, err)
		fail("cover.save_failed")
		return
	}
	reloaded, _ := store.UploadByFilename(filename)
	renderVideoInfoPage(w, r, reloaded, readSubtitle(filename),
		[][2]string{{"message", T(r, "flash.cover_saved")}})
}

func (s *server) handleCoverDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	filename := strings.TrimSpace(r.FormValue("filename"))
	record, owned := ownedUpload(w, r, user, filename)
	if !owned {
		return
	}
	removeCustomCover(filename)
	renderVideoInfoPage(w, r, record, readSubtitle(filename),
		[][2]string{{"message", T(r, "flash.cover_reset")}})
}
