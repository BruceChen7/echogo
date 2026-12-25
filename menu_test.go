package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/microphone"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/config"
	"echogo/internal/dict"
	"echogo/internal/history"
	"echogo/internal/menubar"
	"echogo/internal/paste"
)

func findDesktopMenu(items []desktop.MenuItem, label string) (desktop.MenuItem, bool) {
	for _, it := range items {
		if it.Label == label {
			return it, true
		}
		if got, ok := findDesktopMenu(it.Items, label); ok {
			return got, true
		}
	}
	return desktop.MenuItem{}, false
}

func TestMenuStateAndActions(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.InputDevice = "old"
	var (
		ctl    *Controller
		copied string
		pasted string
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.probeReadiness = func() string { return "" }
		ctl.accessTrusted = func() bool { return true }
		ctl.copyFn = func(s string) error { copied = s; return nil }
		ctl.pasteFn = func(text string, pid int, delay time.Duration) (paste.Outcome, error) {
			pasted = text
			return paste.Pasted, nil
		}
		ctl.micDevices = []microphone.Device{{ID: "m1", Name: "Mic A", Default: true}, {ID: "m2", Name: "Mic B"}}
		ctl.inputMu.Lock()
		ctl.inputDevice = "m1"
		ctl.inputMu.Unlock()
		ctl.refreshRecent()
		ctl.refreshReadiness()
		return ctl.panelView(cx)
	})
	historyPath := filepath.Join(dir, "history", "entries.jsonl")
	now := time.Now()
	for i, text := range []string{"最早的结果", "第二个结果", "第三个结果", "最新的结果"} {
		_ = history.Append(historyPath, history.Entry{
			Time:  time.Date(now.Year(), now.Month(), now.Day(), 10, i, 0, 0, now.Location()).Format(time.RFC3339),
			Final: text,
		})
	}
	app.Post(ctl.bumpHistory)
	app.WaitUntil(2*time.Second, func() bool {
		s := ctl.menuState()
		return len(s.Recent) == 3 && s.Recent[0].Preview == "最新的结果"
	})
	state := ctl.menuState()
	if state.ActiveMicID != "m1" || len(state.Microphones) != 2 || state.AccessTrusted != true || state.ReadinessMessage != "" {
		t.Errorf("state = %+v", state)
	}
	if state.PasteLastHotkey != "ctrl+alt+v" || state.Hotkey != "alt+space" {
		t.Errorf("shortcuts = %+v", state)
	}
	if state.Recent[0].When != "10:03" || state.Recent[2].Preview != "第二个结果" {
		t.Errorf("recent = %+v", state.Recent)
	}

	menu := ctl.trayMenu()
	quit, ok := findDesktopMenu(menu, "退出 EchoGo")
	if !ok || quit.Role != desktop.MenuQuit || quit.Shortcut != "mod+q" {
		t.Errorf("quit item = %+v ok=%v", quit, ok)
	}
	settingsItem, ok := findDesktopMenu(menu, "打开设置…")
	if !ok || settingsItem.OnSelect == nil || settingsItem.Shortcut != "mod+," {
		t.Errorf("settings item = %+v ok=%v", settingsItem, ok)
	}
	micToggle, ok := findDesktopMenu(menu, "Mic A")
	if !ok || !micToggle.Checked || !micToggle.Radio {
		t.Errorf("mic item = %+v ok=%v", micToggle, ok)
	}

	latestID := ctl.recent[0].ID
	app.Post(func() { ctl.runMenuAction(menubar.CopyRecentID(latestID)) })
	app.WaitUntil(2*time.Second, func() bool { return copied == "最新的结果" })
	app.Post(ctl.pasteLastResult)
	app.WaitUntil(2*time.Second, func() bool { return pasted == "最新的结果" })

	app.Post(func() { ctl.runMenuAction(menubar.MicrophoneID("m2")) })
	app.WaitUntil(2*time.Second, func() bool { return ctl.currentInputDevice() == "m2" })
	saved, err := config.Load()
	if err != nil || saved.InputDevice != "m2" {
		t.Errorf("saved inputDevice = %q err=%v", saved.InputDevice, err)
	}

	app.Post(func() {
		_, _ = ctl.dictStore.Update(func(f *dict.File) error {
			g, err := dict.AddGroup(f, "工作", time.Now())
			if err != nil {
				return err
			}
			return dict.SetActiveGroup(f, g.ID)
		})
	})
	app.WaitUntil(2*time.Second, func() bool {
		snap := ctl.dictStore.Snapshot()
		return len(snap.Groups) == 2 && snap.ActiveGroupID != dict.DefaultGroupID
	})
	workID := ctl.dictStore.Snapshot().Groups[1].ID
	app.Post(func() { ctl.runMenuAction(menubar.DictGroupID(dict.DefaultGroupID)) })
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.dictStore.Snapshot().ActiveGroupID == dict.DefaultGroupID
	})
	app.Post(func() { ctl.runMenuAction(menubar.DictGroupID(workID)) })
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.dictStore.Snapshot().ActiveGroupID == workID
	})

	ctl.probeReadiness = func() string { return "找不到 Qwen3-ASR 本地模型" }
	app.Post(ctl.refreshReadiness)
	app.WaitUntil(2*time.Second, func() bool { return ctl.menuState().ReadinessMessage != "" })
	badMenu := ctl.trayMenu()
	startItem, ok := findDesktopMenu(badMenu, "开始听写")
	if !ok || !startItem.Disabled {
		t.Errorf("start should be disabled when not ready: %+v ok=%v", startItem, ok)
	}
	if warn, ok := findDesktopMenu(badMenu, "本地识别不可用：找不到 Qwen3-ASR 本地模型"); !ok || !warn.Disabled {
		t.Errorf("missing readiness warning: %+v ok=%v", warn, ok)
	}
	ctl.probeReadiness = func() string { return "" }
	app.Post(func() { ctl.runMenuAction(menubar.IDRecheckRuntime) })
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.menuState().ReadinessMessage == "" && ctl.menuState().Status == "本地识别可用"
	})

	ctl.accessTrusted = func() bool { return false }
	app.Post(func() { ctl.status.Set("就绪") })
	warnMenu := ctl.trayMenu()
	if warn, ok := findDesktopMenu(warnMenu, "辅助功能未授权：结果只会复制到剪贴板"); !ok || !warn.Disabled {
		t.Errorf("missing accessibility warning: %+v ok=%v", warn, ok)
	}
	if fix, ok := findDesktopMenu(warnMenu, "去系统设置授权…"); !ok || fix.OnSelect == nil {
		t.Errorf("missing fix accessibility: %+v ok=%v", fix, ok)
	}
	if item, ok := findDesktopMenu(warnMenu, "打开词典…"); !ok || item.OnSelect == nil {
		t.Errorf("missing open dictionary: %+v ok=%v", item, ok)
	}
}
