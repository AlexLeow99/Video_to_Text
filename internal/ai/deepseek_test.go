package ai

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"summavox/internal/config"
)

const sampleVTT = "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nHello <v Alice>world</v>\n\n00:00:02.000 --> 00:00:04.000\nSecond line\n"

func TestHasTranscriptRequiresTimedCueText(t *testing.T) {
	good := []string{
		sampleVTT,
		"WEBVTT\r\n\r\n00:01.000 --> 00:02.000\r\nA spoken line\r\n",
		"WEBVTT\n\n00:00:00.000 --> 00:00:01.000 align:center\n<v Bob>Hi there</v>\n",
	}
	for i, vtt := range good {
		if !HasTranscript(vtt) {
			t.Fatalf("valid transcript %d was rejected", i)
		}
	}
	bad := []string{
		"",
		"WEBVTT\n",
		"WEBVTT\n\n",
		"WEBVTT\n\nNOTE this --> is not a cue\n",
		"WEBVTT\n\n00:00:00.000 --> 00:00:02.000\n\n00:00:02.000 --> 00:00:04.000\n\n",
		"not a subtitle at all",
	}
	for i, vtt := range bad {
		if HasTranscript(vtt) {
			t.Fatalf("header/metadata-only VTT %d was accepted as transcript", i)
		}
	}
	got := transcriptText(sampleVTT)
	if !strings.Contains(got, "Hello") || !strings.Contains(got, "Second line") || strings.Contains(got, "<v") {
		t.Fatalf("unexpected cue text: %q", got)
	}
}

func TestNoTranscriptNeverCallsAIForSummaryOrTags(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	if _, err := Summarize("WEBVTT\n", "A promising title", "English"); !errors.Is(err, ErrNoTranscript) {
		t.Fatalf("Summarize without cues = %v, want ErrNoTranscript", err)
	}
	if list, err := GenerateTags("WEBVTT\n", "A promising title", "English"); !errors.Is(err, ErrNoTranscript) || list != nil {
		t.Fatalf("GenerateTags without cues = %#v, %v, want ErrNoTranscript", list, err)
	}
}

func TestSummarizeAndGenerateTagsUseTranscriptAndSimplifiedFormat(t *testing.T) {
	oldStatic := config.StaticDir
	config.StaticDir = filepath.Join("..", "..", "static")
	t.Cleanup(func() { config.StaticDir = oldStatic })
	var systems []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		system := ""
		if len(payload.Messages) > 0 {
			system = payload.Messages[0].Content
		}
		systems = append(systems, system)
		reply := "**Summary:**\nA short overview of the greeting.\n\n**- first point**\n- second point"
		if strings.Contains(system, "topical tags") {
			reply = "```json\n[\"#Greeting\", \"PumpIt\", \"greeting\"]\n```"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": reply}}},
		})
	}))
	defer srv.Close()
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	t.Setenv("DEEPSEEK_BASE_URL", srv.URL)
	t.Setenv("DEEPSEEK_MODEL", "deepseek-chat")

	summary, err := Summarize(sampleVTT, "A title that must not be used as evidence", "English")
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if strings.Contains(summary, "**") || strings.HasPrefix(strings.ToLower(summary), "summary:") {
		t.Fatalf("summary still has awkward markdown/heading: %q", summary)
	}
	if !strings.Contains(summary, "short overview") || !strings.Contains(summary, "- second point") {
		t.Fatalf("unexpected simplified summary: %q", summary)
	}
	tags, err := GenerateTags(sampleVTT, "A title", "English")
	if err != nil {
		t.Fatalf("GenerateTags: %v", err)
	}
	if len(tags) != 2 || tags[0] != "Greeting" || tags[1] != "PumpIt" {
		t.Fatalf("unexpected generated tags: %#v", tags)
	}
	if len(systems) != 2 {
		t.Fatalf("expected separate summary and tag calls, got %d", len(systems))
	}
	for _, system := range systems {
		if !strings.Contains(system, "transcript") {
			t.Fatalf("system prompt is not transcript-grounded: %q", system)
		}
	}
}
