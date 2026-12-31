package web

import (
	"encoding/json"
	"strings"
	"testing"

	"summavox/internal/store"
)

func validAdvancedEffectJSON() []byte {
	effect := map[string]any{
		"template": "text", "content": "Hello 高级弹幕", "font_size": 5.0,
		"font_family": "sans-serif", "bold": true, "text_shadow": true,
		"stroke_width": 0.1, "stroke_color": "#001122", "duration": 4.0,
		"easing": "easeInOut", "z_index": 2,
		"keyframes": []map[string]any{
			{"t": 0.0, "x": 0.1, "y": 0.5, "z": 0.0, "rx": 0.0, "ry": 0.0, "rz": 0.0, "scale": 1.0, "opacity": 0.0, "color": "#FFFFFF"},
			{"t": 1.5, "x": 0.5, "y": 0.25, "z": 0.3, "rx": 10.0, "ry": 20.0, "rz": 30.0, "scale": 1.4, "opacity": 1.0, "color": "#ffaa00"},
			{"t": 4.0, "x": 0.9, "y": 0.5, "z": 0.0, "rx": 0.0, "ry": 0.0, "rz": 0.0, "scale": 1.0, "opacity": 1.0, "color": "#00a1d6"},
		},
	}
	raw, _ := json.Marshal(effect)
	return raw
}

func TestParseAdvancedEffectAcceptsNormalizedKeyframes(t *testing.T) {
	raw := validAdvancedEffectJSON()
	effect, canonical, err := parseAdvancedEffect(raw)
	if err != nil {
		t.Fatalf("valid effect rejected: %v", err)
	}
	if effect.Content != "Hello 高级弹幕" || len(effect.Keyframes) != 3 || effect.Duration != 4 {
		t.Fatalf("unexpected parsed effect: %+v", effect)
	}
	if !json.Valid(canonical) || strings.Contains(string(canonical), `"anchor`) {
		t.Fatalf("canonical output should be plain whitelisted JSON: %s", canonical)
	}
	var again advancedEffect
	if err := json.Unmarshal(canonical, &again); err != nil || len(again.Keyframes) != 3 {
		t.Fatalf("canonical JSON cannot be decoded: %v", err)
	}
}

func advancedEffectWithContent(t *testing.T, content string) []byte {
	t.Helper()
	var effect map[string]any
	if err := json.Unmarshal(validAdvancedEffectJSON(), &effect); err != nil {
		t.Fatalf("decode base effect: %v", err)
	}
	effect["content"] = content
	raw, err := json.Marshal(effect)
	if err != nil {
		t.Fatalf("encode effect: %v", err)
	}
	return raw
}

func TestParseAdvancedEffectPreservesTextDrawingWhitespace(t *testing.T) {
	drawing := "  /\\\n /  \\\n/    \\\n"
	effect, canonical, err := parseAdvancedEffect(advancedEffectWithContent(t, drawing))
	if err != nil {
		t.Fatalf("multiline text drawing rejected: %v", err)
	}
	if effect.Content != drawing {
		t.Fatalf("content = %q, want %q", effect.Content, drawing)
	}
	var again advancedEffect
	if err := json.Unmarshal(canonical, &again); err != nil || again.Content != drawing {
		t.Fatalf("canonical content = %q (err %v), want %q", again.Content, err, drawing)
	}
	crlf, _, err := parseAdvancedEffect(advancedEffectWithContent(t, "A\r\nB\rC"))
	if err != nil {
		t.Fatalf("CRLF text drawing rejected: %v", err)
	}
	if crlf.Content != "A\nB\nC" {
		t.Fatalf("normalized content = %q, want LF line breaks", crlf.Content)
	}
}

func TestParseAdvancedEffectRejectsBlankOrOversizedText(t *testing.T) {
	for _, content := range []string{" ", "\n", " \n\t "} {
		if _, _, err := parseAdvancedEffect(advancedEffectWithContent(t, content)); err == nil {
			t.Errorf("whitespace-only content %q: expected rejection", content)
		}
	}
	if _, _, err := parseAdvancedEffect(advancedEffectWithContent(t, strings.Repeat("\n", maxAdvancedContentRunes-1)+"x")); err != nil {
		t.Errorf("the full %d-rune cap including line breaks should be accepted: %v", maxAdvancedContentRunes, err)
	}
	if _, _, err := parseAdvancedEffect(advancedEffectWithContent(t, strings.Repeat("\n", maxAdvancedContentRunes)+"x")); err == nil {
		t.Errorf("%d runes including line breaks should be rejected", maxAdvancedContentRunes+1)
	}
}

