package web

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"summavox/internal/config"
	"summavox/internal/media"
	"summavox/internal/store"
)

var nonWordRe = regexp.MustCompile(`[^\p{L}\p{N}_-]+`)

// languagesList reads the AI language list from static/languages.txt.
func languagesList() []string {
	data, err := os.ReadFile(config.LanguagesFile())
	if err != nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

func subtitlePath(name string) string {
	return filepath.Join(config.SubtitlesDir, name+".vtt")
}

func readSubtitle(filename string) string {
	data, err := os.ReadFile(subtitlePath(filename))
	if err != nil {
		return ""
	}
	return string(data)
}

func writeSubtitle(name, content string) {
	_ = os.WriteFile(subtitlePath(name), []byte(content), 0o644)
}

// languageTargets lists translated language variants present on disk.
func languageTargets(filename string) []string {
	var targets []string
	for _, lang := range languagesList() {
		if _, err := os.Stat(subtitlePath(filename + "_" + lang)); err == nil {
			targets = append(targets, lang)
		}
	}
	return targets
}

// uniqueFilename builds a filesystem/URL safe unique name from a stem.
func uniqueFilename(stem string) string {
	base := strings.Trim(nonWordRe.ReplaceAllString(stem, "-"), "-_")
	if len(base) > 60 {
		base = base[:60]
	}
	if base == "" {
		base = "video"
	}
	candidate := base
	for counter := 2; ; counter++ {
		if store.FilenameExists(candidate) {
			candidate = base + "-" + itoa(counter)
			continue
		}
		if _, err := os.Stat(filepath.Join(config.VideosDir, candidate+".mp4")); err == nil {
			candidate = base + "-" + itoa(counter)
			continue
		}
		if _, err := os.Stat(subtitlePath(candidate)); err == nil {
			candidate = base + "-" + itoa(counter)
			continue
		}
		return candidate
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", n*2)
	}
	return hex.EncodeToString(buf)
}

// removeUploadFiles deletes every file belonging to a video.
func removeUploadFiles(filename string) {
	videoPath := filepath.Join(config.VideosDir, filename+".mp4")
	for _, path := range []string{
		videoPath,
		filepath.Join(config.ImagesDir, filename+".png"),
		filepath.Join(config.AudiosDir, filename+".wav"),
	} {
		_ = os.Remove(path)
	}
	for _, path := range media.RenditionFiles(videoPath) {
		_ = os.Remove(path)
	}
	for _, path := range customCoverFiles(filename) {
		_ = os.Remove(path)
	}
	if entries, err := os.ReadDir(config.SubtitlesDir); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if name == filename+".vtt" || strings.HasPrefix(name, filename+"_") {
				_ = os.Remove(filepath.Join(config.SubtitlesDir, name))
			}
		}
	}
}

// validImageBlob sniffs common image signatures (png/jpeg/gif/webp).
func validImageBlob(blob []byte) bool {
	if len(blob) < 12 {
		return false
	}
	switch {
	case blob[0] == 0x89 && blob[1] == 'P' && blob[2] == 'N' && blob[3] == 'G':
		return true
	case blob[0] == 0xFF && blob[1] == 0xD8 && blob[2] == 0xFF:
		return true
	case string(blob[:6]) == "GIF87a" || string(blob[:6]) == "GIF89a":
		return true
	case string(blob[:4]) == "RIFF" && string(blob[8:12]) == "WEBP":
		return true
	}
	return false
}
