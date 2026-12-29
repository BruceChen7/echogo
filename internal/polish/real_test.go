package polish

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRealOpenCodePolish(t *testing.T) {
	if os.Getenv("ECHOGO_REAL_POLISH") != "1" {
		t.Skip("set ECHOGO_REAL_POLISH=1")
	}
	key := os.Getenv("OPENCODE_API_KEY")
	if key == "" {
		t.Skip("no OPENCODE_API_KEY")
	}
	p := OpenAI{BaseURL: "https://opencode.ai/inference/go/openai/v1", Model: "deepseek-v4.1-flash", APIKey: key, DisableThinking: true, Glossary: func(string) PromptGlossary { return PromptGlossary{System: "- SwiftPM"} }}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := p.Polish(ctx, "呃那个今天天气不错，我们试一下 SwiftPM")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("polished: %q", out)
	if out == "" {
		t.Fatal("empty")
	}
}