func TestParseAdvancedEffectAcceptsTinyFontForLongSingleLine(t *testing.T) {
	var base map[string]any
	if err := json.Unmarshal(advancedEffectWithContent(t, strings.Repeat("字", 300)), &base); err != nil {
		t.Fatalf("decode effect: %v", err)
	}
	base["font_size"] = 0.4
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatalf("encode effect: %v", err)
	}
	effect, _, err := parseAdvancedEffect(raw)
	if err != nil {
		t.Fatalf("300-char single line at 0.4%% rejected: %v", err)
	}
	if effect.FontSize != 0.4 || len([]rune(effect.Content)) != 300 {
		t.Fatalf("font_size=%v runes=%d, want 0.4 and 300", effect.FontSize, len([]rune(effect.Content)))
	}
}

func TestParseAdvancedEffectAcceptsLargeTextDrawing(t *testing.T) {
	var drawing strings.Builder
	for i := 0; i < 80; i++ {
		if i > 0 {
			drawing.WriteByte('\n')
		}
		for j := 0; j < 100; j++ {
			drawing.WriteString(" " + string(rune('0'+i%10)))
		}
	}
	art := drawing.String()
	if len([]rune(art)) <= 16000 {
		t.Fatalf("test drawing is too small: %d runes", len([]rune(art)))
	}
	effect, canonical, err := parseAdvancedEffect(advancedEffectWithContent(t, art))
	if err != nil {
		t.Fatalf("large multi-line text drawing rejected: %v", err)
	}
	if effect.Content != art {
		t.Fatalf("large drawing content was altered: %d runes stored, want %d", len([]rune(effect.Content)), len([]rune(art)))
	}
	var again advancedEffect
	if err := json.Unmarshal(canonical, &again); err != nil || again.Content != art {
		t.Fatalf("canonical JSON lost the large drawing (err %v)", err)
	}
	if _, _, err := parseAdvancedEffect(advancedEffectWithContent(t, strings.Repeat("\n", maxAdvancedContentRunes-1)+"x")); err != nil {
		t.Fatalf("content at the %d-rune cap rejected: %v", maxAdvancedContentRunes, err)
	}
}

func TestParseAdvancedEffectAcceptsMonospaceDrawingFont(t *testing.T) {
	raw := strings.Replace(string(validAdvancedEffectJSON()), `"sans-serif"`, `"monospace"`, 1)
	effect, _, err := parseAdvancedEffect([]byte(raw))
	if err != nil {
		t.Fatalf("monospace drawing font rejected: %v", err)
	}
	if effect.FontFamily != "monospace" {
		t.Fatalf("font_family = %q, want monospace", effect.FontFamily)
	}
	// Explicit proportional fonts stay accepted for non-drawing advanced text.
	proportional := strings.Replace(string(validAdvancedEffectJSON()), `"sans-serif"`, `"Segoe UI"`, 1)
	if effect, _, err = parseAdvancedEffect([]byte(proportional)); err != nil || effect.FontFamily != "Segoe UI" {
		t.Fatalf("explicit Segoe UI font rejected or altered: %v (%q)", err, effect.FontFamily)
	}
}

