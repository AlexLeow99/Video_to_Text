package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"summavox/internal/store"
)

const (
	// Text-drawing danmaku can be a large multi-line picture: a 300-character
	// single line and large pasted character art must both fit. The effect JSON
	// bound leaves room for UTF-8 CJK text and JSON escaping.
	maxAdvancedEffectBytes  = 512 << 10
	maxBASSourceBytes       = 32 << 10
	maxAdvancedContentRunes = 64000
)

type advancedKeyframe struct {
	T       float64 `json:"t"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Z       float64 `json:"z"`
	RX      float64 `json:"rx"`
	RY      float64 `json:"ry"`
	RZ      float64 `json:"rz"`
	Scale   float64 `json:"scale"`
	Opacity float64 `json:"opacity"`
	Color   string  `json:"color"`
	Ease    string  `json:"ease,omitempty"`
}

type advancedEffect struct {
	Template    string             `json:"template"`
	Content     string             `json:"content"`
	FontSize    float64            `json:"font_size"`
	FontFamily  string             `json:"font_family"`
	Bold        bool               `json:"bold"`
	TextShadow  bool               `json:"text_shadow"`
	StrokeWidth float64            `json:"stroke_width"`
	StrokeColor string             `json:"stroke_color"`
	Duration    float64            `json:"duration"`
	Easing      string             `json:"easing"`
	ZIndex      int                `json:"z_index"`
	Keyframes   []advancedKeyframe `json:"keyframes"`
}

var allowedEffectFonts = map[string]bool{
	"": true, "monospace": true, "sans-serif": true, "Arial": true, "Segoe UI": true, "Microsoft YaHei": true,
	"SimSun": true, "KaiTi": true, "Consolas": true, "Georgia": true,
}

var allowedEasings = map[string]bool{
	"linear": true, "easeIn": true, "easeOut": true, "easeInOut": true,
}

func finiteIn(value, min, max float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= min && value <= max
}

func normalizeEffectColor(color string) (string, error) {
	color = strings.ToLower(strings.TrimSpace(color))
	if !colorRe.MatchString(color) {
		return "", fmt.Errorf("invalid effect color %q", color)
	}
	return color, nil
}

// parseAdvancedEffect decodes and validates the visual studio's JSON model.
// The returned bytes are a canonical re-marshalling of the whitelisted struct.
func parseAdvancedEffect(raw []byte) (advancedEffect, []byte, error) {
	var effect advancedEffect
	if len(raw) == 0 || len(raw) > maxAdvancedEffectBytes {
		return effect, nil, fmt.Errorf("effect is empty or too large")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&effect); err != nil {
		return effect, nil, fmt.Errorf("invalid effect JSON: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return effect, nil, fmt.Errorf("invalid trailing effect data")
	}
	if effect.Template != "text" {
		return effect, nil, fmt.Errorf("effect template must be text")
	}
	// Text-drawing danmaku keep the user's own line breaks and spacing (used to
	// place each line). Only validation looks at a trimmed copy; CRLF/CR input
	// is normalized to LF so the stored content and the browser model agree.
	effect.Content = strings.ReplaceAll(strings.ReplaceAll(effect.Content, "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(effect.Content) == "" || utf8.RuneCountInString(effect.Content) > maxAdvancedContentRunes {
		return effect, nil, fmt.Errorf("effect text must be 1-%d characters", maxAdvancedContentRunes)
	}
	// The lower bound is tiny enough for a 200-character single line to fit on
	// the stage (0.1% of the width); the upper bound is unchanged.
	if !finiteIn(effect.FontSize, 0.1, 40) {
		return effect, nil, fmt.Errorf("font_size must be 0.1-40 percent")
	}
	if !allowedEffectFonts[effect.FontFamily] {
		return effect, nil, fmt.Errorf("unsupported font_family")
	}
	if !finiteIn(effect.StrokeWidth, 0, 3) {
		return effect, nil, fmt.Errorf("stroke_width must be 0-3 percent")
	}
	var err error
	if effect.StrokeColor, err = normalizeEffectColor(effect.StrokeColor); err != nil {
		return effect, nil, fmt.Errorf("invalid stroke_color")
	}
	if !finiteIn(effect.Duration, 0.2, 60) {
		return effect, nil, fmt.Errorf("duration must be 0.2-60 seconds")
	}
	if effect.Easing == "" {
		effect.Easing = "linear"
	}
	if !allowedEasings[effect.Easing] {
		return effect, nil, fmt.Errorf("unsupported easing")
	}
	if effect.ZIndex < -100 || effect.ZIndex > 100 {
		return effect, nil, fmt.Errorf("z_index must be -100..100")
	}
	if len(effect.Keyframes) < 2 || len(effect.Keyframes) > 12 {
		return effect, nil, fmt.Errorf("effect needs 2-12 keyframes")
	}
	for i := range effect.Keyframes {
		k := &effect.Keyframes[i]
		if !finiteIn(k.T, 0, effect.Duration) {
			return effect, nil, fmt.Errorf("keyframe %d time out of range", i+1)
		}
		if i == 0 && math.Abs(k.T) > 1e-6 {
			return effect, nil, fmt.Errorf("first keyframe must be at t=0")
		}
		if i > 0 && k.T <= effect.Keyframes[i-1].T {
			return effect, nil, fmt.Errorf("keyframe times must increase")
		}
		if !finiteIn(k.X, -1, 2) || !finiteIn(k.Y, -1, 2) || !finiteIn(k.Z, -2, 2) {
			return effect, nil, fmt.Errorf("keyframe %d x/y/z out of range", i+1)
		}
		if !finiteIn(k.RX, -3600, 3600) || !finiteIn(k.RY, -3600, 3600) || !finiteIn(k.RZ, -3600, 3600) {
			return effect, nil, fmt.Errorf("keyframe %d rotation out of range", i+1)
		}
		if !finiteIn(k.Scale, 0.05, 20) || !finiteIn(k.Opacity, 0, 1) {
			return effect, nil, fmt.Errorf("keyframe %d scale/opacity out of range", i+1)
		}
		if k.Color, err = normalizeEffectColor(k.Color); err != nil {
			return effect, nil, fmt.Errorf("keyframe %d color is invalid", i+1)
		}
		if k.Ease != "" && !allowedEasings[k.Ease] {
			return effect, nil, fmt.Errorf("keyframe %d ease is unsupported", i+1)
		}
	}
	if math.Abs(effect.Keyframes[len(effect.Keyframes)-1].T-effect.Duration) > 1e-3 {
		return effect, nil, fmt.Errorf("last keyframe must match duration")
	}
	canonical, err := json.Marshal(effect)
	if err != nil {
		return effect, nil, err
	}
	return effect, canonical, nil
}

var (
	basTextDefRe   = regexp.MustCompile(`\bdef\s+text\s+[A-Za-z_][A-Za-z0-9_-]*\s*\{`)
	basUnsupported = regexp.MustCompile(`\bdef\s+(path|button)\b|\bparent\s*=`)
	basDefTextRe   = regexp.MustCompile(`\bdef\s+text\b`)
	basSetRe       = regexp.MustCompile(`\bset\b`)
)

// validateBASSource performs cheap, non-executing structural validation. The
// browser uses the same no-eval rule parser for detailed diagnostics/render.
func validateBASSource(source string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", fmt.Errorf("BAS script is empty")
	}
	if len(source) > maxBASSourceBytes {
		return "", fmt.Errorf("BAS script is too large (max 32 KB)")
	}
	if !utf8.ValidString(source) || strings.ContainsRune(source, '\x00') {
		return "", fmt.Errorf("BAS script contains invalid characters")
	}
	var stack []rune
	var quote rune
	escaped, lineComment, blockComment := false, false, false
	runes := []rune(source)
	for i, r := range runes {
		if lineComment {
			if r == '\n' {
				lineComment = false
			}
			continue
		}
		if blockComment {
			if r == '*' && i+1 < len(runes) && runes[i+1] == '/' {
				blockComment = false
			}
			continue
		}
		if quote != 0 {
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == quote {
				quote = 0
			}
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if r == '/' && i+1 < len(runes) && runes[i+1] == '/' {
			lineComment = true
			continue
		}
		if r == '/' && i+1 < len(runes) && runes[i+1] == '*' {
			blockComment = true
			continue
		}
		switch r {
		case '{', '(', '[':
			stack = append(stack, r)
		case '}', ')', ']':
			if len(stack) == 0 {
				return "", fmt.Errorf("BAS script has an unmatched closing bracket")
			}
			open := stack[len(stack)-1]
			if (open == '{' && r != '}') || (open == '(' && r != ')') || (open == '[' && r != ']') {
				return "", fmt.Errorf("BAS script has mismatched brackets")
			}
			stack = stack[:len(stack)-1]
		}
	}
	if quote != 0 {
		return "", fmt.Errorf("BAS script has an unterminated string")
	}
	if blockComment || len(stack) != 0 {
		return "", fmt.Errorf("BAS script has unclosed blocks or comments")
	}
	if basUnsupported.MatchString(source) {
		return "", fmt.Errorf("only BAS text objects are supported (path/button/parent are not)")
	}
	if !basTextDefRe.MatchString(source) {
		return "", fmt.Errorf("BAS script must define at least one text object")
	}
	if len(basDefTextRe.FindAllStringIndex(source, -1)) > 24 {
		return "", fmt.Errorf("BAS script defines too many objects")
	}
	if len(basSetRe.FindAllStringIndex(source, -1)) > 160 {
		return "", fmt.Errorf("BAS script has too many set blocks")
	}
	return source, nil
}

type danmakuDTO struct {
	ID        int64           `json:"id"`
	Username  string          `json:"username"`
	Content   string          `json:"content"`
	Color     string          `json:"color"`
	Mode      string          `json:"mode"`
	Size      string          `json:"size"`
	Time      float64         `json:"time"`
	CreatedAt string          `json:"created_at"`
	Kind      string          `json:"kind"`
	Effect    json.RawMessage `json:"effect,omitempty"`
	Bas       string          `json:"bas,omitempty"`
}

func danmakuDTOFrom(d store.Danmaku) danmakuDTO {
	kind := d.Kind
	if kind == "" {
		kind = "normal"
	}
	out := danmakuDTO{
		ID: d.ID, Username: d.Username, Content: d.Content, Color: d.Color,
		Mode: d.Mode, Size: d.Size, Time: d.Time, CreatedAt: d.CreatedAt, Kind: kind,
	}
	if kind == "advanced" && json.Valid([]byte(d.Effect)) {
		out.Effect = json.RawMessage(d.Effect)
	}
	if kind == "bas" {
		out.Bas = d.Bas
	}
	return out
}

func danmakuDTOs(rows []store.Danmaku) []danmakuDTO {
	out := make([]danmakuDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, danmakuDTOFrom(row))
	}
	return out
}
