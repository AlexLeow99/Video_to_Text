package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"summavox/internal/config"
)

// migrateLegacy imports rows from the old g4f-era `database` file (SQLite
// with python-repr dicts in single text columns). Best effort, runs once.
func migrateLegacy() {
	legacyPath := filepath.Join(config.BaseDir, "database")
	if _, err := os.Stat(legacyPath); err != nil {
		return
	}
	if getMeta("legacy_migrated") != "" {
		return
	}
	old, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		return
	}
	defer old.Close()

	tables := map[string]bool{}
	if rows, err := old.Query(`SELECT name FROM sqlite_master WHERE type='table'`); err == nil {
		for rows.Next() {
			var name string
			if rows.Scan(&name) == nil {
				tables[name] = true
			}
		}
		rows.Close()
	}

	if tables["uploads"] {
		if rows, err := old.Query(`SELECT info FROM uploads`); err == nil {
			for rows.Next() {
				var info sql.NullString
				if rows.Scan(&info) != nil {
					continue
				}
				record := parsePyDict(info.String)
				filename := record["filename"]
				if filename == "" {
					continue
				}
				title := record["title"]
				if title == "" {
					title = filename
				}
				source, sourceURL := "upload", ""
				if record["web"] != "" {
					source, sourceURL = "youtube", record["web"]
				}
				duration, _ := strconv.ParseFloat(record["duration"], 64)
				u := &Upload{
					Filename: filename, Title: title, Username: record["username"],
					Date: record["date"], Model: record["model"], Language: record["language"],
					Duration: duration, Summarize: record["summarize"],
					SummaryLang: firstNonEmpty(record["summaryLang"], record["summary_language"]),
					Source:      source, SourceURL: sourceURL,
					Status: "ready", Progress: 100, Stage: "done", Published: true,
					// Imported videos predate feature switches: keep every
					// feature on, matching migrated existing rows.
					FeatureSubtitles: true, FeatureAISummary: true,
					FeatureAITags: true, FeatureAIAsk: true,
				}
				if !FilenameExists(filename) {
					_ = InsertUpload(u)
				}
			}
			rows.Close()
		}
	}

	if tables["users"] {
		if rows, err := old.Query(`SELECT info FROM users`); err == nil {
			for rows.Next() {
				var info sql.NullString
				if rows.Scan(&info) != nil {
					continue
				}
				record := parsePyDict(info.String)
				username, password := record["username"], record["password"]
				if username == "" || password == "" || UsernameExists(username) {
					continue
				}
				_ = CreateUser(username, record["email"], HashPassword(password), nowStamp())
			}
			rows.Close()
		}
	}
	setMeta("legacy_migrated", nowStamp())
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// parsePyDict extracts top-level key/value pairs from a Python dict literal
// such as {'filename': 'abc', 'duration': 12.5}. Unknown syntax is skipped.
func parsePyDict(text string) map[string]string {
	result := map[string]string{}
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return result
	}
	i, n := start+1, len(text)
	for i < n {
		i = skipPySpace(text, i)
		if i >= n || text[i] == '}' {
			break
		}
		key, next, ok := readPyString(text, i)
		if !ok {
			break
		}
		i = skipPySpace(text, next)
		if i >= n || text[i] != ':' {
			break
		}
		i = skipPySpace(text, i+1)
		if i < n && (text[i] == '\'' || text[i] == '"') {
			value, next, ok := readPyString(text, i)
			if !ok {
				break
			}
			result[key] = value
			i = next
		} else {
			j := i
			for j < n && text[j] != ',' && text[j] != '}' {
				j++
			}
			raw := strings.TrimSpace(text[i:j])
			if raw != "None" {
				result[key] = raw
			}
			i = j
		}
		for i < n && (text[i] == ',' || text[i] == ' ' || text[i] == '\n') {
			i++
		}
	}
	return result
}

func skipPySpace(text string, i int) int {
	for i < len(text) && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n' || text[i] == '\r' || text[i] == ',') {
		i++
	}
	return i
}

func readPyString(text string, i int) (string, int, bool) {
	if i >= len(text) || (text[i] != '\'' && text[i] != '"') {
		return "", i, false
	}
	quote := text[i]
	i++
	var b strings.Builder
	for i < len(text) {
		ch := text[i]
		if ch == '\\' && i+1 < len(text) {
			b.WriteByte(text[i+1])
			i += 2
			continue
		}
		if ch == quote {
			return b.String(), i + 1, true
		}
		b.WriteByte(ch)
		i++
	}
	return b.String(), i, true
}
