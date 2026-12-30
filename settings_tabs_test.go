package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/microphone"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/config"
	"echogo/internal/dict"
	"echogo/internal/history"
)

func TestNormalizeSettingsTab(t *testing.T) {
	cases := map[string]string{
		"":        settingsTabASR,
		"asr":     settingsTabASR,
		"general": settingsTabGeneral,
		"polish":  settingsTabPolish,
		"dict":    settingsTabDict,
		"history": settingsTabHistory,
		"other":   settingsTabASR,
	}
	for in, want := range cases {
		if got := normalizeSettingsTab(in); got != want {
			t.Errorf("normalizeSettingsTab(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSettingsTabNavigationAndPages(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.LLM.Enabled = true
	cfg.Hotkey = "f12"
	cfg.CancelHotkey = "escape"
	cfg.PasteLastHotkey = "ctrl+alt+v"
	cfg.InputDevice = "mic-1"
	cfg.SilenceAutoStopSeconds = 60
	historyPath := filepath.Join(dir, "history", "entries.jsonl")
	done := history.Entry{Time: time.Now().Format(time.RFC3339), Raw: "你先画圆形啊！", Final: "你先画圆形啊！"}
	failed := history.Entry{Time: time.Now().Add(-time.Hour).Format(time.RFC3339), WAV: "/tmp/a.wav", Status: history.StatusFailed, Error: "本地模型未就绪"}
	if err := history.Append(historyPath, done); err != nil {
		t.Fatal(err)
	}
	if err := history.Append(historyPath, failed); err != nil {
		t.Fatal(err)
	}
	entries := history.List(historyPath)
	doneID, failedID := entries[0].ID, entries[1].ID

	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.micDevices = []microphone.Device{{ID: "mic-1", Name: "MacBook 麦克风"}}
		return ctl.settingsView(cx)
	}, nsgotest.Size(settingsWidth, settingsHeight), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	app.WaitFor("id:settings-page-asr", 2*time.Second)
	if !app.Exists("id:settings-engine-qwen") || !app.Exists("id:settings-engine-tiny") {
		t.Fatal("ASR engine cards missing on default tab")
	}

	app.Press("id:settings-tab-general")
	app.WaitFor("id:settings-page-general", 2*time.Second)
	if !app.Exists("id:settings-general-hotkey >> text:F12") {
		t.Error("hotkey F12 missing")
	}
	if !app.Exists("id:settings-general-cancel >> text:Esc") {
		t.Error("cancel key Esc missing")
	}
	for _, key := range []string{"⌃", "⌥", "V"} {
		if !app.Exists("id:settings-general-paste >> text:" + key) {
			t.Errorf("paste key %q missing", key)
		}
	}
	if got := app.Find("id:settings-general-device").Text; got != "MacBook 麦克风" {
		t.Errorf("device = %q", got)
	}
	if got := app.Find("id:settings-general-silence").Text; got != "60 秒" {
		t.Errorf("silence = %q", got)
	}
	if got := app.Find("id:settings-footmeta").Text; !strings.Contains(got, "config.json") {
		t.Errorf("general footmeta = %q", got)
	}

	app.Press("id:settings-tab-polish")
	app.WaitFor("id:settings-page-polish", 2*time.Second)
	if got := app.Find("id:settings-polish-model").Text; got != cfg.LLM.Model {
		t.Errorf("model = %q", got)
	}
	if got := app.Find("id:settings-polish-baseurl").Text; !strings.Contains(got, "opencode.ai") {
		t.Errorf("base url = %q", got)
	}
	if got := app.Find("id:settings-polish-minchars").Text; got != "1 个字符" {
		t.Errorf("min chars = %q", got)
	}
	if got := app.Find("id:settings-polish-timeout").Text; got != "120 秒" {
		t.Errorf("timeout = %q", got)
	}
	app.Press("id:settings-polish-toggle")
	app.WaitUntil(2*time.Second, func() bool {
		return !ctl.cfg.LLM.Enabled && app.Exists("id:settings-notice") && strings.Contains(app.Find("id:settings-notice").Text, "已关闭润色")
	})
	saved, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.LLM.Enabled {
		t.Error("LLM.Enabled should be saved as false")
	}
	app.Press("id:settings-polish-toggle")
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.cfg.LLM.Enabled && app.Exists("id:settings-notice") && strings.Contains(app.Find("id:settings-notice").Text, "已开启润色")
	})

	app.Post(func() {
		_, _ = ctl.dictStore.Update(func(f *dict.File) error {
			_, err := dict.AddEntry(f, dict.Entry{
				GroupID: dict.DefaultGroupID, Term: "EchoGo", Aliases: []string{"echo go"},
				Context: "应用名", Weight: 5, Enabled: true,
			}, time.Now())
			return err
		})
	})
	app.WaitUntil(2*time.Second, func() bool { return len(ctl.dictStore.Snapshot().Entries) == 1 })
	entryID := ctl.dictStore.Snapshot().Entries[0].ID

	app.Press("id:settings-tab-dict")
	app.WaitFor("id:settings-page-dict", 2*time.Second)
	if got := app.Find("id:settings-dict-stat-entries").Text; got != "1" {
		t.Errorf("dict entries stat = %q", got)
	}
	if !app.Exists("id:settings-dict-entry-" + entryID) {
		t.Error("dictionary entry row missing")
	}
	if !app.Exists("text:EchoGo") || !app.Exists("text:权重 5") {
		t.Error("dictionary entry details missing")
	}

	app.Post(ctl.bumpHistory)
	app.Press("id:settings-tab-history")
	app.WaitFor("id:settings-page-history", 2*time.Second)
	if got := app.Find("id:settings-history-stat-week").Text; got != "2" {
		t.Errorf("week stat = %q", got)
	}
	if got := app.Find("id:settings-history-stat-failed").Text; got != "1" {
		t.Errorf("failed stat = %q", got)
	}
	if !app.Exists("id:settings-history-entry-" + doneID) {
		t.Error("done history row missing")
	}
	if !app.Exists("id:settings-history-entry-" + failedID) {
		t.Error("failed history row missing")
	}
	if got := app.Find("id:settings-footmeta").Text; !strings.Contains(got, "recordings") {
		t.Errorf("history footmeta = %q", got)
	}

	app.Press("id:settings-tab-asr")
	app.WaitFor("id:settings-page-asr", 2*time.Second)
	if !app.Exists("id:settings-engine-qwen") {
		t.Error("ASR tab did not restore engine selection")
	}
}

func TestSettingsEmptyDictionaryAndHistory(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.LLM.Enabled = true
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.settingsView(cx)
	}, nsgotest.Size(settingsWidth, settingsHeight), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	app.Press("id:settings-tab-dict")
	app.WaitFor("id:settings-page-dict", 2*time.Second)
	if !app.Exists("text:还没有词条") {
		t.Error("empty dictionary state missing")
	}
	app.Press("id:settings-tab-history")
	app.WaitFor("id:settings-page-history", 2*time.Second)
	if !app.Exists("text:还没有历史记录") {
		t.Error("empty history state missing")
	}
	if got := app.Find("id:settings-history-stat-week").Text; got != "0" {
		t.Errorf("empty week stat = %q", got)
	}
}
