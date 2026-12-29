package dict

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"echogo/internal/vocab"
)

var baseTime = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func TestFromVocabAndPrompts(t *testing.T) {
	v := vocab.Parse("# comment\n\nSwiftPM\nK8S -> Kubernetes\nSwfit => Swift\n错词 → 正确词\n")
	f := FromVocab(v)
	if err := Validate(&f); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(f.Groups) != 1 || f.ActiveGroupID != DefaultGroupID || len(f.Entries) != 4 {
		t.Fatalf("migrated = %+v", f)
	}
	if got := RecognitionHint(f, DefaultGroupID); got != "SwiftPM\nKubernetes\nSwift\n正确词" {
		t.Errorf("hint = %q", got)
	}
	sys, user := PolishGlossary(f, DefaultGroupID, "")
	if user != "" {
		t.Errorf("small dictionary user glossary = %q", user)
	}
	for _, want := range []string{"- SwiftPM", "- Kubernetes（可能被听成：K8S）", "- Swift（可能被听成：Swfit）", "- 正确词（可能被听成：错词）"} {
		if !strings.Contains(sys, want) {
			t.Errorf("polish glossary missing %q: %q", want, sys)
		}
	}
}

func TestValidateBudgetAndWeightOrdering(t *testing.T) {
	f := NewFile(baseTime)
	add := func(term string, weight int, enabled bool, context string) {
		t.Helper()
		if _, err := AddEntry(&f, Entry{Term: term, Weight: weight, Enabled: enabled, Context: context}, baseTime); err != nil {
			t.Fatal(err)
		}
	}
	add("low", 1, true, "")
	add("high", 5, true, "让模型注意的上下文")
	add("mid", 3, true, "")
	add("off", 5, false, "")
	if err := Validate(&f); err != nil {
		t.Fatal(err)
	}
	if got := RecognitionHint(f, DefaultGroupID); got != "high\nmid\nlow" {
		t.Errorf("hint order = %q", got)
	}
	sys, user := PolishGlossary(f, DefaultGroupID, "")
	if user != "" || !strings.Contains(sys, "- high（上下文：让模型注意的上下文）") || !strings.Contains(sys, "- mid") || strings.Contains(sys, "off") {
		t.Errorf("polish glossary sys=%q user=%q", sys, user)
	}
	b := GroupBudget(f, DefaultGroupID)
	if b.Entries != 4 || b.Over {
		t.Errorf("budget = %+v", b)
	}

	var be *BudgetError
	fHint := NewFile(baseTime)
	tail := strings.Repeat("长", MaxTermChars-3)
	for i := 0; i < 105; i++ {
		fHint.Entries = append(fHint.Entries, Entry{ID: nextEntryID(&fHint), GroupID: DefaultGroupID, Term: fmt.Sprintf("%03d%s", i, tail), Weight: 3, Enabled: true})
	}
	err := Validate(&fHint)
	if !errors.As(err, &be) || be.Budget.HintChars <= MaxHintChars {
		t.Fatalf("want hint BudgetError, got %v", err)
	}

	f2 := NewFile(baseTime)
	for i := 0; i < MaxEntries+1; i++ {
		f2.Entries = append(f2.Entries, Entry{ID: nextEntryID(&f2), GroupID: DefaultGroupID, Term: fmt.Sprintf("term-%d", i), Weight: 3, Enabled: true})
	}
	if err := Validate(&f2); err == nil {
		t.Errorf("over entries should fail")
	} else if !errors.As(err, &be) {
		t.Errorf("want BudgetError, got %T %v", err, err)
	}
}

