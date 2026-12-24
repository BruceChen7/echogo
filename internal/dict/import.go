package dict

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"echogo/internal/vocab"
)

const (
	MaxImportBytes = 2 << 20
	MaxImportRows  = 5000
)

type ImportRow struct {
	Term       string   `json:"term"`
	Aliases    []string `json:"aliases,omitempty"`
	Context    string   `json:"context,omitempty"`
	HasContext bool     `json:"-"`
	Weight     int      `json:"weight,omitempty"`
	HasWeight  bool     `json:"-"`
	Enabled    bool     `json:"enabled"`
	HasEnabled bool     `json:"-"`
	SkipReason string   `json:"skipReason,omitempty"`
}

type ImportAction string

const (
	ImportAdd    ImportAction = "add"
	ImportUpdate ImportAction = "update"
	ImportSkip   ImportAction = "skip"
)

type ImportItem struct {
	ImportRow
	Action     ImportAction `json:"action"`
	Reason     string       `json:"reason,omitempty"`
	ExistingID string       `json:"existingId,omitempty"`
}

type ImportPlan struct {
	GroupID string
	Items   []ImportItem
	Added   int
	Updated int
	Skipped int
}

func SplitAliases(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == '，' || r == '、' || r == '；' || r == '\n'
	}) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func FromVocab(v vocab.Vocab) File {
	f := NewFile(time.Time{})
	add := func(term string, aliases []string) {
		t := CleanTerm(term)
		if t == "" {
			return
		}
		for i := range f.Entries {
			if strings.EqualFold(f.Entries[i].Term, t) {
				f.Entries[i].Aliases = CleanAliases(t, append(f.Entries[i].Aliases, aliases...))
				return
			}
		}
		e := CleanEntry(Entry{
			ID:      nextEntryID(&f),
			GroupID: DefaultGroupID,
			Term:    t,
			Aliases: aliases,
			Weight:  DefaultWeight,
			Enabled: true,
			Source:  "legacy",
		})
		f.Entries = append(f.Entries, e)
	}
	for _, t := range v.Terms {
		add(t, nil)
	}
	for _, m := range v.Mappings {
		add(m.Right, []string{m.Wrong})
	}
	return f
}

