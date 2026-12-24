package vocab

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

type Mapping struct {
	Wrong, Right string
}

type Vocab struct {
	Terms    []string
	Mappings []Mapping
}

func Load(path string) Vocab {
	if strings.TrimSpace(path) == "" {
		return Vocab{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Vocab{}
	}
	return Parse(string(data))
}

func Parse(text string) Vocab {
	var v Vocab
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		matched := false
		for _, sep := range []string{"->", "=>", "→"} {
			if i := strings.Index(line, sep); i >= 0 {
				wrong := strings.TrimSpace(line[:i])
				right := strings.TrimSpace(line[i+len(sep):])
				if wrong != "" && right != "" {
					v.Mappings = append(v.Mappings, Mapping{Wrong: wrong, Right: right})
				}
				matched = true
				break
			}
		}
		if !matched {
			v.Terms = append(v.Terms, line)
		}
	}
	return v
}

func (v Vocab) PolishPrompt() string {
	var lines []string
	if len(v.Terms) > 0 {
		lines = append(lines, "专词："+strings.Join(v.Terms, "、"))
	}
	for _, m := range v.Mappings {
		lines = append(lines, fmt.Sprintf("纠错：%s -> %s", m.Wrong, m.Right))
	}
	return strings.Join(lines, "\n")
}

// RecognitionPrompt is the context bias sent to the Qwen3-ASR server:
// clean terms and each mapping's correct form, one per line, capped like Voxt's tuning.
func (v Vocab) RecognitionPrompt() string {
	return v.RecognitionPromptLimit(500, 8000)
}

func (v Vocab) RecognitionPromptLimit(maxTerms, maxChars int) string {
	items := append([]string{}, v.Terms...)
	for _, m := range v.Mappings {
		items = append(items, m.Right)
	}
	var terms []string
	seen := map[string]bool{}
	chars := 0
	for _, item := range items {
		item = strings.Join(strings.Fields(item), " ")
		key := strings.ToLower(item)
		if item == "" || seen[key] {
			continue
		}
		next := chars + utf8.RuneCountInString(item)
		if len(terms) > 0 {
			next++
		}
		if len(terms) > 0 && next > maxChars {
			break
		}
		seen[key] = true
		terms = append(terms, item)
		chars = next
		if len(terms) >= maxTerms || chars >= maxChars {
			break
		}
	}
	return strings.Join(terms, "\n")
}
