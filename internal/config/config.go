// Package config loads environment configuration and exposes project paths.
package config

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// LanguageOption maps a display name to a whisper language code ("" = auto).
type LanguageOption struct {
	Name string
	Code string
}

// Paths are absolute locations filled by Load().
var (
	BaseDir      string
	StaticDir    string
	TemplatesDir string
	VideosDir    string
	AudiosDir    string
	SubtitlesDir string
	ImagesDir    string
	UserDir      string
	CommentsDir  string
	DBPath       string
	SecretKey    string
)

const legacyDevelopmentSecret = "summavox-dev-secret-change-me"

// ModelList are the local whisper model sizes accepted by converter/transcribe.py.
var ModelList = []string{"tiny", "base", "small", "medium", "large-v1", "large-v2", "large-v3"}

// VideoLanguages offered on the upload / YouTube pages.
var VideoLanguages = []LanguageOption{
	{"Auto-Detect", ""},
	{"English", "en"},
	{"Chinese", "zh"},
	{"Malay", "ms"},
	{"Cantonese", "yue"},
	{"Japanese", "ja"},
	{"Korean", "ko"},
	{"French", "fr"},
	{"German", "de"},
	{"Spanish", "es"},
	{"Portuguese", "pt"},
	{"Russian", "ru"},
	{"Arabic", "ar"},
	{"Hindi", "hi"},
	{"Thai", "th"},
	{"Vietnamese", "vi"},
	{"Indonesian", "id"},
	{"Turkish", "tr"},
	{"Italian", "it"},
	{"Dutch", "nl"},
}

// LanguageCode returns the whisper code for a display name ("" when unknown/auto).
func LanguageCode(name string) string {
	for _, option := range VideoLanguages {
		if option.Name == name {
			return option.Code
		}
	}
	return ""
}

// ValidVideoLanguage reports whether name is one of the offered languages.
func ValidVideoLanguage(name string) bool {
	for _, option := range VideoLanguages {
		if option.Name == name {
			return true
		}
	}
	return false
}

var AllowedVideoExts = map[string]bool{
	".mp4": true, ".mov": true, ".mkv": true, ".avi": true, ".webm": true,
	".m4v": true, ".flv": true, ".wmv": true, ".ts": true, ".mpg": true,
	".mpeg": true, ".3gp": true,
}

var AllowedImageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

// Comment image upload guard rails. Comments keep the uploaded bytes as the
// original, but browsers only load a small thumbnail inline and a compressed
// high-quality preview in the viewer. Limits are enforced per file, per comment
// and across the whole multipart request so a client cannot fill memory or disk
// by sending many huge images at once.
const (
	MaxCommentImages       = 9
	MaxCommentImageBytes   = 5 << 20 // 5 MB per image
	MaxCommentImagePixels  = 24_000_000
	CommentThumbMaxSide    = 480
	CommentThumbQuality    = 74
	CommentPreviewMaxSide  = 1600
	CommentPreviewQuality  = 82
	MaxCommentRequestBytes = MaxCommentImages*MaxCommentImageBytes + 2<<20
)

// DanmakuColors are the selectable bullet-comment colors.
var DanmakuColors = []string{"#ffffff", "#fb7299", "#00a1d6", "#ffd166", "#7bd88f", "#c084fc"}

// AccentPresets are the selectable theme accent colors.
var AccentPresets = []string{"#fb7299", "#00a1d6", "#7bd88f", "#ffd166",
	"#c084fc", "#60a5fa", "#f97316", "#ef4444"}

// Load reads .env, resolves project paths and creates the data directories.
func Load() {
	loadDotEnv()
	BaseDir = findBaseDir()
	StaticDir = filepath.Join(BaseDir, "static")
	TemplatesDir = filepath.Join(BaseDir, "templates")
	VideosDir = filepath.Join(StaticDir, "videos")
	AudiosDir = filepath.Join(StaticDir, "audios")
	SubtitlesDir = filepath.Join(StaticDir, "subtitles")
	ImagesDir = filepath.Join(StaticDir, "images")
	UserDir = filepath.Join(StaticDir, "user")
	CommentsDir = filepath.Join(StaticDir, "uploads", "comments")
	DBPath = os.Getenv("DB_PATH")
	if DBPath == "" {
		DBPath = filepath.Join(BaseDir, "database.db")
	}
	SecretKey = os.Getenv("SECRET_KEY")
	if SecretKey == "" || SecretKey == legacyDevelopmentSecret {
		// Never sign sessions with a publicly known fallback. Without a
		// configured SECRET_KEY, keep a generated random key next to the app so
		// login sessions survive restarts instead of being invalidated on every
		// launch. The key file is gitignored and is not part of the database.
		key, keyPath, created, err := loadOrCreateSessionSecret(BaseDir)
		if err != nil {
			log.Fatalf("SECRET_KEY is not set and a persistent session key could not be loaded or created: %v", err)
		}
		SecretKey = key
		if created {
			log.Printf("SECRET_KEY is not set; created a persistent session key at %s (login sessions survive restarts)", keyPath)
		} else {
			log.Printf("SECRET_KEY is not set; using the persistent session key at %s (login sessions survive restarts)", keyPath)
		}
	}
	for _, dir := range []string{VideosDir, AudiosDir, SubtitlesDir, ImagesDir, UserDir, CommentsDir} {
		_ = os.MkdirAll(dir, 0o755)
	}
}

// loadOrCreateSessionSecret reads the generated signing key from dir, creating
// it with a fresh random value on first use. Keeping this on disk is what lets
// signed login sessions survive server restarts when SECRET_KEY is not set.
func loadOrCreateSessionSecret(dir string) (string, string, bool, error) {
	path := filepath.Join(dir, ".session-secret")
	if data, err := os.ReadFile(path); err == nil {
		key := strings.TrimSpace(string(data))
		if key != "" && key != legacyDevelopmentSecret {
			return key, path, false, nil
		}
	} else if !os.IsNotExist(err) {
		return "", path, false, err
	}
	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		return "", path, false, err
	}
	key := base64.RawURLEncoding.EncodeToString(keyBytes)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", path, false, err
	}
	if err := os.WriteFile(path, []byte(key+"\n"), 0o600); err != nil {
		return "", path, false, err
	}
	return key, path, true, nil
}

// findBaseDir prefers the working directory when it contains the project
// folders, otherwise falls back to the directory of the executable.
func findBaseDir() string {
	if wd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(wd, "templates")); err == nil {
			return wd
		}
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	wd, _ := os.Getwd()
	return wd
}

// loadDotEnv reads KEY=VALUE lines from .env without overriding real env vars.
func loadDotEnv() {
	path := ".env"
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if key != "" {
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, value)
			}
		}
	}
}

// LanguagesFile returns the path of the AI language list (static/languages.txt).
func LanguagesFile() string { return filepath.Join(StaticDir, "languages.txt") }

// PromptFile returns the path of a prompt text inside static/.
func PromptFile(name string) string { return filepath.Join(StaticDir, name) }