func TestRecognitionHintLimitAndOrdering(t *testing.T) {
	f := NewFile(baseTime)
	for i, name := range []string{"old", "mid", "new"} {
		e, err := AddEntry(&f, Entry{Term: name, Weight: 3, Enabled: true}, baseTime.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		f.Entries[len(f.Entries)-1] = e
	}
	if got := RecognitionHint(f, DefaultGroupID); got != "new\nmid\nold" {
		t.Errorf("recency order = %q", got)
	}
	if got := RecognitionHintLimit(f, DefaultGroupID, 2, 0); got != "new\nmid" {
		t.Errorf("limit 2 = %q", got)
	}
	if got := RecognitionHintLimit(f, DefaultGroupID, 0, 4); got != "new" {
		t.Errorf("char limit = %q", got)
	}
}

func TestPolishGlossaryLargeDictionary(t *testing.T) {
	f := NewFile(baseTime)
	for i := 0; i < GlossaryAllUpTo+1; i++ {
		term := fmt.Sprintf("term%02d", i)
		var aliases []string
		if i == 5 {
			aliases = []string{"alias05"}
		}
		if _, err := AddEntry(&f, Entry{Term: term, Aliases: aliases, Context: "ctx", Weight: 3, Enabled: true}, baseTime); err != nil {
			t.Fatal(err)
		}
	}
	sys, user := PolishGlossary(f, DefaultGroupID, "这里提到 alias05 了")
	if sys == "" || strings.Contains(sys, "term05") || !strings.Contains(sys, "<glossary>") {
		t.Errorf("large system glossary = %q", sys)
	}
	if !strings.Contains(user, "- term05（可能被听成：alias05；上下文：ctx）") || strings.Contains(user, "term00") {
		t.Errorf("large user glossary = %q", user)
	}
	_, user = PolishGlossary(f, DefaultGroupID, "完全没提到任何词条")
	if user != "" {
		t.Errorf("unmentioned user glossary = %q", user)
	}
}

func TestCleanAndValidateEntry(t *testing.T) {
	f := NewFile(baseTime)
	e, err := AddEntry(&f, Entry{Term: "  Aura  Link ", Aliases: []string{"aura link", "Aura Link", "奥拉", "奥拉", "", "x", "y", "z", "1", "2", "3", "4", "5", "6", "7"}, Weight: 9, Enabled: true}, baseTime)
	if err == nil {
		t.Errorf("weight 9 should fail")
	}
	_ = e
	e, err = AddEntry(&f, Entry{Term: "  Aura  Link ", Aliases: []string{"aura link", "Aura Link", "奥拉", "奥拉", "", "x", "y", "z", "1", "2", "3", "4", "5", "6", "7"}, Weight: 0, Enabled: true}, baseTime)
	if err != nil {
		t.Fatal(err)
	}
	if e.Term != "Aura Link" || e.Weight != DefaultWeight || len(e.Aliases) != MaxAliases {
		t.Errorf("clean entry = %+v", e)
	}
	if _, err := AddEntry(&f, Entry{Term: "aura link", Enabled: true}, baseTime); err == nil {
		t.Errorf("duplicate term should fail")
	}
	if err := SetEntryEnabled(&f, e.ID, false, baseTime); err != nil {
		t.Fatal(err)
	}
	if got := RecognitionHint(f, DefaultGroupID); got != "" {
		t.Errorf("disabled entry leaked into hint: %q", got)
	}
	if !DeleteEntry(&f, e.ID) || len(f.Entries) != 0 {
		t.Errorf("delete failed: %+v", f.Entries)
	}
}

func TestReplace(t *testing.T) {
	f := NewFile(baseTime)
	mustAdd := func(term string, aliases ...string) {
		t.Helper()
		if _, err := AddEntry(&f, Entry{Term: term, Aliases: aliases, Enabled: true}, baseTime); err != nil {
			t.Fatal(err)
		}
	}
	mustAdd("Kubernetes", "k8s", "kube", "库伯")
	mustAdd("火山引擎", "火山")
	mustAdd("DeepSeek", "deep seek")
	mustAdd("Off", "offward")
	f.Entries[len(f.Entries)-1].Enabled = false

	cases := []struct{ in, want string }{
		{"用k8s部署库伯集群", "用Kubernetes部署Kubernetes集群"},
		{"k8s与K8S和K8s", "Kubernetes与Kubernetes和Kubernetes"},
		{"ak8s nope", "ak8s nope"},
		{"Kubernetes 原样", "Kubernetes 原样"},
		{"火山 与 火山引擎", "火山引擎 与 火山引擎"},
		{"deep   seek and deep seek", "DeepSeek and DeepSeek"},
		{"offward 不改", "offward 不改"},
		{"Kubernetes, kube!", "Kubernetes, Kubernetes!"},
	}
	for _, c := range cases {
		if got := Replace(c.in, f, DefaultGroupID); got != c.want {
			t.Errorf("Replace(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestImportParsePlanApply(t *testing.T) {
	f := NewFile(baseTime)
	if _, err := AddEntry(&f, Entry{Term: "Kubernetes", Aliases: []string{"k8s"}, Weight: 3, Enabled: true}, baseTime); err != nil {
		t.Fatal(err)
	}
	rows, err := ParseImport("terms.csv", []byte("term,aliases,context,weight,enabled\nKubernetes,\"kube;库伯\",容器编排,5,true\nDeepSeek,deep seek,,4,true\nbad,,,9,true\n,alias,,,\n"))
	if err != nil {
		t.Fatal(err)
	}
	plan := PlanImport(f, DefaultGroupID, rows)
	if plan.Added != 1 || plan.Updated != 1 || plan.Skipped != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	if err := ApplyImport(&f, plan, baseTime); err != nil {
		t.Fatal(err)
	}
	if err := Validate(&f); err != nil {
		t.Fatal(err)
	}
	var kube Entry
	for _, e := range f.Entries {
		if e.Term == "Kubernetes" {
			kube = e
		}
	}
	if kube.Weight != 5 || kube.Context != "容器编排" || len(kube.Aliases) != 3 {
		t.Errorf("updated = %+v", kube)
	}
	plan2 := PlanImport(f, DefaultGroupID, rows)
	if plan2.Added != 0 || plan2.Updated != 0 {
		t.Errorf("second import not idempotent: %+v", plan2)
	}

	rows, err = ParseImport("vocab.txt", []byte("# old\nSwiftPM\nK8S -> Kubernetes\n繁齐 = 凡奇\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1].Term != "Kubernetes" || len(rows[1].Aliases) != 1 || rows[1].Aliases[0] != "K8S" || rows[2].Term != "繁齐" || rows[2].Aliases[0] != "凡奇" {
		t.Errorf("txt rows = %+v", rows)
	}
	rows, err = ParseImport("x.json", []byte(`{"entries":[{"term":"MOSS","aliases":["moss"],"weight":4,"enabled":true}]}`))
	if err != nil || len(rows) != 1 || rows[0].Term != "MOSS" || rows[0].Weight != 4 {
		t.Errorf("json rows = %+v err=%v", rows, err)
	}
	if _, err := ParseImport("big.csv", make([]byte, MaxImportBytes+1)); err == nil {
		t.Errorf("oversize import should fail")
	}
	csvOut, err := ExportCSV(f, DefaultGroupID)
	if err != nil || !strings.Contains(string(csvOut), "term,aliases,context,weight,enabled") || !strings.Contains(string(csvOut), "Kubernetes") {
		t.Errorf("export csv = %q err=%v", csvOut, err)
	}
	jsonOut, err := ExportJSON(f, DefaultGroupID)
	if err != nil || !strings.Contains(string(jsonOut), `"term": "Kubernetes"`) {
		t.Errorf("export json = %q err=%v", jsonOut, err)
	}
}

func TestSuggestionsFromEditAcceptDismiss(t *testing.T) {
	s, ok := SuggestionFromEdit("今天用凡奇跑了一遍", "今天用繁齐跑了一遍")
	if !ok || s.Term != "繁齐" || s.Heard != "凡奇" {
		t.Fatalf("suggestion = %+v ok=%v", s, ok)
	}
	if _, ok := SuggestionFromEdit("同一句", "同一句"); ok {
		t.Errorf("no-op edit produced suggestion")
	}
	if _, ok := SuggestionFromEdit("A，", "A。"); ok {
		t.Errorf("punctuation-only edit produced suggestion")
	}
	if _, ok := SuggestionFromEdit("hello", "hello world this is a much longer replacement that should be ignored"); ok {
		t.Errorf("too long edit produced suggestion")
	}

	f := NewFile(baseTime)
	s1, _ := SuggestionFromEdit("凡奇", "繁齐")
	if !ProposeSuggestion(&f, s1, DefaultGroupID, baseTime) {
		t.Fatal("should add suggestion")
	}
	if ProposeSuggestion(&f, s1, DefaultGroupID, baseTime.Add(time.Minute)) {
		t.Errorf("duplicate should only bump count")
	}
	if len(f.Suggestions) != 1 || f.Suggestions[0].Count != 2 {
		t.Errorf("suggestions = %+v", f.Suggestions)
	}
	key := SuggestionKey(f.Suggestions[0])
	e, err := AcceptSuggestion(&f, key, baseTime)
	if err != nil || e.Term != "繁齐" || len(e.Aliases) != 1 || e.Aliases[0] != "凡奇" {
		t.Fatalf("accepted = %+v err=%v", e, err)
	}
	if len(f.Suggestions) != 0 {
		t.Errorf("suggestion not removed")
	}
	if err := Validate(&f); err != nil {
		t.Fatal(err)
	}

	if _, err := AddEntry(&f, Entry{Term: "Kubernetes", Enabled: true}, baseTime); err != nil {
		t.Fatal(err)
	}
	s2 := Suggestion{Term: "Kubernetes", Heard: "K8S", Source: SourceHistoryEdit}
	key2 := SuggestionKey(s2)
	if !ProposeSuggestion(&f, s2, DefaultGroupID, baseTime) {
		t.Fatal("alias suggestion for existing term should be proposed")
	}
	if ProposeSuggestion(&f, s2, DefaultGroupID, baseTime) {
		t.Errorf("alias suggestion duplicate should not add new")
	}
	if !DismissSuggestion(&f, key2) {
		t.Fatal("dismiss failed")
	}
	if ProposeSuggestion(&f, s2, DefaultGroupID, baseTime) {
		t.Errorf("dismissed suggestion should not return")
	}

	s3, _ := SuggestionFromEdit("Swfit", "Swift")
	if s3.Term != "Swift" || s3.Heard != "Swfit" {
		t.Fatalf("english correction = %+v", s3)
	}
	ProposeSuggestion(&f, s3, DefaultGroupID, baseTime)
	key3 := SuggestionKey(s3)
	accepted, err := AcceptSuggestion(&f, key3, baseTime)
	if err != nil || accepted.Term != "Swift" {
		t.Fatalf("accept new = %+v err=%v", accepted, err)
	}
	if _, err := AcceptSuggestion(&f, "missing", baseTime); !errors.Is(err, ErrNoSuggestion) {
		t.Errorf("missing suggestion err = %v", err)
	}
	if err := Validate(&f); err != nil {
		t.Fatal(err)
	}
}

func TestSuggestionFromEditHomophones(t *testing.T) {
	for _, tc := range []struct {
		before, after, term, heard string
	}{
		{"把模形换掉", "把模型换掉", "模型", "模形"},
		{"请打开微新", "请打开微信", "微信", "微新"},
		{"打开蓝牙耳几", "打开蓝牙耳机", "蓝牙耳机", "蓝牙耳几"},
		{"今天用凡奇跑了一遍", "今天用繁齐跑了一遍", "繁齐", "凡奇"},
		{"先调整文字的大小", "先调整Text的大小", "", ""},
		{"我觉得还不错", "我认为还不错", "", ""},
		{"我们明天见面", "我们今天见面", "", ""},
		{"请看这个接口", "请修改那个接口", "", ""},
		{"改到 12:30 吧", "改到 12:45 吧", "", ""},
	} {
		s, ok := SuggestionFromEdit(tc.before, tc.after)
		if tc.term == "" {
			if ok {
				t.Errorf("%q → %q: want rejected, got %+v", tc.before, tc.after, s)
			}
			continue
		}
		if !ok || s.Term != tc.term || s.Heard != tc.heard {
			t.Errorf("%q → %q: got %+v ok=%v, want %s / %s", tc.before, tc.after, s, ok, tc.term, tc.heard)
		}
	}
}

func TestGroupsAndDelete(t *testing.T) {
	f := NewFile(baseTime)
	g, err := AddGroup(&f, "工作", baseTime)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetActiveGroup(&f, g.ID); err != nil {
		t.Fatal(err)
	}
	e, err := AddEntry(&f, Entry{Term: "EchoGo", Enabled: true}, baseTime)
	if err != nil || e.GroupID != g.ID {
		t.Fatalf("entry = %+v err=%v", e, err)
	}
	if err := RenameGroup(&f, g.ID, "项目"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteGroup(&f, DefaultGroupID); err != nil {
		t.Fatal(err)
	}
	if f.ActiveGroupID != g.ID {
		t.Errorf("active changed after deleting group")
	}
	if err := DeleteGroup(&f, g.ID); err == nil {
		t.Errorf("deleting last group should fail")
	}
	if len(f.Entries) != 1 {
		t.Errorf("entries = %+v", f.Entries)
	}
}

func TestMarkHits(t *testing.T) {
	f := NewFile(baseTime)
	e, _ := AddEntry(&f, Entry{Term: "Kubernetes", Aliases: []string{"k8s"}, Enabled: true}, baseTime)
	hit := MarkHits(&f, DefaultGroupID, "今天用 k8s 部署", baseTime)
	if len(hit) != 1 || hit[0] != e.ID || f.Entries[0].Hits != 1 || f.Entries[0].LastUsedAt.IsZero() {
		t.Errorf("hits = %+v entries=%+v", hit, f.Entries)
	}
}

func TestFilterEntries(t *testing.T) {
	f := NewFile(baseTime)
	AddEntry(&f, Entry{Term: "Kubernetes", Aliases: []string{"k8s"}, Enabled: true}, baseTime)
	AddEntry(&f, Entry{Term: "EchoGo", Context: "语音工具", Enabled: true}, baseTime)
	AddEntry(&f, Entry{Term: "Off", Enabled: false}, baseTime)
	if got := FilterEntries(f, DefaultGroupID, "", "term"); len(got) != 1 || got[0].Term != "EchoGo" {
		t.Errorf("term filter = %+v", got)
	}
	if got := FilterEntries(f, DefaultGroupID, "", "correction"); len(got) != 1 || got[0].Term != "Kubernetes" {
		t.Errorf("correction filter = %+v", got)
	}
	if got := FilterEntries(f, DefaultGroupID, "语音", ""); len(got) != 1 || got[0].Term != "EchoGo" {
		t.Errorf("search = %+v", got)
	}
	if got := FilterEntries(f, DefaultGroupID, "", "disabled"); len(got) != 1 || got[0].Term != "Off" {
		t.Errorf("disabled filter = %+v", got)
	}
}
