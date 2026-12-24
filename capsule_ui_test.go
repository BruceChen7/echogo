package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/omni"
	"echogo/internal/paste"
)

func TestFormatPillKey(t *testing.T) {
	cases := map[string]string{
		"":               "",
		"f12":            "F12",
		"F12":            "F12",
		"escape":         "Esc",
		"alt+space":      "⌥Space",
		"ctrl+shift+a":   "⌃⇧A",
		"mod+k":          "⌘K",
		"cmd+alt+delete": "⌘⌥⌦",
	}
	for in, want := range cases {
		if got := formatPillKey(in); got != want {
			t.Errorf("formatPillKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTailForPillKeepsNewestText(t *testing.T) {
	if got := tailForPill("  今天试一下  ", 190); got != "今天试一下" {
		t.Errorf("short text = %q", got)
	}
	full := "今天下午把本地识别的链路跑通了，Voxt 负责识别，DeepSeek 负责润色。"
	got := tailForPill(full, 100)
	if got == "" || got == full || !strings.HasSuffix(full, got) {
		t.Fatalf("tail = %q", got)
	}
	var width float32
	for _, r := range got {
		width += pillRuneWidth(r)
	}
	if width > 100 {
		t.Errorf("tail width = %v > 100 (%q)", width, got)
	}
	if got := tailForPill("abcdefghij", 30); got != "hij" {
		t.Errorf("ascii tail = %q", got)
	}
}

func TestPillTextBudget(t *testing.T) {
	f12 := pillTextBudget("F12", "Esc")
	alt := pillTextBudget("⌥Space", "Esc")
	if f12 < 170 || f12 > 190 {
		t.Errorf("F12 budget = %v", f12)
	}
	if alt >= f12 || alt < 140 {
		t.Errorf("alt budget = %v (F12 %v)", alt, f12)
	}
}

func TestCapsuleSpeechTrimsWhitespace(t *testing.T) {
	if got := capsuleSpeech(" \n\t "); got != "" {
		t.Errorf("whitespace speech = %q", got)
	}
	if got := capsuleSpeech("  今天试一下  "); got != "今天试一下" {
		t.Errorf("speech = %q", got)
	}
}

func TestCapsuleDoneLabel(t *testing.T) {
	cases := map[paste.Outcome]string{
		paste.Pasted:                   "已粘贴到前台应用",
		paste.CopiedNeedsAccessibility: "已复制到剪贴板",
		paste.CopiedTargetChanged:      "已复制到剪贴板",
		paste.Outcome("other"):         "完成",
	}
	for o, want := range cases {
		if got := capsuleDoneLabel(o); got != want {
			t.Errorf("capsuleDoneLabel(%q) = %q, want %q", o, got, want)
		}
	}
}

func TestCapsuleDoneTimerCancelledOnNewState(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.capsuleView(cx)
	})

	app.Post(func() { ctl.setCapsuleState(capsuleState{kind: capsuleRecording}) })
	app.WaitFor("id:capsule", 2*time.Second)
	app.Post(func() { ctl.showCapsuleDone(paste.Pasted) })
	app.WaitFor("id:capsule-done", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:capsule-done-text").Text == "已粘贴到前台应用"
	})

	app.Post(func() { ctl.setCapsuleState(capsuleState{kind: capsuleRecording}) })
	app.WaitUntil(2*time.Second, func() bool {
		return !app.Exists("id:capsule-done") && app.Exists("id:capsule")
	})
	time.Sleep(capsuleDoneLinger + 250*time.Millisecond)
	if !app.Exists("id:capsule") || app.Exists("id:capsule-done") {
		t.Fatalf("stale done timer changed capsule: dark=%v done=%v", app.Exists("id:capsule"), app.Exists("id:capsule-done"))
	}
}

func TestCapsuleLiveThenDoneAndHides(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.Hotkey = "f12"
	cfg.CancelHotkey = "escape"
	finish := make(chan struct{})
	events := make(chan string, 8)
	var ctl *Controller
	var capture *fakeCapture
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture = &fakeCapture{ended: make(chan struct{})}
		ctl.capture = func(_ int, samples func([]int16)) (captureStream, error) {
			capture.mu.Lock()
			capture.samples = samples
			capture.mu.Unlock()
			return capture, nil
		}
		ctl.openLive = func(context.Context, omni.StreamOptions) (liveSession, error) {
			return &blockingLive{events: events, finish: finish, out: "整理好的文本"}, nil
		}
		ctl.pasteFn = func(string, int, time.Duration) (paste.Outcome, error) {
			return paste.CopiedNeedsAccessibility, nil
		}
		return ctl.capsuleView(cx)
	})

	app.Post(ctl.Toggle)
	app.WaitFor("id:capsule", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:capsule-text").Text == "正在聆听…"
	})
	if !app.Exists("text:F12") || !app.Exists("text:Esc") {
		t.Fatalf("key labels missing: F12=%v Esc=%v", app.Exists("text:F12"), app.Exists("text:Esc"))
	}
	app.WaitUntil(2*time.Second, func() bool {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		return capture.samples != nil
	})
	capture.push(make([]int16, 6000))
	events <- "今天试一下，测试"
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:capsule-text").Text == "今天试一下，测试"
	})

	app.Post(ctl.Toggle)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:capsule-text").Text == "正在本地识别…"
	})
	if app.Exists("text:F12") || !app.Exists("text:Esc") {
		t.Fatalf("processing keys: F12=%v Esc=%v", app.Exists("text:F12"), app.Exists("text:Esc"))
	}
	close(finish)
	app.WaitFor("id:capsule-done", 2*time.Second)
	if got := app.Find("id:capsule-done-text").Text; got != "已复制到剪贴板" {
		t.Errorf("done text = %q", got)
	}
	app.WaitUntil(3*time.Second, func() bool {
		return !app.Exists("id:capsule-done") && !app.Exists("id:capsule")
	})
}
