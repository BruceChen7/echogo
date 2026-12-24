package dict

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	CurrentVersion    = 1
	DefaultGroupID    = "default"
	DefaultGroupName  = "默认"
	MaxEntries        = 500
	MaxHintChars      = 8000
	MaxContextChars   = 4096
	MaxContextPerItem = 200
	MaxTermChars      = 80
	MaxAliasChars     = 80
	MaxAliases        = 10
	DefaultWeight     = 3
	MinWeight         = 1
	MaxWeight         = 5
	MaxDismissed      = 200
)

type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Entry struct {
	ID         string    `json:"id"`
	GroupID    string    `json:"groupId"`
	Term       string    `json:"term"`
	Aliases    []string  `json:"aliases,omitempty"`
	Context    string    `json:"context,omitempty"`
	Weight     int       `json:"weight"`
	Enabled    bool      `json:"enabled"`
	Source     string    `json:"source,omitempty"`
	Hits       int       `json:"hits,omitempty"`
	LastUsedAt time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type Suggestion struct {
	Term    string    `json:"term"`
	Heard   string    `json:"heard,omitempty"`
	Source  string    `json:"source,omitempty"`
	Count   int       `json:"count,omitempty"`
	GroupID string    `json:"groupId,omitempty"`
	FirstAt time.Time `json:"firstAt"`
	LastAt  time.Time `json:"lastAt"`
}

type File struct {
	Version       int          `json:"version"`
	ActiveGroupID string       `json:"activeGroupId"`
	Groups        []Group      `json:"groups"`
	Entries       []Entry      `json:"entries"`
	Suggestions   []Suggestion `json:"suggestions,omitempty"`
	Dismissed     []string     `json:"dismissed,omitempty"`
}

type Budget struct {
	Entries         int
	MaxEntries      int
	HintChars       int
	MaxHintChars    int
	ContextChars    int
	MaxContextChars int
	Over            bool
}

type BudgetError struct {
	GroupID string
	Budget  Budget
}

func (e *BudgetError) Error() string {
	b := e.Budget
	switch {
	case b.Entries > b.MaxEntries:
		return fmt.Sprintf("词条超出上限：%d / %d 条", b.Entries, b.MaxEntries)
	case b.HintChars > b.MaxHintChars:
		return fmt.Sprintf("识别提示词超出上限：%d / %d 字", b.HintChars, b.MaxHintChars)
	default:
		return fmt.Sprintf("上下文字数超出上限：%d / %d 字", b.ContextChars, b.MaxContextChars)
	}
}

type ValidationError struct {
	Msg string
}

func (e *ValidationError) Error() string { return e.Msg }

func NewFile(now time.Time) File {
	f := File{
		Version:       CurrentVersion,
		ActiveGroupID: DefaultGroupID,
		Groups:        []Group{{ID: DefaultGroupID, Name: DefaultGroupName}},
	}
	return f
}

func EnsureDefaults(f *File, now time.Time) {
	if f.Version == 0 {
		f.Version = CurrentVersion
	}
	if len(f.Groups) == 0 {
		f.Groups = []Group{{ID: DefaultGroupID, Name: DefaultGroupName}}
	}
	hasActive := slices.ContainsFunc(f.Groups, func(g Group) bool { return g.ID == f.ActiveGroupID })
	if !hasActive {
		f.ActiveGroupID = f.Groups[0].ID
	}
	for i := range f.Entries {
		if f.Entries[i].GroupID == "" {
			f.Entries[i].GroupID = f.ActiveGroupID
		}
		if f.Entries[i].Weight == 0 {
			f.Entries[i].Weight = DefaultWeight
		}
	}
}

func CleanTerm(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func CleanContext(s string) string {
	return strings.TrimSpace(s)
}

func CleanAliases(term string, aliases []string) []string {
	var out []string
	seen := map[string]bool{}
	if t := CleanTerm(term); t != "" {
		seen[strings.ToLower(t)] = true
	}
	for _, a := range aliases {
		a = CleanTerm(a)
		if a == "" || seen[strings.ToLower(a)] {
			continue
		}
		seen[strings.ToLower(a)] = true
		out = append(out, a)
		if len(out) == MaxAliases {
			break
		}
	}
	return out
}

func CleanEntry(e Entry) Entry {
	e.Term = CleanTerm(e.Term)
	e.Aliases = CleanAliases(e.Term, e.Aliases)
	e.Context = CleanContext(e.Context)
	if e.Weight == 0 {
		e.Weight = DefaultWeight
	}
	return e
}

func ValidateEntry(e Entry) error {
	term := CleanTerm(e.Term)
	if term == "" {
		return &ValidationError{Msg: "词条不能为空"}
	}
	if strings.ContainsAny(term, "\r\n") {
		return &ValidationError{Msg: "词条只能是一行"}
	}
	if utf8.RuneCountInString(term) > MaxTermChars {
		return &ValidationError{Msg: fmt.Sprintf("词条超过 %d 字", MaxTermChars)}
	}
	if e.Weight < MinWeight || e.Weight > MaxWeight {
		return &ValidationError{Msg: "权重必须在 1 到 5 之间"}
	}
	if utf8.RuneCountInString(CleanContext(e.Context)) > MaxContextPerItem {
		return &ValidationError{Msg: fmt.Sprintf("单条上下文最多 %d 字", MaxContextPerItem)}
	}
	for _, a := range e.Aliases {
		if strings.ContainsAny(a, "\r\n") {
			return &ValidationError{Msg: "别名只能是一行"}
		}
		if utf8.RuneCountInString(CleanTerm(a)) > MaxAliasChars {
			return &ValidationError{Msg: fmt.Sprintf("别名超过 %d 字", MaxAliasChars)}
		}
	}
	return nil
}

func Validate(f *File) error {
	if err := ValidateStructure(f); err != nil {
		return err
	}
	for _, g := range f.Groups {
		b := GroupBudget(*f, g.ID)
		if b.Over {
			return &BudgetError{GroupID: g.ID, Budget: b}
		}
	}
	return nil
}

func ValidateStructure(f *File) error {
	if len(f.Groups) == 0 {
		return &ValidationError{Msg: "至少需要一个分组"}
	}
	groupIDs := map[string]bool{}
	groupNames := map[string]bool{}
	for _, g := range f.Groups {
		if strings.TrimSpace(g.ID) == "" || strings.TrimSpace(g.Name) == "" {
			return &ValidationError{Msg: "分组名称不能为空"}
		}
		if groupIDs[g.ID] {
			return &ValidationError{Msg: "分组 ID 重复：" + g.ID}
		}
		key := strings.ToLower(strings.TrimSpace(g.Name))
		if groupNames[key] {
			return &ValidationError{Msg: "分组名称重复：" + g.Name}
		}
		groupIDs[g.ID] = true
		groupNames[key] = true
	}
	if !groupIDs[f.ActiveGroupID] {
		return &ValidationError{Msg: "当前分组不存在"}
	}
	entryIDs := map[string]bool{}
	for i := range f.Entries {
		e := &f.Entries[i]
		if e.ID == "" {
			return &ValidationError{Msg: "词条缺少 ID"}
		}
		if entryIDs[e.ID] {
			return &ValidationError{Msg: "词条 ID 重复：" + e.ID}
		}
		entryIDs[e.ID] = true
		if !groupIDs[e.GroupID] {
			return &ValidationError{Msg: "词条分组不存在：" + e.GroupID}
		}
		if err := ValidateEntry(*e); err != nil {
			return err
		}
	}
	return nil
}

func GroupBudget(f File, groupID string) Budget {
	b := Budget{MaxEntries: MaxEntries, MaxHintChars: MaxHintChars, MaxContextChars: MaxContextChars}
	terms := map[string]bool{}
	var hints []string
	for _, e := range f.Entries {
		if e.GroupID != groupID {
			continue
		}
		b.Entries++
		if !e.Enabled {
			continue
		}
		if c := utf8.RuneCountInString(CleanContext(e.Context)); c > 0 {
			b.ContextChars += c
		}
		if t := CleanTerm(e.Term); t != "" {
			key := strings.ToLower(t)
			if !terms[key] {
				terms[key] = true
				hints = append(hints, t)
			}
		}
	}
	if len(hints) > 0 {
		b.HintChars = utf8.RuneCountInString(strings.Join(hints, "\n"))
	}
	b.Over = b.Entries > b.MaxEntries || b.HintChars > b.MaxHintChars || b.ContextChars > b.MaxContextChars
	return b
}

func FilterEntries(f File, groupID, query string, filter string) []Entry {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []Entry
	for _, e := range f.Entries {
		if e.GroupID != groupID {
			continue
		}
		switch filter {
		case "term":
			if !e.Enabled || len(e.Aliases) > 0 {
				continue
			}
		case "correction":
			if !e.Enabled || len(e.Aliases) == 0 {
				continue
			}
		case "context":
			if !e.Enabled || strings.TrimSpace(e.Context) == "" {
				continue
			}
		case "disabled":
			if e.Enabled {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(strings.Join(append([]string{e.Term, e.Context}, e.Aliases...), "\n"))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

func nextEntryID(f *File) string {
	maxSeq := 0
	for _, e := range f.Entries {
		if strings.HasPrefix(e.ID, "e-") {
			var n int
			if _, err := fmt.Sscanf(e.ID, "e-%d", &n); err == nil && n > maxSeq {
				maxSeq = n
			}
		}
	}
	return fmt.Sprintf("e-%04d", maxSeq+1)
}

func nextGroupID(f *File) string {
	maxSeq := 0
	for _, g := range f.Groups {
		if strings.HasPrefix(g.ID, "g-") {
			var n int
			if _, err := fmt.Sscanf(g.ID, "g-%d", &n); err == nil && n > maxSeq {
				maxSeq = n
			}
		}
	}
	return fmt.Sprintf("g-%04d", maxSeq+1)
}

func groupIndex(f *File, id string) int {
	return slices.IndexFunc(f.Groups, func(g Group) bool { return g.ID == id })
}

func findEntry(f *File, id string) int {
	return slices.IndexFunc(f.Entries, func(e Entry) bool { return e.ID == id })
}

func duplicateTerm(f *File, groupID, term, exceptID string) bool {
	key := strings.ToLower(CleanTerm(term))
	for _, e := range f.Entries {
		if e.ID == exceptID || e.GroupID != groupID {
			continue
		}
		if strings.ToLower(CleanTerm(e.Term)) == key {
			return true
		}
	}
	return false
}

func AddEntry(f *File, e Entry, now time.Time) (Entry, error) {
	e = CleanEntry(e)
	if e.GroupID == "" {
		e.GroupID = f.ActiveGroupID
	}
	if groupIndex(f, e.GroupID) < 0 {
		return Entry{}, &ValidationError{Msg: "分组不存在"}
	}
	if err := ValidateEntry(e); err != nil {
		return Entry{}, err
	}
	if duplicateTerm(f, e.GroupID, e.Term, "") {
		return Entry{}, &ValidationError{Msg: "该分组已有词条：" + e.Term}
	}
	if e.ID == "" {
		e.ID = nextEntryID(f)
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	e.UpdatedAt = now
	f.Entries = append(f.Entries, e)
	return e, nil
}

func UpdateEntry(f *File, e Entry, now time.Time) error {
	idx := findEntry(f, e.ID)
	if idx < 0 {
		return &ValidationError{Msg: "词条不存在"}
	}
	old := f.Entries[idx]
	e = CleanEntry(e)
	if e.GroupID == "" {
		e.GroupID = old.GroupID
	}
	if groupIndex(f, e.GroupID) < 0 {
		return &ValidationError{Msg: "分组不存在"}
	}
	if err := ValidateEntry(e); err != nil {
		return err
	}
	if duplicateTerm(f, e.GroupID, e.Term, e.ID) {
		return &ValidationError{Msg: "该分组已有词条：" + e.Term}
	}
	e.CreatedAt = old.CreatedAt
	e.Hits = old.Hits
	e.LastUsedAt = old.LastUsedAt
	if e.Source == "" {
		e.Source = old.Source
	}
	e.UpdatedAt = now
	f.Entries[idx] = e
	return nil
}

func SetEntryEnabled(f *File, id string, enabled bool, now time.Time) error {
	idx := findEntry(f, id)
	if idx < 0 {
		return &ValidationError{Msg: "词条不存在"}
	}
	f.Entries[idx].Enabled = enabled
	f.Entries[idx].UpdatedAt = now
	return nil
}

func DeleteEntry(f *File, id string) bool {
	idx := findEntry(f, id)
	if idx < 0 {
		return false
	}
	f.Entries = append(f.Entries[:idx], f.Entries[idx+1:]...)
	return true
}

func SetActiveGroup(f *File, id string) error {
	if groupIndex(f, id) < 0 {
		return &ValidationError{Msg: "分组不存在"}
	}
	f.ActiveGroupID = id
	return nil
}

func AddGroup(f *File, name string, now time.Time) (Group, error) {
	name = CleanTerm(name)
	if name == "" {
		return Group{}, &ValidationError{Msg: "分组名称不能为空"}
	}
	for _, g := range f.Groups {
		if strings.EqualFold(g.Name, name) {
			return Group{}, &ValidationError{Msg: "分组已存在：" + name}
		}
	}
	g := Group{ID: nextGroupID(f), Name: name}
	f.Groups = append(f.Groups, g)
	return g, nil
}

func RenameGroup(f *File, id, name string) error {
	idx := groupIndex(f, id)
	if idx < 0 {
		return &ValidationError{Msg: "分组不存在"}
	}
	name = CleanTerm(name)
	if name == "" {
		return &ValidationError{Msg: "分组名称不能为空"}
	}
	for _, g := range f.Groups {
		if g.ID != id && strings.EqualFold(g.Name, name) {
			return &ValidationError{Msg: "分组已存在：" + name}
		}
	}
	f.Groups[idx].Name = name
	return nil
}

func DeleteGroup(f *File, id string) error {
	idx := groupIndex(f, id)
	if idx < 0 {
		return &ValidationError{Msg: "分组不存在"}
	}
	if len(f.Groups) <= 1 {
		return &ValidationError{Msg: "至少保留一个分组"}
	}
	f.Groups = append(f.Groups[:idx], f.Groups[idx+1:]...)
	entries := f.Entries[:0]
	for _, e := range f.Entries {
		if e.GroupID != id {
			entries = append(entries, e)
		}
	}
	f.Entries = entries
	suggestions := f.Suggestions[:0]
	for _, s := range f.Suggestions {
		if s.GroupID != id {
			suggestions = append(suggestions, s)
		}
	}
	f.Suggestions = suggestions
	if f.ActiveGroupID == id {
		f.ActiveGroupID = f.Groups[0].ID
	}
	return nil
}

func MarkHits(f *File, groupID, text string, now time.Time) []string {
	lower := strings.ToLower(text)
	if lower == "" {
		return nil
	}
	var touched []string
	for i := range f.Entries {
		e := &f.Entries[i]
		if e.GroupID != groupID || !e.Enabled {
			continue
		}
		hit := strings.Contains(lower, strings.ToLower(e.Term))
		if !hit {
			for _, a := range e.Aliases {
				if strings.Contains(lower, strings.ToLower(a)) {
					hit = true
					break
				}
			}
		}
		if hit {
			e.Hits++
			e.LastUsedAt = now
			touched = append(touched, e.ID)
		}
	}
	return touched
}

var ErrNoSuggestion = errors.New("dict: suggestion not found")