func TestParseAdvancedEffectRejectsUnsafeOrInvalidInput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"bad json", "{"},
		{"wrong template", `{"template":"html","content":"x","font_size":5,"font_family":"sans-serif","stroke_color":"#000000","duration":4,"easing":"linear","keyframes":[{"t":0,"x":0,"y":0,"z":0,"rx":0,"ry":0,"rz":0,"scale":1,"opacity":1,"color":"#ffffff"},{"t":4,"x":1,"y":1,"z":0,"rx":0,"ry":0,"rz":0,"scale":1,"opacity":1,"color":"#ffffff"}]}`},
		{"unknown top field", strings.Replace(string(validAdvancedEffectJSON()), `"template":`, `"eval":true,"template":`, 1)},
		{"no keyframes", `{"template":"text","content":"x","font_size":5,"font_family":"sans-serif","stroke_color":"#000000","duration":4,"easing":"linear","keyframes":[]}`},
		{"first not zero", strings.Replace(string(validAdvancedEffectJSON()), `"t":0,`, `"t":1,`, 1)},
		{"last not duration", strings.Replace(string(validAdvancedEffectJSON()), `"t":4,`, `"t":3,`, 1)},
		{"duplicate time", strings.Replace(string(validAdvancedEffectJSON()), `"t":1.5,`, `"t":0,`, 1)},
		{"bad color", strings.Replace(string(validAdvancedEffectJSON()), `"#FFFFFF"`, `"red"`, 1)},
		{"x out of range", strings.Replace(string(validAdvancedEffectJSON()), `"x":0.1`, `"x":99`, 1)},
		{"short duration", strings.Replace(string(validAdvancedEffectJSON()), `"duration":4`, `"duration":0.1`, 1)},
		{"unknown easing", strings.Replace(string(validAdvancedEffectJSON()), `"easeInOut"`, `"bounce"`, 1)},
		{"unknown font", strings.Replace(string(validAdvancedEffectJSON()), `"sans-serif"`, `"url(evil)"`, 1)},
		{"missing content", strings.Replace(string(validAdvancedEffectJSON()), `"Hello 高级弹幕"`, `""`, 1)},
		{"font size below minimum", strings.Replace(string(validAdvancedEffectJSON()), `"font_size":5`, `"font_size":0.05`, 1)},
	}
	for _, tc := range cases {
		if _, _, err := parseAdvancedEffect([]byte(tc.raw)); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func TestValidateBASSourceAcceptsTextScriptsAndRejectsUnsupportedCode(t *testing.T) {
	valid := `
// a safe text-only BAS example
def text title {
    content = "BAS 弹幕 <b>文字</b>"
    fontSize = 6%
    x = 10%
    y = 50%
    anchorX = 0.5
    anchorY = 0.5
    color = 0x80D8FF
    bold = 1
}
set title {
    x = 90%
    rotateZ = 360
    scale = 1.4
    alpha = 0.7
} 6s
then set title {
    y = 20%
} 1s, "easeInOut"
`
	if _, err := validateBASSource(valid); err != nil {
		t.Fatalf("valid BAS rejected: %v", err)
	}
	bad := map[string]string{
		"empty":              "  ",
		"no text def":        `set x { x = 1% } 2s`,
		"unclosed brace":     `def text x { content = "x"`,
		"unterminated":       `def text x { content = "x }`,
		"path unsupported":   `def path p { d = "M0 0 L 10 10" }`,
		"button unsupported": `def button b { text = "x" }`,
		"parent unsupported": `def text x { parent = "stage" }`,
		"null byte":          "def text x { content = \"x\" }\x00",
		"unbalanced paren":   `def text x { content = "x" } set x { x = calc(1 } 1s`,
	}
	for name, source := range bad {
		if _, err := validateBASSource(source); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
	if _, err := validateBASSource("def text x { content = \"" + strings.Repeat("a", maxBASSourceBytes) + "\" }"); err == nil {
		t.Error("oversized BAS should be rejected")
	}
}

func TestCanDeleteDanmakuPermissions(t *testing.T) {
	record := &store.Upload{Username: "creator"}
	aliceItem := &store.Danmaku{Username: "alice"}
	anonymousItem := &store.Danmaku{Username: ""}
	cases := []struct {
		name   string
		viewer string
		record *store.Upload
		item   *store.Danmaku
		want   bool
	}{
		{"video owner can delete anyone", "creator", record, aliceItem, true},
		{"author can delete own", "alice", record, aliceItem, true},
		{"other user cannot delete", "bob", record, aliceItem, false},
		{"guest cannot delete", "", record, aliceItem, false},
		{"legacy anonymous only owner", "alice", record, anonymousItem, false},
		{"owner can delete anonymous", "creator", record, anonymousItem, true},
		{"nil record", "alice", nil, aliceItem, false},
		{"nil item", "alice", record, nil, false},
	}
	for _, tc := range cases {
		if got := canDeleteDanmaku(tc.viewer, tc.record, tc.item); got != tc.want {
			t.Errorf("%s: canDeleteDanmaku(%q) = %v, want %v", tc.name, tc.viewer, got, tc.want)
		}
	}
}
