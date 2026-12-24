package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/history"
	"echogo/internal/omni"
	"echogo/internal/paste"
	"echogo/internal/wav"
)

func TestHistoryViewEditSuggestionAndSelection(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var ctl *Controller
	var copied string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.copyFn = func(s string) error { copied = s; return nil }
		return ctl.historyView()
	}, nsgotest.Size(900, 640))
	historyPath := filepath.Join(dir, "history", "entries.jsonl")
	if err := history.Append(historyPath, history.Entry{Time: "2026-12-24T10:24:00+08:00", Raw: "今天用凡奇跑了一遍", Final: "今天用凡奇跑了一遍"}); err != nil {
		t.Fatal(err)
	}
	entry := history.List(historyPath)[0]
	app.Post(func() { ctl.bumpHistory() })
	app.WaitFor("id:hist-entry-"+entry.ID, 2*time.Second)
	app.Press("id:hist-entry-" + entry.ID)
	app.WaitFor("id:hist-final", 2*time.Second)
	app.Press("id:hist-copy")
	app.WaitUntil(2*time.Second, func() bool { return copied == "今天用凡奇跑了一遍" })

	app.Clear("id:hist-final")
	app.Type("id:hist-final", "今天用繁齐跑了一遍")
	app.Press("id:hist-save")
	app.WaitUntil(2*time.Second, func() bool {
		return strings.Contains(app.Find("id:hist-notice").Text, "生成词典建议")
	})
	if got := history.List(historyPath)[0].Final; got != "今天用繁齐跑了一遍" {
		t.Errorf("history final = %q", got)
	}
	f := ctl.dictStore.Snapshot()
	if len(f.Suggestions) != 1 || f.Suggestions[0].Term != "繁齐" || f.Suggestions[0].Heard != "凡奇" {
		t.Errorf("suggestions = %+v", f.Suggestions)
	}

	app.Post(func() { ctl.histSelection.Set("繁齐") })
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:hist-selection") && strings.Contains(app.Find("id:hist-selection").Text, "繁齐")
	})
	app.Press("id:hist-add-dict")
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.dictUI.Get().Editor.Open && ctl.dictTerm.Get() == "繁齐"
	})
}

func TestHistoryViewRetryRepasteDelete(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var ctl *Controller
	var pasted string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.pasteFn = func(text string, pid int, delay time.Duration) (paste.Outcome, error) {
			pasted = text
			return paste.Pasted, nil
		}
		return ctl.historyView()
	}, nsgotest.Size(900, 640))
	historyPath := filepath.Join(dir, "history", "entries.jsonl")
	wavPath := filepath.Join(dir, "recordings", "a.wav")
	if err := os.MkdirAll(filepath.Dir(wavPath), 0o700); err != nil {
		t.Fatal(err)
	}
	w, err := wav.Create(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WritePCM(make([]byte, 3200)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := history.Append(historyPath, history.Entry{Time: "2026-12-24T10:24:00+08:00", Raw: "", Final: "", WAV: wavPath, Status: history.StatusFailed, Error: "本地识别失败"}); err != nil {
		t.Fatal(err)
	}
	entry := history.List(historyPath)[0]
	ctl.retryRecog = func(ctx context.Context, pcm []byte, opts omni.StreamOptions) (string, error) {
		if len(pcm) == 0 {
			return "", errors.New("空音频")
		}
		return "重试识别出来的文本", nil
	}
	app.Post(func() { ctl.bumpHistory() })
	app.WaitFor("id:hist-entry-"+entry.ID, 2*time.Second)
	app.Press("id:hist-entry-" + entry.ID)
	app.WaitFor("id:hist-retry", 2*time.Second)
	app.Press("id:hist-retry")
	app.WaitUntil(3*time.Second, func() bool {
		return strings.Contains(app.Find("id:hist-notice").Text, "重试完成")
	})
	got := history.List(historyPath)[0]
	if got.Status != history.StatusDone || got.Final != "重试识别出来的文本" {
		t.Errorf("retried = %+v", got)
	}
	app.Press("id:hist-repaste")
	app.WaitUntil(2*time.Second, func() bool { return pasted == "重试识别出来的文本" })
	app.Press("id:hist-delete")
	app.WaitFor("id:hist-delete-yes", 2*time.Second)
	app.Press("id:hist-delete-yes")
	app.WaitUntil(2*time.Second, func() bool { return len(history.List(historyPath)) == 0 })
}

func TestHistoryListPagination(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.historyView()
	}, nsgotest.Size(900, 2000))
	historyPath := filepath.Join(dir, "history", "entries.jsonl")
	for i := 0; i < historyPageSize+10; i++ {
		text := fmt.Sprintf("历史记录 %02d", i)
		if err := history.Append(historyPath, history.Entry{
			Time: fmt.Sprintf("2026-12-24T10:%02d:00+08:00", i), Raw: text, Final: text,
		}); err != nil {
			t.Fatal(err)
		}
	}
	entries := history.List(historyPath)
	app.Post(func() { ctl.bumpHistory() })
	app.WaitFor("id:hist-entry-"+entries[len(entries)-1].ID, 2*time.Second)
	if !app.Exists("id:hist-entry-" + entries[10].ID) {
		t.Error("last row of first page missing")
	}
	if app.Exists("id:hist-entry-" + entries[9].ID) {
		t.Error("row beyond first page rendered before 显示更多")
	}
	app.WaitFor("id:hist-more", 2*time.Second)
	app.Press("id:hist-more")
	app.WaitFor("id:hist-entry-"+entries[0].ID, 2*time.Second)
	if app.Exists("id:hist-more") {
		t.Error("hist-more still shown after every match is visible")
	}
	app.Type("id:hist-search", "历史记录")
	app.WaitFor("id:hist-more", 2*time.Second)
	if app.Exists("id:hist-entry-" + entries[0].ID) {
		t.Error("older rows stayed visible after a new search")
	}
}

func TestUTF16Slice(t *testing.T) {
	s := "a😀中b"
	if got := utf16Slice(s, 1, 3); got != "😀" {
		t.Errorf("got %q", got)
	}
	if got := utf16Slice(s, 3, 4); got != "中" {
		t.Errorf("got %q", got)
	}
	if got := utf16Slice(s, -1, 99); got != s {
		t.Errorf("got %q", got)
	}
	if got := utf16Slice(s, 4, 2); got != "" {
		t.Errorf("got %q", got)
	}
}
