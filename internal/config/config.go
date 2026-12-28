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

const MaxCommentImageBytes = 8 << 20 // 8 MB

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
	if SecretKey == "" || SecretKey == "summavox-dev-secret-change-me" {
		// Never sign sessions with a publicly known fallback. A random
		// per-process key is safe for local use; it simply invalidates old
		// sessions after a restart until SECRET_KEY is configured in .env.
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			log.Fatalf("SECRET_KEY is not set and a random key could not be generated: %v", err)
		}
		SecretKey = base64.RawURLEncoding.EncodeToString(key)
		log.Printf("SECRET_KEY is not set; using an ephemeral random key (sessions reset on restart)")
	}
	for _, dir := range []string{VideosDir, AudiosDir, SubtitlesDir, ImagesDir, UserDir, CommentsDir} {
		_ = os.MkdirAll(dir, 0o755)
	}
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
