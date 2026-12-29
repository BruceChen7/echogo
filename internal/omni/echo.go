package omni

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	listMarks    = ",，、;；/ \t\n　"
	sentenceEnds = "。.!！?？\n…"
)

func promptTerms(prompt string) []string {
	var terms []string
	seen := map[string]bool{}
	for _, line := range strings.Split(prompt, "\n") {
		t := strings.Join(strings.Fields(line), " ")
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		terms = append(terms, t)
	}
	return terms
}

func echoTail(text string, terms []string, cutOff bool) (int, []string, bool) {
	rs := []rune(text)
	if len(rs) == 0 || len(terms) == 0 {
		return -1, nil, false
	}
	folded := make([]rune, len(rs))
	for i, r := range rs {
		folded[i] = foldRune(r)
	}
	keys := make([][]rune, len(terms))
	for i, t := range terms {
		for _, r := range t {
			if !unicode.IsSpace(r) {
				keys[i] = append(keys[i], foldRune(r))
			}
		}
	}
	sepMarks := listMarks + sentenceEnds
	pos := skipBack(rs, len(rs), sepMarks)
	if cutOff {
		from := pos
		for from > 0 && !strings.ContainsRune(sepMarks, rs[from-1]) {
			from--
		}
		part := folded[from:pos]
		for _, k := range keys {
			if from > 0 && len(part) > 0 && len(part) < len(k) && runesEqual(k[:len(part)], part) {
				pos = skipBack(rs, from, sepMarks)
				break
			}
		}
	}
	var idx []int
	validCut, validCount := -1, 0
	for {
		best, bestStart := -1, 0
		for i, k := range keys {
			if len(k) == 0 {
				continue
			}
			if s, ok := matchBack(folded, pos, k); ok && (best < 0 || len(k) > len(keys[best])) {
				best, bestStart = i, s
			}
		}
		if best < 0 {
			break
		}
		idx = append(idx, best)
		c := skipBack(rs, bestStart, " \t　")
		if c == 0 || strings.ContainsRune(sentenceEnds, rs[c-1]) {
			validCut, validCount = c, len(idx)
		}
		next := skipBack(rs, bestStart, sepMarks)
		if next == bestStart {
			break
		}
		pos = next
	}
	if validCount == 0 {
		return -1, nil, false
	}
	idx = idx[:validCount]
	certain := len(idx) >= 2
	found := make([]string, len(idx))
	for i, f := range idx {
		found[len(idx)-1-i] = terms[f]
		if i > 0 && f >= idx[i-1] {
			certain = false
		}
	}
	if validCut == 0 {
		return 0, found, certain
	}
	return len(string(rs[:validCut])), found, certain
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func trimEcho(ctx context.Context, ep endpoint, pcm []byte, language string, terms []string, text string) string {
	cut, found, certain := echoTail(text, terms, false)
	if cut < 0 {
		return text
	}
	plain, err := transcribePCMOnce(ctx, ep, pcm, language, "")
	if ctxErr := ctx.Err(); ctxErr != nil {
		return text
	}
	for {
		kept := strings.TrimSpace(text[:cut])
		drop := certain
		heard := err == nil && heardAgain(plain, kept, found)
		switch {
		case err != nil:
		case heard:
			drop = false
		case !certain:
			said := 0
			for _, f := range found {
				said += spokenTokens(f)
			}
			drop = 2*spokenTokens(plain) < 2*spokenTokens(kept)+said
		}
		if drop {
			return kept
		}
		if !heard {
			return text
		}
		next := nextSentence(text, cut)
		if next <= cut || next >= len(text) {
			return text
		}
		relCut, relFound, relCertain := echoTail(text[next:], terms, false)
		if relCut < 0 {
			return text
		}
		cut, found, certain = next+relCut, relFound, relCertain
	}
}

func nextSentence(text string, from int) int {
	rest := text[from:]
	offset := from
	for len(rest) > 0 {
		r, size := utf8.DecodeRuneInString(rest)
		if !strings.ContainsRune(sentenceEnds+" \t　", r) {
			break
		}
		rest = rest[size:]
		offset += size
	}
	for len(rest) > 0 {
		r, size := utf8.DecodeRuneInString(rest)
		rest = rest[size:]
		offset += size
		if r == '.' && len(rest) > 0 {
			nextR, _ := utf8.DecodeRuneInString(rest)
			if latinWord(nextR) {
				continue
			}
		}
		if strings.ContainsRune(sentenceEnds, r) {
			for len(rest) > 0 {
				r, size = utf8.DecodeRuneInString(rest)
				if !strings.ContainsRune(sentenceEnds, r) {
					break
				}
				rest = rest[size:]
				offset += size
			}
			return offset
		}
	}
	return len(text)
}

func heardAgain(plain, kept string, terms []string) bool {
	fold := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return foldRune(r)
		}, s)
	}
	p, k := fold(plain), fold(kept)
	for _, t := range terms {
		if f := fold(t); f != "" && strings.Count(p, f) > strings.Count(k, f) {
			return true
		}
	}
	return false
}

func spokenTokens(text string) int {
	n, word := 0, []rune{}
	flush := func() {
		if len(word) > 0 && !fillers[strings.ToLower(string(word))] {
			n++
		}
		word = word[:0]
	}
	for _, r := range text {
		switch {
		case !latinWord(r) && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			flush()
			if !fillers[string(r)] {
				n++
			}
		case latinWord(r):
			word = append(word, r)
		default:
			flush()
		}
	}
	flush()
	return n
}

var fillers = map[string]bool{
	"嗯": true, "呃": true, "啊": true, "额": true, "唔": true, "哦": true, "噢": true, "呣": true,
	"um": true, "uh": true, "hmm": true, "mm": true, "ah": true, "er": true, "eh": true,
}

func foldRune(r rune) rune {
	if r >= 0xFF01 && r <= 0xFF5E {
		r -= 0xFEE0
	}
	return unicode.ToLower(r)
}

func skipBack(rs []rune, i int, set string) int {
	for i > 0 && strings.ContainsRune(set, rs[i-1]) {
		i--
	}
	return i
}

func matchBack(folded []rune, end int, key []rune) (int, bool) {
	if len(key) == 0 {
		return 0, false
	}
	i := end
	for k := len(key) - 1; k >= 0; k-- {
		for i > 0 && unicode.IsSpace(folded[i-1]) && k < len(key)-1 {
			i--
		}
		if i == 0 || folded[i-1] != key[k] {
			return 0, false
		}
		i--
	}
	if i > 0 && latinWord(key[0]) && latinWord(folded[i-1]) {
		return 0, false
	}
	return i, true
}

func latinWord(r rune) bool {
	return r < 0x2E80 && (unicode.IsLetter(r) || unicode.IsDigit(r))
}
