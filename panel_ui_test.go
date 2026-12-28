package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPanelStatusSuccess(t *testing.T) {
	success := []string{
		"已粘贴到前台应用",
		"已复制到剪贴板（授予辅助功能权限后可自动粘贴）",
		"已复制上次结果",
		"完成",
		"  已粘贴到前台应用  ",
	}
	for _, status := range success {
		if !panelStatusSuccess(status) {
			t.Errorf("panelStatusSuccess(%q) = false", status)
		}
	}
	neutral := []string{"", "就绪", "正在录音…再按一次快捷键结束", "正在识别…", "已取消"}
	for _, status := range neutral {
		if panelStatusSuccess(status) {
			t.Errorf("panelStatusSuccess(%q) = true", status)
		}
	}
}

func TestPanelIdleContentAndLayout(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.LLM.Enabled = true
	cfg.Hotkey = "f12"
	cfg.CancelHotkey = "escape"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl := newController(cx, cfg)
		ctl.status.Set("已粘贴到前台应用")
		ctl.last.Set("你先画圆形啊！")
		return ctl.panelView(cx)
	}, nsgotest.Size(420, 356), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	if got := app.Find("id:phase").Text; got != "空闲" {
		t.Errorf("phase = %q", got)
	}
	if got := app.Find("id:status").Text; got != "已粘贴到前台应用" {
		t.Errorf("status = %q", got)
	}
	if got := app.Find("id:last").Text; got != "你先画圆形啊！" {
		t.Errorf("last = %q", got)
	}
	if !app.Exists("text:上次听写") {
		t.Error("missing latest-result label")
	}
	for _, id := range []string{"start", "copy", "open-settings", "accessibility"} {
		if !app.Exists("id:" + id) {
			t.Errorf("missing button id:%s", id)
		}
	}
	for _, text := range []string{"开始录音", "复制上次", "打开设置", "辅助功能权限", "F12", "Esc", "按一次开始，再按一次结束并粘贴"} {
		if !app.Exists("text:" + text) {
			t.Errorf("missing text:%s", text)
		}
	}
	for _, id := range []string{"stop", "cancel", "live", "warn"} {
		if app.Exists("id:" + id) {
			t.Errorf("unexpected active element id:%s", id)
		}
	}

	start := app.Find("id:start").Bounds()
	if start.Size.Width != 380 || start.Size.Height != 56 {
		t.Errorf("start button = %.0fx%.0f, want 380x56", start.Size.Width, start.Size.Height)
	}
	for _, id := range []string{"copy", "open-settings", "accessibility"} {
		bounds := app.Find("id:" + id).Bounds()
		if bounds.Size.Height != 42 {
			t.Errorf("%s height = %.0f, want 42", id, bounds.Size.Height)
		}
		if bounds.Origin.X+bounds.Size.Width > 400 {
			t.Errorf("%s overflows panel: %.0f..%.0f", id, bounds.Origin.X, bounds.Origin.X+bounds.Size.Width)
		}
	}
}

func TestPanelKeepsFixedContentWidth(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.LLM.Enabled = true
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl := newController(cx, cfg)
		return ctl.panelView(cx)
	}, nsgotest.Size(320, 480), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	start := app.Find("id:start").Bounds()
	if start.Size.Width != 380 || start.Size.Height != 56 {
		t.Errorf("start button = %.0fx%.0f, want 380x56", start.Size.Width, start.Size.Height)
	}
	for _, id := range []string{"copy", "open-settings", "accessibility"} {
		bounds := app.Find("id:" + id).Bounds()
		if bounds.Origin.X+bounds.Size.Width > 400 {
			t.Errorf("%s overflows 420pt panel: %.0f..%.0f", id, bounds.Origin.X, bounds.Origin.X+bounds.Size.Width)
		}
	}
}

func TestPanelActiveStatesAndCancel(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.LLM.Enabled = true
	cfg.Hotkey = "f12"
	cfg.CancelHotkey = "escape"
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.status.Set("已粘贴到前台应用")
		ctl.last.Set("你先画圆形啊！")
		return ctl.panelView(cx)
	}, nsgotest.Size(420, 480), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	app.Post(func() {
		ctl.phase.Set(phaseRecording)
		ctl.status.Set("正在录音…再按一次快捷键结束")
		ctl.partial.Set("今天下午把本地识别的链路跑通了")
	})
	app.WaitFor("id:stop", 2*time.Second)
	if !app.Exists("id:cancel") || app.Exists("id:start") {
		t.Fatal("recording should show stop and cancel, not start")
	}
	if got := app.Find("id:live").Text; got != "今天下午把本地识别的链路跑通了" {
		t.Errorf("live = %q", got)
	}
	if got := app.Find("id:last").Text; got != "你先画圆形啊！" {
		t.Errorf("previous last = %q", got)
	}
	if !app.Exists("text:上次结果") || !app.Exists("text:本次听写") {
		t.Error("recording should label live and previous results")
	}
	if got := app.Find("id:phase").Text; got != "录音中" {
		t.Errorf("phase = %q", got)
	}

	app.Post(func() {
		ctl.phase.Set(phaseProcessing)
		ctl.status.Set("正在整理…")
	})
	app.WaitFor("text:本地识别中…", 2*time.Second)
	if app.Exists("id:stop") || !app.Exists("id:cancel") {
		t.Fatal("processing should show cancel and hide stop")
	}
	if got := app.Find("id:phase").Text; got != "识别中" {
		t.Errorf("phase = %q", got)
	}

	app.Press("id:cancel")
	app.WaitFor("id:start", 2*time.Second)
	if !app.Exists("id:warn") || !strings.Contains(app.Find("id:warn").Text, "已取消") {
		t.Fatal("cancel should show warning")
	}
	if app.Exists("id:live") || app.Exists("id:cancel") {
		t.Fatal("idle after cancel should hide live and cancel")
	}
	if got := app.Find("id:last").Text; got != "你先画圆形啊！" {
		t.Errorf("last after cancel = %q", got)
	}
	if got := app.Find("id:phase").Text; got != "空闲" {
		t.Errorf("phase after cancel = %q", got)
	}
}

func TestPanelEmptyResultAndShortcuts(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.LLM.Enabled = true
	cfg.Hotkey = ""
	cfg.CancelHotkey = ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl := newController(cx, cfg)
		return ctl.panelView(cx)
	}, nsgotest.Size(420, 480), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	if got := app.Find("id:last").Text; got != "尚无结果" {
		t.Errorf("empty last = %q", got)
	}
	if app.Exists("text:F12") || app.Exists("text:Esc") {
		t.Error("empty shortcuts should not render keycaps")
	}
}
