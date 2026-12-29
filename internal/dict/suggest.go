package dict

import (
	"strings"
	"time"
	"unicode"
)

const (
	SourceManual      = "manual"
	SourceImport      = "import"
	SourceSuggestion  = "suggestion"
	SourceSelection   = "selection"
	SourceHistoryEdit = "history-edit"
)

func SuggestionKey(s Suggestion) string {
	return strings.ToLower(CleanTerm(s.Term)) + "\x00" + strings.ToLower(CleanTerm(s.Heard))
}

func SuggestionFromEdit(oldFinal, newFinal string) (Suggestion, bool) {
	o := []rune(oldFinal)
	n := []rune(newFinal)
	if len(o) == 0 || len(n) == 0 || oldFinal == newFinal {
		return Suggestion{}, false
	}
	prefix := 0
	for prefix < len(o) && prefix < len(n) && o[prefix] == n[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(o)-prefix && suffix < len(n)-prefix && o[len(o)-1-suffix] == n[len(n)-1-suffix] {
		suffix++
	}
	oldMid := strings.TrimSpace(string(o[prefix : len(o)-suffix]))
	newMid := strings.TrimSpace(string(n[prefix : len(n)-suffix]))
	if oldMid == "" || newMid == "" {
		return Suggestion{}, false
	}
	if strings.ContainsAny(oldMid+newMid, "\r\n") {
		return Suggestion{}, false
	}
	if strings.EqualFold(oldMid, newMid) {
		return Suggestion{}, false
	}
	oldWordLo, oldWordHi := expandWindow(o, prefix, len(o)-suffix)
	newWordLo, newWordHi := expandWindow(n, prefix, len(n)-suffix)
	term, heard := correctionCandidate(oldFinal, newFinal, oldMid, newMid, string(o[oldWordLo:oldWordHi]), string(n[newWordLo:newWordHi]))
	if term == "" || heard == "" {
		return Suggestion{}, false
	}
	beforeBare, termBare := withoutNumbers(heard), withoutNumbers(term)
	if strings.EqualFold(beforeBare, termBare) || !containsLetter(termBare) {
		return Suggestion{}, false
	}
	if !termLike(heard) || !termLike(term) {
		return Suggestion{}, false
	}
	return Suggestion{Term: term, Heard: heard, Source: SourceHistoryEdit, Count: 1}, true
}

func correctionCandidate(oldFull, newFull, oldMid, newMid, oldWord, newWord string) (term, heard string) {
	if allHan(oldMid) && allHan(newMid) {
		return hanCorrection(oldFull, newFull)
	}
	if oldWord != "" && newWord != "" {
		oldMid, newMid = oldWord, newWord
	}
	if !termLike(oldMid) || !termLike(newMid) {
		return "", ""
	}
	if !relatedSpelling(oldMid, newMid) {
		return "", ""
	}
	return newMid, oldMid
}

func expandWindow(rs []rune, start, end int) (int, int) {
	lower, upper := min(start, len(rs)), end
	anchor := -1
	switch {
	case lower < upper:
		anchor = lower
	case lower < len(rs) && wordRune(rs[lower]):
		anchor, upper = lower, lower+1
	case lower > 0 && wordRune(rs[lower-1]):
		lower--
		anchor, upper = lower, lower+1
	}
	if anchor < 0 || !wordRune(rs[anchor]) {
		return lower, upper
	}
	for lower > 0 && wordRune(rs[lower-1]) {
		lower--
	}
	for upper < len(rs) && wordRune(rs[upper]) {
		upper++
	}
	return lower, upper
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || strings.ContainsRune("._+-'", r)
}

func containsLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func isDismissed(f *File, key string) bool {
	for _, k := range f.Dismissed {
		if k == key {
			return true
		}
	}
	return false
}

func ProposeSuggestion(f *File, s Suggestion, groupID string, now time.Time) bool {
	s.Term = CleanTerm(s.Term)
	s.Heard = CleanTerm(s.Heard)
	if s.Term == "" || strings.EqualFold(s.Term, s.Heard) {
		return false
	}
	if groupID == "" {
		groupID = f.ActiveGroupID
	}
	if groupIndex(f, groupID) < 0 {
		return false
	}
	key := SuggestionKey(s)
	if isDismissed(f, key) {
		return false
	}
	for _, e := range f.Entries {
		if e.GroupID != groupID || !strings.EqualFold(CleanTerm(e.Term), s.Term) {
			continue
		}
		if s.Heard == "" {
			return false
		}
		for _, a := range e.Aliases {
			if strings.EqualFold(CleanTerm(a), s.Heard) {
				return false
			}
		}
	}
	if s.Source == "" {
		s.Source = SourceHistoryEdit
	}
	if s.Count <= 0 {
		s.Count = 1
	}
	if s.FirstAt.IsZero() {
		s.FirstAt = now
	}
	s.LastAt = now
	s.GroupID = groupID
	for i := range f.Suggestions {
		if SuggestionKey(f.Suggestions[i]) == key {
			f.Suggestions[i].Count += s.Count
			f.Suggestions[i].LastAt = now
			if f.Suggestions[i].FirstAt.IsZero() {
				f.Suggestions[i].FirstAt = s.FirstAt
			}
			return false
		}
	}
	f.Suggestions = append(f.Suggestions, s)
	return true
}

func AcceptSuggestion(f *File, key string, now time.Time) (Entry, error) {
	idx := -1
	for i := range f.Suggestions {
		if SuggestionKey(f.Suggestions[i]) == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Entry{}, ErrNoSuggestion
	}
	s := f.Suggestions[idx]
	groupID := s.GroupID
	if groupIndex(f, groupID) < 0 {
		groupID = f.ActiveGroupID
	}
	term := CleanTerm(s.Term)
	heard := CleanTerm(s.Heard)
	for i := range f.Entries {
		e := &f.Entries[i]
		if e.GroupID == groupID && strings.EqualFold(CleanTerm(e.Term), term) {
			if heard != "" {
				e.Aliases = CleanAliases(e.Term, append(e.Aliases, heard))
			}
			e.UpdatedAt = now
			f.Suggestions = append(f.Suggestions[:idx], f.Suggestions[idx+1:]...)
			return *e, nil
		}
	}
	entry := CleanEntry(Entry{
		ID:      nextEntryID(f),
		GroupID: groupID,
		Term:    term,
		Weight:  DefaultWeight,
		Enabled: true,
		Source:  SourceSuggestion,
	})
	if heard != "" {
		entry.Aliases = []string{heard}
	}
	entry.CreatedAt = now
	entry.UpdatedAt = now
	f.Entries = append(f.Entries, entry)
	f.Suggestions = append(f.Suggestions[:idx], f.Suggestions[idx+1:]...)
	return entry, nil
}

func DismissSuggestion(f *File, key string) bool {
	idx := -1
	for i := range f.Suggestions {
		if SuggestionKey(f.Suggestions[i]) == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	f.Suggestions = append(f.Suggestions[:idx], f.Suggestions[idx+1:]...)
	if !isDismissed(f, key) {
		f.Dismissed = append(f.Dismissed, key)
		if len(f.Dismissed) > MaxDismissed {
			f.Dismissed = f.Dismissed[len(f.Dismissed)-MaxDismissed:]
		}
	}
	return true
}
