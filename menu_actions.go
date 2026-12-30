package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/microphone"

	"echogo/internal/config"
	"echogo/internal/history"
	"echogo/internal/menubar"
	"echogo/internal/omni"
	"echogo/internal/paste"
	"echogo/internal/tinyasr"
)

func pasteLastKey(key string) string {
	key = strings.TrimSpace(key)
	switch strings.ToLower(key) {
	case "", "off", "none":
		return ""
	}
	return key
}

func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d / time.Second)
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func (c *Controller) currentInputDevice() string {
	c.inputMu.RLock()
	defer c.inputMu.RUnlock()
	return c.inputDevice
}

func (c *Controller) refreshMicDevices() {
	devs := microphone.Devices()
	c.micDevices = append([]microphone.Device(nil), devs...)
}

func (c *Controller) ensureMicDevices() {
	if c.micDevices != nil {
		return
	}
	c.micOnce.Do(func() {
		c.refreshMicDevices()
		stop := microphone.WatchDevices(func() {
			c.post(c.refreshMicDevices)
		})
		if c.app != nil {
			c.app.Cleanup(stop)
		}
	})
}

func (c *Controller) defaultReadiness() string {
	return c.readinessFor(c.currentASRProvider())
}

func (c *Controller) readinessFor(provider string) string {
	if normalizeASRProvider(provider) == config.ASRProviderTinyASR {
		if _, err := tinyasr.LocateHelper(); err != nil {
			return "找不到 TinyASR 组件（运行 make tinyasr 安装）"
		}
		if !tinyasr.ModelsReady() {
			return "TinyASR 中文模型尚未下载"
		}
		return ""
	}
	cfg := omni.Config{
		RuntimeDir: c.cfg.ASR.RuntimeDir,
		ServerPath: c.cfg.ASR.ServerPath,
		ModelDir:   c.cfg.ASR.ModelDir,
	}
	if _, err := omni.LocateServer(cfg); err != nil {
		return "找不到本地识别运行时"
	}
	if _, err := omni.LocateModel(cfg); err != nil {
		return "找不到 Qwen3-ASR 本地模型"
	}
	return ""
}

func (c *Controller) refreshReadiness() {
	probe := c.probeReadiness
	if probe == nil {
		probe = c.defaultReadiness
	}
	c.readiness = probe()
}

func (c *Controller) refreshRecent() {
	entries := history.List(c.historyPath)
	c.recent = history.RecentResults(entries, 3, time.Now())
}

func (c *Controller) ensureRecent() {
	if c.recent == nil {
		c.refreshRecent()
	}
}

func (c *Controller) setMicrophone(id string) {
	c.inputMu.Lock()
	c.inputDevice = id
	c.inputMu.Unlock()
	cfg := c.cfg
	cfg.InputDevice = id
	if err := config.Save(c.cfgPath, cfg); err != nil {
		c.warn.Set("保存麦克风设置失败：" + err.Error())
		return
	}
	c.cfg = cfg
	c.status.Set("麦克风已切换")
}

func (c *Controller) menuState() menubar.State {
	c.ensureMicDevices()
	c.ensureRecent()
	phase := c.phase.Get()
	now := time.Now()
	elapsed := ""
	if phase == phaseRecording && !c.startedAt.IsZero() {
		elapsed = formatElapsed(now.Sub(c.startedAt))
	} else if phase == phaseProcessing && !c.processingAt.IsZero() {
		elapsed = formatElapsed(now.Sub(c.processingAt))
	}
	live := ""
	if phase == phaseRecording {
		live = history.Preview(c.partial.Get(), 22)
	}
	recent := make([]menubar.Result, 0, len(c.recent))
	for _, r := range c.recent {
		recent = append(recent, menubar.Result{ID: r.ID, Preview: r.Preview, When: r.Time})
	}
	var groups []menubar.Group
	var activeGroup string
	if c.dictStore != nil {
		snap := c.readOnlyDictSnapshot()
		activeGroup = snap.ActiveGroupID
		for _, g := range snap.Groups {
			count := 0
			for _, e := range snap.Entries {
				if e.GroupID == g.ID {
					count++
				}
			}
			groups = append(groups, menubar.Group{ID: g.ID, Name: g.Name, Count: count})
		}
	}
	var mics []menubar.Microphone
	for _, d := range c.micDevices {
		mics = append(mics, menubar.Microphone{ID: d.ID, Name: d.Name})
	}
	trusted := false
	if c.accessTrusted != nil {
		trusted = c.accessTrusted()
	}
	return menubar.State{
		Phase:            phase,
		Status:           c.status.Get(),
		Elapsed:          elapsed,
		LivePreview:      live,
		Recent:           recent,
		Groups:           groups,
		ActiveGroupID:    activeGroup,
		Microphones:      mics,
		ActiveMicID:      c.currentInputDevice(),
		AccessTrusted:    trusted,
		ReadinessMessage: c.readiness,
		Hotkey:           c.cfg.Hotkey,
		CancelHotkey:     c.cfg.CancelHotkey,
		PasteLastHotkey:  pasteLastKey(c.cfg.PasteLastHotkey),
	}
}

