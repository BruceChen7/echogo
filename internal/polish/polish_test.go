package polish

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"echogo/internal/vocab"
)

func TestOpenAIPolishSendsPromptAndParsesReply(t *testing.T) {
	var got struct {
		Model    string        `json:"model"`
		Messages []chatMessage `json:"messages"`
		Thinking *struct {
			Type string `json:"type"`
		} `json:"thinking"`
	}
	auth := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": "```\n整理后的文本。\n```"}}},
		})
	}))
	defer srv.Close()

	p := OpenAI{BaseURL: srv.URL, Model: "deepseek-v4.1-flash", APIKey: "k1", DisableThinking: true, Vocab: vocab.Vocab{Terms: []string{"SwiftPM"}}}
	text, err := p.Polish(context.Background(), "呃那个我用 SwiftPM 试试")
	if err != nil {
		t.Fatal(err)
	}
	if text != "整理后的文本。" {
		t.Errorf("text = %q", text)
	}
	if auth != "Bearer k1" {
		t.Errorf("auth = %q", auth)
	}
	if got.Model != "deepseek-v4.1-flash" || len(got.Messages) != 2 {
		t.Fatalf("request = %+v", got)
	}
	if got.Thinking == nil || got.Thinking.Type != "disabled" {
		t.Errorf("thinking = %+v, want disabled", got.Thinking)
	}
	if !strings.Contains(got.Messages[0].Content, "SwiftPM") || !strings.Contains(got.Messages[1].Content, "<transcript>") {
		t.Errorf("messages = %+v", got.Messages)
	}
}

func TestOpenAIPolishErrors(t *testing.T) {
	if _, err := (OpenAI{}).Polish(context.Background(), "x"); !errors.Is(err, ErrMissingKey) {
		t.Fatalf("err = %v, want ErrMissingKey", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := OpenAI{BaseURL: srv.URL, Model: "m", APIKey: "k"}.Polish(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
}

func TestOpencodeHost(t *testing.T) {
	if !opencodeHost("https://opencode.ai/inference/go/openai/v1/chat/completions") {
		t.Error("opencode.ai should be detected")
	}
	if opencodeHost("https://api.deepseek.com/chat/completions") {
		t.Error("deepseek should not be treated as opencode")
	}
	if id := newSessionID(); len(id) != 32 {
		t.Errorf("session id = %q", id)
	}
}
