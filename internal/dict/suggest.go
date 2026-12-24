package dict

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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
	if utf8.RuneCountInString(oldMid) > 20 || utf8.RuneCountInString(newMid) > 20 || utf8.RuneCountInString(newMid) > MaxTermChars {
		return Suggestion{}, false
	}
	if strings.EqualFold(oldMid, newMid) {
		return Suggestion{}, false
	}
	if !hasWordRune(oldMid) || !hasWordRune(newMid) {
		return Suggestion{}, false
	}
	return Suggestion{Term: newMid, Heard: oldMid, Source: SourceHistoryEdit, Count: 1}, true
}

func hasWordRune(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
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