func (c *Controller) toDesktopMenu(items []menubar.Item) []desktop.MenuItem {
	out := make([]desktop.MenuItem, 0, len(items))
	for _, it := range items {
		if it.Separator {
			out = append(out, desktop.MenuItem{Separator: true})
			continue
		}
		d := desktop.MenuItem{
			Label:    it.Label,
			Shortcut: it.Shortcut,
			Disabled: it.Disabled,
			Checked:  it.Checked,
			Radio:    it.Radio,
		}
		if len(it.Items) > 0 {
			d.Items = c.toDesktopMenu(it.Items)
		} else if it.ID != "" && !it.Disabled {
			id := it.ID
			if id == menubar.IDQuit {
				d.Role = desktop.MenuQuit
			} else {
				d.OnSelect = func() { c.runMenuAction(id) }
			}
		}
		out = append(out, d)
	}
	return out
}

func (c *Controller) runMenuAction(id string) {
	switch id {
	case menubar.IDToggle:
		c.Toggle()
	case menubar.IDCancel:
		c.Cancel()
	case menubar.IDPasteLast:
		c.pasteLastResult()
	case menubar.IDOpenHistory:
		c.openHistoryWindow()
	case menubar.IDAddTerm:
		c.dictStartNew("")
	case menubar.IDOpenDict, menubar.IDManageGroups:
		c.openDictionaryWindow()
	case menubar.IDNewGroup:
		c.dictOpenGroupDialog("new", "")
		c.openDictionaryWindow()
	case menubar.IDRefreshMic:
		c.refreshMicDevices()
	case menubar.IDFixAccessibility:
		c.guideAccessibility()
	case menubar.IDOpenReadiness, menubar.IDOpenSettings:
		c.openSettings()
	case menubar.IDRecheckRuntime:
		c.recheckReadiness()
	default:
		switch {
		case strings.HasPrefix(id, "copy-recent:"):
			c.copyRecent(strings.TrimPrefix(id, "copy-recent:"))
		case strings.HasPrefix(id, "dict-group:"):
			c.dictSelectGroup(strings.TrimPrefix(id, "dict-group:"))
		case strings.HasPrefix(id, "mic:"):
			c.setMicrophone(strings.TrimPrefix(id, "mic:"))
		}
	}
}

func (c *Controller) recheckReadiness() {
	c.refreshReadiness()
	if c.readiness == "" {
		c.warn.Set("")
		c.status.Set("本地识别可用")
	} else {
		c.warn.Set("本地识别不可用：" + c.readiness)
	}
}

func (c *Controller) copyRecent(id string) {
	for _, r := range c.recent {
		if r.ID != id {
			continue
		}
		if c.copyFn != nil {
			if err := c.copyFn(r.Full); err != nil {
				c.warn.Set("复制失败：" + err.Error())
				return
			}
		}
		c.status.Set("已复制最近结果")
		return
	}
}

func (c *Controller) pasteLastResult() {
	c.ensureRecent()
	if len(c.recent) == 0 {
		c.status.Set("没有可粘贴的上次结果")
		return
	}
	text := c.recent[0].Full
	pid := 0
	if desktop.CanReadFrontmostApp(c.app) {
		pid = desktop.FrontmostApp(c.app).PID
	}
	delay := time.Duration(c.cfg.PasteRestoreDelayMs) * time.Millisecond
	c.last.Set(text)
	go func() {
		outcome, err := c.pasteFn(text, pid, delay)
		c.post(func() {
			if err != nil {
				c.warn.Set("粘贴失败：" + err.Error())
				return
			}
			c.status.Set(outcomeText(outcome))
			if outcome != paste.Pasted {
				c.warn.Set(outcomeText(outcome))
			}
		})
	}()
}
