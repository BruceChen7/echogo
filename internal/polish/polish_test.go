package polish

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

	p := OpenAI{BaseURL: srv.URL, Model: "deepseek-v4.1-flash", APIKey: "k1", DisableThinking: true, Glossary: func(string) PromptGlossary {
		return PromptGlossary{System: "- SwiftPM"}
	}}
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
	if !strings.Contains(got.Messages[0].Content, "## 6. 词典") || !strings.Contains(got.Messages[0].Content, "SwiftPM") {
		t.Errorf("system message = %q", got.Messages[0].Content)
	}
	if !strings.Contains(got.Messages[0].Content, "### 3.5 错别字与明显误识别") {
		t.Errorf("system message should allow correcting clear Chinese typos: %q", got.Messages[0].Content)
	}
	for _, want := range []string{"口述标点", "这个方案这个方案不行", "可能被听成"} {
		if !strings.Contains(got.Messages[0].Content, want) {
			t.Errorf("system message missing %q", want)
		}
	}
	if got.Messages[1].Content != "<input>\n呃那个我用 SwiftPM 试试\n</input>" {
		t.Errorf("user message = %q", got.Messages[1].Content)
	}
}

func TestOpenAIPolishUserGlossary(t *testing.T) {
	var got chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": "整理后的文本"}}},
		})
	}))
	defer srv.Close()
	p := OpenAI{BaseURL: srv.URL, Model: "m", APIKey: "k", Glossary: func(raw string) PromptGlossary {
		return PromptGlossary{System: "术语表规则", User: "- 微信（可能被听成：微新）"}
	}}
	if _, err := p.Polish(context.Background(), "用微新发消息"); err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 {
		t.Fatalf("messages = %+v", got.Messages)
	}
	if !strings.Contains(got.Messages[0].Content, "术语表规则") {
		t.Errorf("system = %q", got.Messages[0].Content)
	}
	wantUser := "<glossary>\n- 微信（可能被听成：微新）\n</glossary>\n<input>\n用微新发消息\n</input>"
	if got.Messages[1].Content != wantUser {
		t.Errorf("user = %q, want %q", got.Messages[1].Content, wantUser)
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
