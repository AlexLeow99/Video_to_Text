// Package ai wraps the DeepSeek chat completions API: summary generation,
// subtitle translation and video Q&A.
package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"summavox/internal/config"
)

// maxTranscriptChars keeps the prompt well inside DeepSeek's 64k context.
const maxTranscriptChars = 60000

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

// Summarize generates the structured summary defined in static/prompt.txt.
func Summarize(vttText, title, lang string) (string, error) {
	system := strings.TrimSpace(readPrompt("prompt.txt")) +
		"\nThe language in which you generate results must be " + lang + "."
	user := fmt.Sprintf("The video original title is '%s'. The following content is the .VTT file:\n%s",
		title, truncate(vttText))
	reply, err := Chat([]Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}, 0.7, 2048)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(reply), nil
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
