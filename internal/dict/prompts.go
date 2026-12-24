package dict

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func sortedEnabledEntries(f File, groupID string) []Entry {
	var out []Entry
	for _, e := range f.Entries {
		if e.GroupID == groupID && e.Enabled {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int {
		return b.Weight - a.Weight
	})
	return out
}

func RecognitionHint(f File, groupID string) string {
	entries := sortedEnabledEntries(f, groupID)
	seen := map[string]bool{}
	var terms []string
	chars := 0
	for _, e := range entries {
		t := CleanTerm(e.Term)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		next := chars + utf8.RuneCountInString(t)
		if len(terms) > 0 {
			next++
		}
		if len(terms) >= MaxEntries || (len(terms) > 0 && next > MaxHintChars) {
			break
		}
		seen[key] = true
		terms = append(terms, t)
		chars = next
	}
	return strings.Join(terms, "\n")
}

func PolishPrompt(f File, groupID string) string {
	entries := sortedEnabledEntries(f, groupID)
	seenTerm := map[string]bool{}
	var terms []string
	var corrections []string
	var contexts []string
	for _, e := range entries {
		term := CleanTerm(e.Term)
		if term == "" {
			continue
		}
		if key := strings.ToLower(term); !seenTerm[key] {
			seenTerm[key] = true
			terms = append(terms, term)
		}
		for _, a := range e.Aliases {
			a = CleanTerm(a)
			if a != "" {
				corrections = append(corrections, a+" -> "+term)
			}
		}
		if c := CleanContext(e.Context); c != "" {
			contexts = append(contexts, term+"："+c)
		}
	}
	var lines []string
	if len(terms) > 0 {
		lines = append(lines, "专词："+strings.Join(terms, "、"))
	}
	if len(corrections) > 0 {
		lines = append(lines, "纠错："+strings.Join(corrections, "；"))
	}
	if len(contexts) > 0 {
		lines = append(lines, "上下文："+strings.Join(contexts, "；"))
	}
	return strings.Join(lines, "\n")
}

type replacePattern struct {
	words []string
	term  string
	size  int
	latin bool
	keep  bool
}

func isASCIIWordRune(r rune) bool {
	return r < utf8.RuneSelf && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
}

func buildPatterns(f File, groupID string) []replacePattern {
	entries := sortedEnabledEntries(f, groupID)
	var patterns []replacePattern
	add := func(text, term string, keep bool) {
		words := strings.Fields(text)
		if len(words) == 0 {
			return
		}
		latin := true
		for _, w := range words {
			for _, r := range w {
				if !isASCIIWordRune(r) {
					latin = false
					break
				}
			}
			if !latin {
				break
			}
		}
		size := 0
		for _, w := range words {
			size += utf8.RuneCountInString(w)
		}
		patterns = append(patterns, replacePattern{words: words, term: term, size: size, latin: latin, keep: keep})
	}
	for _, e := range entries {
		if term := CleanTerm(e.Term); term != "" {
			add(term, term, true)
		}
	}
	for _, e := range entries {
		term := CleanTerm(e.Term)
		for _, a := range e.Aliases {
			a = CleanTerm(a)
			if a == "" || strings.EqualFold(a, term) {
				continue
			}
			add(a, term, false)
		}
	}
	slices.SortStableFunc(patterns, func(a, b replacePattern) int {
		return b.size - a.size
	})
	return patterns
}

func foldRune(r rune) rune { return unicode.ToLower(r) }

func matchWordAt(text []rune, pos int, word []rune) int {
	if pos+len(word) > len(text) {
		return 0
	}
	for i, r := range word {
		if foldRune(text[pos+i]) != foldRune(r) {
			return 0
		}
	}
	return pos + len(word)
}

func matchPattern(text []rune, pos int, p replacePattern) int {
	if pos > 0 && p.latin && isASCIIWordRune(text[pos-1]) {
		return 0
	}
	cur := pos
	for wi, w := range p.words {
		if wi > 0 {
			start := cur
			for cur < len(text) && unicode.IsSpace(text[cur]) {
				cur++
			}
			if cur == start {
				return 0
			}
		}
		next := matchWordAt(text, cur, []rune(w))
		if next == 0 {
			return 0
		}
		cur = next
	}
	if cur < len(text) && p.latin && isASCIIWordRune(text[cur]) {
		return 0
	}
	return cur
}

func Replace(text string, f File, groupID string) string {
	if text == "" {
		return text
	}
	patterns := buildPatterns(f, groupID)
	if len(patterns) == 0 {
		return text
	}
	in := []rune(text)
	var out []rune
	for i := 0; i < len(in); {
		matched := false
		for _, p := range patterns {
			end := matchPattern(in, i, p)
			if end == 0 {
				continue
			}
			if p.keep {
				out = append(out, in[i:end]...)
			} else {
				out = append(out, []rune(p.term)...)
			}
			i = end
			matched = true
			break
		}
		if !matched {
			out = append(out, in[i])
			i++
		}
	}
	return string(out)
}
