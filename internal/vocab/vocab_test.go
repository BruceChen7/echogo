package vocab

import (
	"strings"
	"testing"
)

func TestParseAndPrompts(t *testing.T) {
	v := Parse("# comment\n\nSwiftPM\nK8S -> Kubernetes\nSwfit => Swift\n错词 → 正确词\n")
	if len(v.Terms) != 1 || len(v.Mappings) != 3 || v.Mappings[1] != (Mapping{"Swfit", "Swift"}) {
		t.Fatalf("parsed = %+v", v)
	}
	if p := v.PolishPrompt(); !strings.Contains(p, "SwiftPM") || !strings.Contains(p, "K8S -> Kubernetes") {
		t.Errorf("polish prompt = %q", p)
	}
	got := v.RecognitionPrompt()
	want := "SwiftPM\nKubernetes\nSwift\n正确词"
	if got != want {
		t.Errorf("recognition prompt = %q, want %q", got, want)
	}
}

func TestRecognitionPromptLimits(t *testing.T) {
	v := Vocab{Terms: []string{"VoxtNew", "voxtnew", "Aura  Link", "MLX"}}
	if got := v.RecognitionPromptLimit(500, 8000); got != "VoxtNew\nAura Link\nMLX" {
		t.Errorf("dedupe/space = %q", got)
	}
	many := Vocab{}
	for _, w := range []string{"alpha", "beta", "gamma", "delta"} {
		many.Terms = append(many.Terms, w)
	}
	if got := many.RecognitionPromptLimit(2, 8000); got != "alpha\nbeta" {
		t.Errorf("maxTerms = %q", got)
	}
	if got := many.RecognitionPromptLimit(500, 10); got != "alpha\nbeta" {
		t.Errorf("maxChars = %q", got)
	}
}