func ParseImport(filename string, data []byte) ([]ImportRow, error) {
	if len(data) > MaxImportBytes {
		return nil, errors.New("导入文件过大（上限 2 MB）")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	var (
		rows []ImportRow
		err  error
	)
	switch ext {
	case ".json":
		rows, err = parseImportJSON(data)
	case ".csv":
		rows, err = parseImportCSV(data)
	default:
		rows, err = parseImportTXT(string(data))
	}
	if err != nil {
		return nil, err
	}
	if len(rows) > MaxImportRows {
		return nil, fmt.Errorf("导入行数过多（上限 %d 行）", MaxImportRows)
	}
	return rows, nil
}

func parseImportJSON(data []byte) ([]ImportRow, error) {
	type rawEntry struct {
		Term    string   `json:"term"`
		Aliases []string `json:"aliases"`
		Context *string  `json:"context"`
		Weight  *int     `json:"weight"`
		Enabled *bool    `json:"enabled"`
	}
	trimmed := bytes.TrimSpace(data)
	var list []rawEntry
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var doc struct {
			Entries []rawEntry `json:"entries"`
		}
		if err := json.Unmarshal(trimmed, &doc); err != nil {
			return nil, err
		}
		list = doc.Entries
	} else if err := json.Unmarshal(trimmed, &list); err != nil {
		return nil, err
	}
	rows := make([]ImportRow, 0, len(list))
	for _, e := range list {
		row := ImportRow{Term: CleanTerm(e.Term), Aliases: SplitAliases(strings.Join(e.Aliases, ","))}
		if e.Context != nil {
			row.Context = strings.TrimSpace(*e.Context)
			row.HasContext = true
		}
		if e.Weight != nil {
			row.Weight = *e.Weight
			row.HasWeight = true
		}
		if e.Enabled != nil {
			row.Enabled = *e.Enabled
			row.HasEnabled = true
		} else {
			row.Enabled = true
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func parseBoolField(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return false, false
	case "true", "1", "yes", "y", "是", "启用", "on":
		return true, true
	case "false", "0", "no", "n", "否", "停用", "off":
		return false, true
	default:
		return false, false
	}
}

func parseImportCSV(data []byte) ([]ImportRow, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}
	col := map[string]int{"term": 0, "aliases": 1, "context": 2, "weight": 3, "enabled": 4}
	hasHeader := false
	first := records[0]
	firstCols := map[string]int{}
	for i, c := range first {
		name := strings.ToLower(strings.TrimSpace(c))
		switch name {
		case "term", "词条", "正确写法":
			firstCols["term"] = i
			hasHeader = true
		case "aliases", "alias", "别名":
			firstCols["aliases"] = i
			hasHeader = true
		case "context", "note", "上下文", "备注":
			firstCols["context"] = i
			hasHeader = true
		case "weight", "权重":
			firstCols["weight"] = i
			hasHeader = true
		case "enabled", "启用":
			firstCols["enabled"] = i
			hasHeader = true
		}
	}
	if hasHeader {
		col = firstCols
		records = records[1:]
	}
	if _, ok := col["term"]; !ok {
		return nil, errors.New("CSV 缺少 term 列")
	}
	get := func(rec []string, key string) (string, bool) {
		i, ok := col[key]
		if !ok || i >= len(rec) {
			return "", false
		}
		return strings.TrimSpace(rec[i]), true
	}
	rows := make([]ImportRow, 0, len(records))
	for _, rec := range records {
		term, _ := get(rec, "term")
		row := ImportRow{Term: CleanTerm(term), Enabled: true}
		if v, ok := get(rec, "aliases"); ok {
			row.Aliases = SplitAliases(v)
		}
		if v, ok := get(rec, "context"); ok && v != "" {
			row.Context = v
			row.HasContext = true
		}
		if v, ok := get(rec, "weight"); ok && v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				row.SkipReason = "权重不是数字"
			} else {
				row.Weight = n
				row.HasWeight = true
			}
		}
		if v, ok := get(rec, "enabled"); ok && v != "" {
			if b, valid := parseBoolField(v); valid {
				row.Enabled = b
				row.HasEnabled = true
			} else {
				row.SkipReason = "启用字段无法识别"
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func parseImportTXT(text string) ([]ImportRow, error) {
	var rows []ImportRow
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		row := ImportRow{Enabled: true}
		if i := strings.Index(line, "="); i >= 0 {
			row.Term = CleanTerm(line[:i])
			row.Aliases = SplitAliases(line[i+1:])
		} else if wrong, right, ok := splitArrow(line); ok {
			row.Term = CleanTerm(right)
			row.Aliases = []string{CleanTerm(wrong)}
		} else {
			row.Term = CleanTerm(line)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func splitArrow(line string) (string, string, bool) {
	for _, sep := range []string{"->", "=>", "→"} {
		if i := strings.Index(line, sep); i >= 0 {
			return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+len(sep):]), true
		}
	}
	return "", "", false
}

func PlanImport(f File, groupID string, rows []ImportRow) ImportPlan {
	plan := ImportPlan{GroupID: groupID}
	for _, row := range rows {
		item := ImportItem{ImportRow: row, Action: ImportSkip}
		if row.SkipReason != "" {
			item.Reason = row.SkipReason
			plan.Items = append(plan.Items, item)
			plan.Skipped++
			continue
		}
		term := CleanTerm(row.Term)
		if term == "" {
			item.Reason = "词条为空"
			plan.Items = append(plan.Items, item)
			plan.Skipped++
			continue
		}
		if len([]rune(term)) > MaxTermChars {
			item.Reason = "词条过长"
			plan.Items = append(plan.Items, item)
			plan.Skipped++
			continue
		}
		if row.HasWeight && (row.Weight < MinWeight || row.Weight > MaxWeight) {
			item.Reason = "权重需为 1 到 5"
			plan.Items = append(plan.Items, item)
			plan.Skipped++
			continue
		}
		if row.HasContext && len([]rune(strings.TrimSpace(row.Context))) > MaxContextPerItem {
			item.Reason = "上下文过长"
			plan.Items = append(plan.Items, item)
			plan.Skipped++
			continue
		}
		idx := -1
		for i := range f.Entries {
			if f.Entries[i].GroupID == groupID && strings.EqualFold(CleanTerm(f.Entries[i].Term), term) {
				idx = i
				break
			}
		}
		if idx < 0 {
			item.Action = ImportAdd
			item.Term = term
			item.Aliases = CleanAliases(term, row.Aliases)
			if !row.HasWeight {
				item.Weight = DefaultWeight
				item.HasWeight = false
			}
			if !row.HasEnabled {
				item.Enabled = true
			}
			plan.Items = append(plan.Items, item)
			plan.Added++
			continue
		}
		old := f.Entries[idx]
		next := old
		next.Aliases = CleanAliases(term, append(append([]string{}, old.Aliases...), row.Aliases...))
		if row.HasContext && strings.TrimSpace(row.Context) != "" {
			next.Context = strings.TrimSpace(row.Context)
		}
		if row.HasWeight {
			next.Weight = row.Weight
		}
		if row.HasEnabled {
			next.Enabled = row.Enabled
		}
		changed := next.Context != old.Context || next.Weight != old.Weight || next.Enabled != old.Enabled || len(next.Aliases) != len(old.Aliases)
		if !changed {
			item.Reason = "无变化"
			plan.Items = append(plan.Items, item)
			plan.Skipped++
			continue
		}
		item.Action = ImportUpdate
		item.ExistingID = old.ID
		item.Term = term
		plan.Items = append(plan.Items, item)
		plan.Updated++
	}
	return plan
}

func ApplyImport(f *File, plan ImportPlan, now time.Time) error {
	if groupIndex(f, plan.GroupID) < 0 {
		return &ValidationError{Msg: "分组不存在"}
	}
	for _, item := range plan.Items {
		term := CleanTerm(item.Term)
		switch item.Action {
		case ImportAdd:
			e := CleanEntry(Entry{
				ID:      nextEntryID(f),
				GroupID: plan.GroupID,
				Term:    term,
				Aliases: item.Aliases,
				Context: item.Context,
				Weight:  item.Weight,
				Enabled: item.Enabled,
				Source:  "import",
			})
			if e.Weight == 0 {
				e.Weight = DefaultWeight
			}
			if ValidateEntry(e) != nil {
				continue
			}
			e.CreatedAt = now
			e.UpdatedAt = now
			f.Entries = append(f.Entries, e)
		case ImportUpdate:
			idx := findEntry(f, item.ExistingID)
			if idx < 0 {
				continue
			}
			e := f.Entries[idx]
			e.Aliases = CleanAliases(term, append(append([]string{}, e.Aliases...), item.Aliases...))
			if item.HasContext && strings.TrimSpace(item.Context) != "" {
				e.Context = strings.TrimSpace(item.Context)
			}
			if item.HasWeight {
				e.Weight = item.Weight
			}
			if item.HasEnabled {
				e.Enabled = item.Enabled
			}
			e.UpdatedAt = now
			f.Entries[idx] = e
		}
	}
	return nil
}

func ExportCSV(f File, groupID string) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"term", "aliases", "context", "weight", "enabled"}); err != nil {
		return nil, err
	}
	for _, e := range f.Entries {
		if e.GroupID != groupID {
			continue
		}
		enabled := "false"
		if e.Enabled {
			enabled = "true"
		}
		row := []string{
			e.Term,
			strings.Join(e.Aliases, "; "),
			e.Context,
			strconv.Itoa(e.Weight),
			enabled,
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func ExportJSON(f File, groupID string) ([]byte, error) {
	type outEntry struct {
		Term    string   `json:"term"`
		Aliases []string `json:"aliases,omitempty"`
		Context string   `json:"context,omitempty"`
		Weight  int      `json:"weight"`
		Enabled bool     `json:"enabled"`
	}
	var list []outEntry
	for _, e := range f.Entries {
		if e.GroupID != groupID {
			continue
		}
		list = append(list, outEntry{Term: e.Term, Aliases: e.Aliases, Context: e.Context, Weight: e.Weight, Enabled: e.Enabled})
	}
	return json.MarshalIndent(map[string]any{"entries": list}, "", "  ")
}
