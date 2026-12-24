package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/dict"
)

func TestDictionaryViewAddEditToggleDelete(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.pickImport = func(done func(string, []byte, error)) { done("", nil, nil) }
		ctl.saveExport = func(string, []byte, func(bool, string, error)) {}
		return ctl.dictView()
	}, nsgotest.Size(960, 680))
	if ctl.dictStore == nil {
		t.Fatal("dict store missing")
	}
	app.WaitFor("text:还没有词条", 2*time.Second)

	app.Press("id:dict-add")
	app.WaitFor("id:dict-editor-term", 2*time.Second)
	app.Type("id:dict-editor-term", "Kubernetes")
	app.Type("id:dict-editor-aliases", "k8s, kube")
	app.Type("id:dict-editor-context", "容器编排平台")
	app.Press("id:dict-editor-weight-5")
	app.Press("id:dict-editor-save")
	app.WaitUntil(2*time.Second, func() bool {
		return strings.Contains(app.Find("id:dict-notice").Text, "已保存")
	})
	f := ctl.dictStore.Snapshot()
	if len(f.Entries) != 1 || f.Entries[0].Term != "Kubernetes" || len(f.Entries[0].Aliases) != 2 || f.Entries[0].Weight != 5 || f.Entries[0].Context != "容器编排平台" {
		t.Fatalf("entry = %+v", f.Entries)
	}
	entryID := f.Entries[0].ID

	app.Press("id:dict-edit-" + entryID)
	app.WaitFor("id:dict-editor-term", 2*time.Second)
	app.Clear("id:dict-editor-term")
	app.Type("id:dict-editor-term", "Kubernetes 2")
	app.Press("id:dict-editor-save")
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.dictStore.Snapshot().Entries[0].Term == "Kubernetes 2"
	})

	app.Press("id:dict-toggle-" + entryID)
	app.WaitUntil(2*time.Second, func() bool { return !ctl.dictStore.Snapshot().Entries[0].Enabled })
	if got := dict.RecognitionHint(ctl.dictStore.Snapshot(), dict.DefaultGroupID); got != "" {
		t.Errorf("disabled entry hint = %q", got)
	}

	app.Press("id:dict-delete-" + entryID)
	app.WaitFor("id:dict-confirm-yes", 2*time.Second)
	app.Press("id:dict-confirm-yes")
	app.WaitUntil(2*time.Second, func() bool { return len(ctl.dictStore.Snapshot().Entries) == 0 })
	if got := app.Find("id:dict-notice").Text; !strings.Contains(got, "已删除") {
		t.Errorf("notice = %q", got)
	}
}

func TestDictionarySuggestionsImportExportAndGroups(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.pickImport = func(done func(string, []byte, error)) { done("", nil, nil) }
		ctl.saveExport = func(string, []byte, func(bool, string, error)) {}
		return ctl.dictView()
	}, nsgotest.Size(960, 680))
	app.WaitFor("text:还没有词条", 2*time.Second)

	s, _ := dict.SuggestionFromEdit("今天用凡奇跑了一遍", "今天用繁齐跑了一遍")
	if _, err := ctl.dictStore.Update(func(f *dict.File) error {
		dict.ProposeSuggestion(f, s, dict.DefaultGroupID, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("id:dict-suggestions", 2*time.Second)
	app.Press("id:dict-suggest-accept-0")
	app.WaitUntil(2*time.Second, func() bool { return len(ctl.dictStore.Snapshot().Entries) == 1 })
	e := ctl.dictStore.Snapshot().Entries[0]
	if e.Term != "繁齐" || len(e.Aliases) != 1 || e.Aliases[0] != "凡奇" {
		t.Errorf("accepted entry = %+v", e)
	}

	app.Press("id:dict-group-new")
	app.WaitFor("id:dict-group-name", 2*time.Second)
	app.Type("id:dict-group-name", "工作")
	app.Press("id:dict-group-save")
	app.WaitUntil(2*time.Second, func() bool {
		f := ctl.dictStore.Snapshot()
		return f.ActiveGroupID != dict.DefaultGroupID && len(f.Groups) == 2
	})

	ctl.pickImport = func(done func(string, []byte, error)) {
		done("terms.csv", []byte("term,aliases,context,weight,enabled\nEchoGo,echo go,语音输入,4,true\nMOSS,,,3,true\n"), nil)
	}
	app.Press("id:dict-import")
	app.WaitFor("id:dict-import-confirm", 2*time.Second)
	if got := app.Find("id:dict-import-summary").Text; !strings.Contains(got, "新增 2") {
		t.Errorf("import summary = %q", got)
	}
	app.Press("id:dict-import-confirm")
	app.WaitUntil(2*time.Second, func() bool {
		f := ctl.dictStore.Snapshot()
		return len(dict.FilterEntries(f, f.ActiveGroupID, "", "")) == 2
	})

	var exportedName string
	var exported []byte
	ctl.saveExport = func(name string, data []byte, done func(bool, string, error)) {
		exportedName, exported = name, data
		done(true, "/tmp/"+name, nil)
	}
	app.Press("id:dict-export")
	app.WaitUntil(2*time.Second, func() bool {
		return exportedName != "" && app.Exists("id:dict-notice")
	})
	if !strings.Contains(exportedName, "工作") || !strings.Contains(string(exported), "EchoGo") {
		t.Errorf("exported name=%q data=%q", exportedName, exported)
	}
}

func TestDictionaryEditRejectsDuplicate(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.dictView()
	}, nsgotest.Size(960, 680))
	app.WaitFor("text:还没有词条", 2*time.Second)
	app.Press("id:dict-add")
	app.Type("id:dict-editor-term", "Alpha")
	app.Press("id:dict-editor-save")
	app.WaitUntil(2*time.Second, func() bool { return len(ctl.dictStore.Snapshot().Entries) == 1 })
	app.Press("id:dict-add")
	app.Type("id:dict-editor-term", "alpha")
	app.Press("id:dict-editor-save")
	app.WaitFor("id:dict-editor-err", 2*time.Second)
	if got := app.Find("id:dict-editor-err").Text; !strings.Contains(got, "已有词条") {
		t.Errorf("err = %q", got)
	}
	if len(ctl.dictStore.Snapshot().Entries) != 1 {
		t.Errorf("entries changed")
	}
}
