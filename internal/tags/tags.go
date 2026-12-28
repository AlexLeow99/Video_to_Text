// Package tags normalizes user-editable video tags and parses AI tag output.
package tags

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxCount  = 20
	MaxLength = 32
)

func normalizeOne(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimLeft(s, "#＃")
	s = strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Trim(s, " ,，;；、")
	if utf8.RuneCountInString(s) > MaxLength {
		s = strings.TrimSpace(string([]rune(s)[:MaxLength]))
	}
	return s
}

func splitCandidates(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '，' || r == ';' || r == '；' || r == '、'
	})
}

// NormalizeList trims leading #, collapses whitespace, removes duplicates
// case-insensitively and caps the count/length so stored tags stay tidy.
func NormalizeList(items []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, item := range items {
		for _, part := range splitCandidates(item) {
			tag := normalizeOne(part)
			if tag == "" {
				continue
			}
			key := strings.ToLower(tag)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, tag)
			if len(out) >= MaxCount {
				return out
			}
		}
	}
	return out
}

// Encode stores the normalized list as a JSON array (empty -> "[]").
func Encode(items []string) string {
	b, err := json.Marshal(NormalizeList(items))
	if err != nil {
		return "[]"
	}
	return string(b)
}

// ParseStored accepts the JSON array written by Encode and also tolerates a
// legacy comma/newline-separated value.
func ParseStored(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var arr []string
	if err := json.Unmarshal([]byte(raw), &arr); err == nil {
		return NormalizeList(arr)
	}
	return NormalizeList(splitCandidates(raw))
}

// ParseAI extracts tags from the model reply. It prefers a JSON array but
// falls back to one-tag-per-line parsing (stripping common bullets/quotes).
func ParseAI(text string) []string {
	s := strings.TrimSpace(text)
	if strings.HasPrefix(s, "```") {
		lines := strings.Split(s, "\n")
		if len(lines) > 0 {
			lines = lines[1:]
		}
		if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			lines = lines[:len(lines)-1]
		}
		s = strings.TrimSpace(strings.Join(lines, "\n"))
	}
	start, end := strings.Index(s, "["), strings.LastIndex(s, "]")
	if start >= 0 && end > start {
		var arr []string
		if err := json.Unmarshal([]byte(s[start:end+1]), &arr); err == nil {
			return NormalizeList(arr)
		}
	}
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "-*• ")
		line = strings.Trim(line, "\"'`")
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}
	return NormalizeList(cleaned)
}
