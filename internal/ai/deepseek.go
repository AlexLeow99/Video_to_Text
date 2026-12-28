// Package ai wraps the DeepSeek chat completions API: summary generation,
// subtitle translation and video Q&A.
package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"summavox/internal/config"
	"summavox/internal/tags"
)

// maxTranscriptChars keeps the prompt well inside DeepSeek's 64k context.
const maxTranscriptChars = 60000

// ErrNoTranscript means the supplied VTT has no timed subtitle text. Summary
// and tag generation must not fall back to guessing from the title in that case.
var ErrNoTranscript = errors.New("no subtitle transcript with timed cues")

var (
	cueTimingRe = regexp.MustCompile(`^\s*(?:\d{1,2}:)?\d{1,2}:\d{2}[.,]\d{3}\s*-->\s*(?:\d{1,2}:)?\d{1,2}:\d{2}[.,]\d{3}`)
	cueMarkupRe = regexp.MustCompile(`<[^>]*>`)
)

// transcriptText extracts the spoken/text payload of timed WebVTT cues. Header
// only, NOTE/STYLE blocks and timestamp-only files produce an empty string.
func transcriptText(vttText string) string {
	text := strings.ReplaceAll(vttText, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	inCue := false
	var out []string
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "NOTE") {
			inCue = false
			continue
		}
		if cueTimingRe.MatchString(trimmed) {
			inCue = true
			continue
		}
		if !inCue {
			continue
		}
		if trimmed == "" {
			inCue = false
			continue
		}
		plain := strings.TrimSpace(html.UnescapeString(cueMarkupRe.ReplaceAllString(trimmed, " ")))
		if plain != "" {
			out = append(out, plain)
		}
	}
	return strings.Join(out, "\n")
}

// HasTranscript reports whether a WebVTT document contains at least one cue
// with actual text. AI summary/tags are skipped when this is false.
func HasTranscript(vttText string) bool {
	return strings.TrimSpace(transcriptText(vttText)) != ""
}

// Message is one chat message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

var httpClient = &http.Client{Timeout: 300 * time.Second}

// Chat calls the DeepSeek chat completions endpoint and returns the reply text.
func Chat(messages []Message, temperature float64, maxTokens int) (string, error) {
	apiKey := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
	if apiKey == "" {
		return "", errors.New("DeepSeek API key is not configured. Set DEEPSEEK_API_KEY in your environment or in a .env file.")
	}
	baseURL := strings.TrimRight(os.Getenv("DEEPSEEK_BASE_URL"), "/")
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	model := os.Getenv("DEEPSEEK_MODEL")
	if model == "" {
		model = "deepseek-chat"
	}
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": temperature,
		"max_tokens":  maxTokens,
		"stream":      false,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	request, err := http.NewRequest(http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := httpClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("could not reach the DeepSeek API: %w", err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 {
		detail := extractErrorDetail(raw)
		return "", fmt.Errorf("DeepSeek API error (%d): %s", response.StatusCode, detail)
	}
	var decoded struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil || len(decoded.Choices) == 0 {
		return "", errors.New("unexpected response from the DeepSeek API")
	}
	return decoded.Choices[0].Message.Content, nil
}

func extractErrorDetail(raw []byte) string {
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &body) == nil && body.Error.Message != "" {
		return body.Error.Message
	}
	text := string(raw)
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

func readPrompt(name string) string {
	data, err := os.ReadFile(config.PromptFile(name))
	if err != nil {
		return ""
	}
	return string(data)
}

func truncate(text string) string {
	if len(text) > maxTranscriptChars {
		return text[:maxTranscriptChars]
	}
	return text
}

// Summarize writes a short transcript-grounded summary and key points. It
// refuses title-only generation when the VTT has no usable cues.
func Summarize(vttText, title, lang string) (string, error) {
	if !HasTranscript(vttText) {
		return "", ErrNoTranscript
	}
	system := strings.TrimSpace(readPrompt("prompt.txt")) +
		"\nWrite the entire output in " + lang + "."
	user := fmt.Sprintf("Video title (context only — never invent content from it): %s\n\nWebVTT transcript:\n%s",
		title, truncate(vttText))
	reply, err := Chat([]Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}, 0.4, 700)
	if err != nil {
		return "", err
	}
	return cleanSummary(reply), nil
}

// GenerateTags produces 5-8 transcript-grounded tags, separate from the
// summary. It also refuses title-only guessing when no VTT cues exist.
func GenerateTags(vttText, title, lang string) ([]string, error) {
	if !HasTranscript(vttText) {
		return nil, ErrNoTranscript
	}
	system := strings.TrimSpace(readPrompt("tagPrompt.txt"))
	if system == "" {
		system = "Create 5-8 concise topical tags from the transcript only, without '#' symbols, as a JSON array of strings."
	}
	system += "\nWrite the tags in " + lang + "."
	user := fmt.Sprintf("Video title (context only): %s\n\nWebVTT transcript:\n%s",
		title, truncate(vttText))
	reply, err := Chat([]Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}, 0.3, 300)
	if err != nil {
		return nil, err
	}
	list := tags.ParseAI(reply)
	if len(list) == 0 {
		return nil, errors.New("DeepSeek returned no usable tags")
	}
	return list, nil
}

func cleanSummary(reply string) string {
	text := strings.ReplaceAll(stripCodeFences(reply), "\r\n", "\n")
	text = strings.ReplaceAll(text, "**", "")
	text = strings.ReplaceAll(text, "__", "")
	text = strings.TrimSpace(text)
	lines := strings.Split(text, "\n")
	if len(lines) > 0 {
		head := strings.ToLower(strings.TrimSpace(lines[0]))
		if head == "summary:" || head == "summary" {
			text = strings.Join(lines[1:], "\n")
		}
	}
	return strings.TrimSpace(text)
}

// TranslateVTT translates a WebVTT file preserving timestamps and formatting.
func TranslateVTT(vttText, targetLang string) (string, error) {
	prompt := strings.TrimSpace(readPrompt("subtitlePrompt.txt"))
	if prompt == "" {
		prompt = "Your task is to translate .VTT files and completely preserve the format."
	}
	system := prompt + " Target language: " + targetLang + "."
	user := fmt.Sprintf("Translate the following .VTT file into %s. "+
		"Preserve timestamps and the exact WebVTT format. "+
		"Output only the translated file text, without any explanation or markdown fences.\n\n%s",
		targetLang, truncate(vttText))
	reply, err := Chat([]Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}, 0.2, 4096)
	if err != nil {
		return "", err
	}
	return stripCodeFences(reply), nil
}

// Ask answers a question about the video using its transcript as context.
func Ask(vttText, question string) (string, error) {
	system := "You are a helpful assistant answering questions about a video, based on " +
		"its subtitle transcript. Answer in English. If the transcript does not " +
		"contain the answer, say so honestly instead of guessing."
	user := fmt.Sprintf("Transcript (.VTT):\n%s\n\nQuestion: %s", truncate(vttText), question)
	reply, err := Chat([]Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}, 0.7, 1024)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(reply), nil
}

func stripCodeFences(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > 0 && strings.HasPrefix(lines[0], "```") {
		lines = lines[1:]
	}
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
