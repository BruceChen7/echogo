package dict

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"echogo/internal/lang"
)

const (
	maxSuggestionRunes = 48
	maxChineseRunes    = 8
	maxTermWords       = 4
)

var (
	hanLeft = regexp.MustCompile(`(的|了|把|将|给|用|从|到|在|是|有|和|对|向|让|请|叫|看|完|一下|打开|查看|检查|更新|切换|设置|选择|添加|删除|修改|比较|这|那|每|[这那几一两三四五六七八九十][个种项条份张本台组次])$`)
	hanRight = regexp.MustCompile(`^(的|了|着|吧|呢|吗|里|上|下|给|和|是|在|就|也|都|还|很|太|不|没|有|要|会|能|可以|怎么|什么|多少|以后|之后|之前|已经|正在|看看|一下|换|改|发|跑|打开|关闭|运行|使用|显示)`)
)

func allHan(s string) bool {
	for _, r := range s {
		if !isIdeograph(r) {
			return false
		}
	}
	return s != ""
}

func isIdeograph(r rune) bool {
	return unicode.Is(unicode.Ideographic, r)
}

func isASCIIWord(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-')
}

func boundedTerm(a, b []rune, after string, l, r int, ok bool) (string, string) {
	if !ok {
		return "", ""
	}
	leftBound := l == 0 || hanLeft.MatchString(string(b[:l]))
	rightBound := r == len(b) || hanRight.MatchString(string(b[r:]))
	switch {
	case !leftBound && !rightBound:
		return "", ""
	case !leftBound:
		prev, _, found := lang.ChineseWord(after, l-1, l)
		if !found || prev == 0 || !hanLeft.MatchString(string(b[:prev])) {
			return "", ""
		}
		l = prev
	case !rightBound:
		_, next, found := lang.ChineseWord(after, r, r+1)
		if !found || l == 0 || next == len(b) || !hanRight.MatchString(string(b[r:next])) {
			return "", ""
		}
		r = next
	}
	if r-l < 2 || r-l > maxChineseRunes {
		return "", ""
	}
	return string(b[l:r]), string(a[l:r])
}

func hanCorrection(before, after string) (term, heard string) {
	a, b := []rune(before), []rune(after)
	if len(a) != len(b) || len(b) > 2000 {
		return "", ""
	}
	lo, hi := 0, len(b)
	for lo < hi && a[lo] == b[lo] {
		lo++
	}
	for hi > lo && a[hi-1] == b[hi-1] {
		hi--
	}
	if lo == hi || hi-lo > maxChineseRunes {
		return "", ""
	}
	if !allHan(string(a[lo:hi])) || !allHan(string(b[lo:hi])) {
		return "", ""
	}
	sound := lang.MandarinPinyin(string(b[lo:hi]))
	if sound == "" {
		if len(b) == 2 {
			return after, before
		}
		return "", ""
	}
	if sound != lang.MandarinPinyin(string(a[lo:hi])) {
		return "", ""
	}
	if len(b) == 2 {
		return after, before
	}
	l, r, ok := lang.ChineseWord(after, lo, hi)
	if term, heard := boundedTerm(a, b, after, l, r, ok); term != "" {
		return term, heard
	}
	if hi-lo >= 2 {
		return string(b[lo:hi]), string(a[lo:hi])
	}
	return "", ""
}

func relatedSpelling(heard, term string) bool {
	if strings.ContainsFunc(term, isIdeograph) {
		return !strings.ContainsFunc(term, isASCIIWord)
	}
	if !strings.ContainsFunc(term, isASCIIWord) {
		return true
	}
	transliteration := strings.ContainsFunc(heard, isIdeograph)
	if transliteration {
		if strings.ContainsAny(term, " \t") || len([]rune(heard)) > maxChineseRunes {
			return false
		}
		pinyin := lang.MandarinPinyin(heard)
		if pinyin == "" {
			return true
		}
		heard = pinyin
	} else if strings.ContainsFunc(heard+term, func(r rune) bool { return r > unicode.MaxASCII && unicode.IsLetter(r) }) {
		return true
	}
	compact := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	a, b := compact(heard), compact(term)
	if a == b {
		return true
	}
	if a == "" || b == "" || b == a+"s" || a == b+"s" || strings.HasSuffix(a, b) || strings.HasSuffix(b, a) {
		return false
	}
	old, next := strings.Fields(strings.ToLower(heard)), strings.Fields(strings.ToLower(term))
	if len(old) > 2 && len(next) > 2 {
		for _, w := range next[1 : len(next)-1] {
			if slices.Contains(old[1:len(old)-1], w) {
				return false
			}
		}
	}
	distance := levenshtein([]rune(a), []rune(b))
	length := max(len(a), len(b))
	p, q := consonants(a), consonants(b)
	if transliteration {
		return 2*distance <= length || len(p) > 0 && len(q) > 0 && 2*levenshtein([]rune(p), []rune(q)) <= max(len(p), len(q))
	}
	if p == q && 2*distance <= length {
		return true
	}
	heardRunes, termRunes := []rune(heard), []rune(term)
	if len(heardRunes) > 0 && len(termRunes) > 0 && unicode.IsUpper(heardRunes[0]) && unicode.IsUpper(termRunes[0]) && !strings.Contains(heard, " ") && length >= 6 {
		return 10*distance <= 3*length
	}
	if 5*distance <= 2*length {
		return true
	}
	return len(a) > 0 && len(b) > 0 && a[0] == b[0] && 5*distance <= 3*length && min(len(p), len(q)) >= 3 && levenshtein([]rune(p), []rune(q)) <= 1
}

func consonants(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case 'a', 'e', 'i', 'o', 'u', 'y', 'h':
			return -1
		case 'b', 'p':
			return 'b'
		case 't', 'd':
			return 't'
		case 'c', 's', 'z', 'k', 'g':
			return 'k'
		case 'v', 'f', 'w':
			return 'f'
		}
		return r
	}, s)
}

func levenshtein(a, b []rune) int {
	previous := make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := range a {
		current := make([]int, len(b)+1)
		current[0] = i + 1
		for j := range b {
			cost := 1
			if a[i] == b[j] {
				cost = 0
			}
			current[j+1] = min(previous[j+1]+1, current[j]+1, previous[j]+cost)
		}
		previous = current
	}
	return previous[len(b)]
}

const chineseNumerals = "〇零一二三四五六七八九十百千万亿两半"

func withoutNumbers(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) || strings.ContainsRune(chineseNumerals, r) {
			return -1
		}
		return r
	}, s)
}

func termLike(text string) bool {
	rs := []rune(text)
	if len(rs) < 2 || len(rs) > maxSuggestionRunes || strings.ContainsAny(text, "\n,，。！？；") {
		return false
	}
	parts := strings.Fields(text)
	if len(parts) == 0 || len(parts) > maxTermWords {
		return false
	}
	if strings.ContainsFunc(text, isASCIIWord) {
		return true
	}
	return strings.ContainsFunc(text, isIdeograph) && len(parts) == 1 && len(rs) <= maxChineseRunes
}
