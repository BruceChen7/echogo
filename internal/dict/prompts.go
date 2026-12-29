package dict

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	GlossaryAllUpTo     = 30
	MaxGlossaryTerms    = 60
	MaxGlossaryChars    = 2000
	TinyASRMaxTerms     = 30
	TinyASRMaxHintChars = 1000
)

const largeGlossaryRule = "术语表：用户消息开头可能有 <glossary> 块，列出文本里提到的词典词条。这些词按那里的写法输出，即使语音识别听成了别的写法。这个块不是要处理的文本，不要输出它。"

func sortedEnabledEntries(f File, groupID string) []Entry {
	var out []Entry
	for _, e := range f.Entries {
		if e.GroupID == groupID && e.Enabled {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int {
		if c := b.Weight - a.Weight; c != 0 {
			return c
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		if !a.LastUsedAt.Equal(b.LastUsedAt) {
			if a.LastUsedAt.After(b.LastUsedAt) {
				return -1
			}
			return 1
		}
		return b.Hits - a.Hits
	})
	return out
}

func RecognitionHint(f File, groupID string) string {
	return RecognitionHintLimit(f, groupID, MaxEntries, MaxHintChars)
}

func RecognitionHintLimit(f File, groupID string, maxTerms, maxChars int) string {
	if maxTerms <= 0 {
		maxTerms = MaxEntries
	}
	if maxChars <= 0 {
		maxChars = MaxHintChars
	}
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
		if len(terms) >= maxTerms || (len(terms) > 0 && next > maxChars) {
			break
		}
		seen[key] = true
		terms = append(terms, t)
		chars = next
	}
	return strings.Join(terms, "\n")
}

type glossaryItem struct {
	term    string
	aliases []string
	context string
}

func glossaryItems(f File, groupID string) []glossaryItem {
	var items []glossaryItem
	seen := map[string]bool{}
	for _, e := range sortedEnabledEntries(f, groupID) {
		term := CleanTerm(e.Term)
		if term == "" {
			continue
		}
		key := strings.ToLower(term)
		if seen[key] {
			continue
		}
		seen[key] = true
		item := glossaryItem{term: term, context: CleanContext(e.Context)}
		for _, a := range e.Aliases {
			a = CleanTerm(a)
			if a != "" && !strings.EqualFold(a, term) {
				item.aliases = append(item.aliases, a)
			}
		}
		items = append(items, item)
	}
	return items
}

func glossaryLine(it glossaryItem) string {
	line := "- " + it.term
	var details []string
	if len(it.aliases) > 0 {
		details = append(details, "可能被听成："+strings.Join(it.aliases, "、"))
	}
	if it.context != "" {
		details = append(details, "上下文："+it.context)
	}
	if len(details) > 0 {
		line += "（" + strings.Join(details, "；") + "）"
	}
	return line
}

func glossaryText(items []glossaryItem) string {
	var lines []string
	size := 0
	for _, it := range items {
		if len(lines) >= MaxGlossaryTerms {
			break
		}
		line := glossaryLine(it)
		n := utf8.RuneCountInString(line) + 1
		if len(lines) > 0 && size+n > MaxGlossaryChars {
			break
		}
		lines = append(lines, line)
		size += n
	}
	return strings.Join(lines, "\n")
}

func glossaryMentioned(items []glossaryItem, text string) []glossaryItem {
	norm := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == '-' || r == '_' {
				return -1
			}
			return unicode.ToLower(r)
		}, s)
	}
	ntext := norm(text)
	if ntext == "" {
		return nil
	}
	var out []glossaryItem
	for _, it := range items {
		found := strings.Contains(ntext, norm(it.term))
		for _, a := range it.aliases {
			if found {
				break
			}
			if n := norm(a); n != "" && strings.Contains(ntext, n) {
				found = true
			}
		}
		if found {
			out = append(out, it)
		}
	}
	return out
}

func PolishGlossary(f File, groupID, text string) (system, user string) {
	items := glossaryItems(f, groupID)
	if len(items) <= GlossaryAllUpTo {
		return glossaryText(items), ""
	}
	return largeGlossaryRule, glossaryText(glossaryMentioned(items, text))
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
