package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"echogo/internal/config"
	"echogo/internal/tinyasr"
)

const (
	settingsTabGeneral = "general"
	settingsTabASR     = "asr"
	settingsTabPolish  = "polish"
	settingsTabDict    = "dict"
	settingsTabHistory = "history"
)

type settingsUIState struct {
	Rev      int
	Tab      string
	Selected string
	Busy     bool
	Progress float64
	Notice   string
	Err      bool
}

func normalizeSettingsTab(tab string) string {
	switch tab {
	case settingsTabGeneral, settingsTabASR, settingsTabPolish, settingsTabDict, settingsTabHistory:
		return tab
	default:
		return settingsTabASR
	}
}

func normalizeASRProvider(provider string) string {
	if strings.ToLower(strings.TrimSpace(provider)) == config.ASRProviderTinyASR {
		return config.ASRProviderTinyASR
	}
	return config.ASRProviderOmni
}

func asrEngineLabel(provider string) string {
	if normalizeASRProvider(provider) == config.ASRProviderTinyASR {
		return "TinyASR"
	}
	return "Qwen3-ASR"
}

func asrEngineKey(provider string) string {
	if normalizeASRProvider(provider) == config.ASRProviderTinyASR {
		return "tiny"
	}
	return "qwen"
}

func (c *Controller) setSettingsUI(fn func(*settingsUIState)) {
	cur := c.settingsUI.Get()
	cur.Rev++
	fn(&cur)
	c.settingsUI.Set(cur)
}

func (c *Controller) currentASRProvider() string {
	c.asrMu.RLock()
	defer c.asrMu.RUnlock()
	return normalizeASRProvider(c.asrProvider)
}

func (c *Controller) setCurrentASRProvider(provider string) {
	provider = normalizeASRProvider(provider)
	c.asrMu.Lock()
	c.asrProvider = provider
	c.asrMu.Unlock()
}

func (c *Controller) openSettings() {
	if c.app == nil {
		return
	}
	if c.settingsWindow != nil && !c.settingsWindow.Closed() {
		if !c.settingsUI.Get().Busy {
			c.resetSettingsSelection()
		}
		c.settingsWindow.Focus()
		return
	}
	c.resetSettingsSelection()
	win := desktop.OpenWindow(c.app, desktop.WindowOptions{
		Key:    "echogo-settings",
		Title:  "EchoGo · 设置",
		Width:  920,
		Height: 640,
	}, func(sc *core.Scope) core.Node { return c.settingsView(sc) })
	if win == nil {
		return
	}
	c.settingsWindow = win
	win.OnClosing(c.app, func(closing *desktop.WindowClosing) {
		closing.Cancel()
		win.Hide()
	})
}

func (c *Controller) resetSettingsSelection() {
	c.setSettingsUI(func(u *settingsUIState) {
		u.Tab = normalizeSettingsTab(u.Tab)
		u.Selected = c.currentASRProvider()
		u.Notice = ""
		u.Err = false
	})
}

func (c *Controller) hideSettingsWindow() {
	if c.settingsWindow != nil {
		c.settingsWindow.Hide()
	}
}

func (c *Controller) settingsSelectTab(tab string) {
	tab = normalizeSettingsTab(tab)
	if tab == settingsTabGeneral {
		c.ensureMicDevices()
	}
	if normalizeSettingsTab(c.settingsUI.Get().Tab) == tab {
		return
	}
	c.setSettingsUI(func(u *settingsUIState) {
		u.Tab = tab
		u.Notice = ""
		u.Err = false
	})
}

func (c *Controller) settingsSelect(provider string) {
	if c.settingsUI.Get().Busy {
		return
	}
	provider = normalizeASRProvider(provider)
	c.setSettingsUI(func(u *settingsUIState) {
		u.Selected = provider
		u.Notice = ""
		u.Err = false
	})
}

func (c *Controller) settingsCancel() {
	ui := c.settingsUI.Get()
	if normalizeSettingsTab(ui.Tab) != settingsTabASR {
		c.hideSettingsWindow()
		return
	}
	if ui.Busy {
		return
	}
	current := c.currentASRProvider()
	if ui.Selected != current {
		c.setSettingsUI(func(u *settingsUIState) {
			u.Selected = current
			u.Notice = ""
			u.Err = false
		})
		return
	}
	c.hideSettingsWindow()
}

func (c *Controller) settingsApply() {
	ui := c.settingsUI.Get()
	if normalizeSettingsTab(ui.Tab) != settingsTabASR {
		c.hideSettingsWindow()
		return
	}
	if ui.Busy {
		return
	}
	current := c.currentASRProvider()
	selected := normalizeASRProvider(ui.Selected)
	needsTinyModels := selected == config.ASRProviderTinyASR && !tinyasr.ModelsReady()
	if selected == current && !needsTinyModels {
		c.hideSettingsWindow()
		return
	}
	if selected == config.ASRProviderTinyASR {
		if _, err := tinyasr.LocateHelper(); err != nil {
			c.setSettingsUI(func(u *settingsUIState) {
				u.Notice = err.Error()
				u.Err = true
			})
			return
		}
		if !tinyasr.ModelsReady() {
			c.startTinyDownload()
			return
		}
	}
	c.applyASRProvider(selected)
}

func (c *Controller) startTinyDownload() {
	c.setSettingsUI(func(u *settingsUIState) {
		u.Busy = true
		u.Progress = 0
		u.Notice = ""
		u.Err = false
	})
	ensure := c.ensureTinyModels
	if ensure == nil {
		ensure = func(ctx context.Context, progress func(float64)) error {
			return tinyasr.EnsureModels(ctx, func(done, total int64) {
				progress(float64(done) / float64(total))
			})
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := ensure(ctx, func(p float64) {
			c.post(func() {
				c.setSettingsUI(func(u *settingsUIState) {
					u.Busy = true
					u.Progress = min(max(p, 0), 1)
				})
			})
		})
		c.post(func() {
			if err != nil {
				c.setSettingsUI(func(u *settingsUIState) {
					u.Busy = false
					u.Progress = 0
					u.Notice = "下载 TinyASR 模型失败：" + err.Error()
					u.Err = true
				})
				return
			}
			c.setSettingsUI(func(u *settingsUIState) {
				u.Busy = false
				u.Progress = 0
			})
			c.applyASRProvider(config.ASRProviderTinyASR)
		})
	}()
}

func (c *Controller) applyASRProvider(provider string) {
	provider = normalizeASRProvider(provider)
	cfg := c.cfg
	cfg.ASR.Provider = provider
	if err := config.Save(c.cfgPath, cfg); err != nil {
		c.setSettingsUI(func(u *settingsUIState) {
			u.Notice = "保存设置失败：" + err.Error()
			u.Err = true
		})
		return
	}
	c.cfg = cfg
	c.setCurrentASRProvider(provider)
	c.refreshReadiness()
	if c.readiness != "" {
		c.warn.Set("本地识别不可用：" + c.readiness)
	} else if strings.HasPrefix(c.warn.Get(), "本地识别不可用") {
		c.warn.Set("")
	}
	c.setSettingsUI(func(u *settingsUIState) {
		u.Selected = provider
		u.Notice = fmt.Sprintf("已切换到 %s，下次录音生效", asrEngineLabel(provider))
		u.Err = false
	})
}

func (c *Controller) settingsTogglePolish() {
	cfg := c.cfg
	cfg.LLM.Enabled = !cfg.LLM.Enabled
	if err := config.Save(c.cfgPath, cfg); err != nil {
		c.setSettingsUI(func(u *settingsUIState) {
			u.Notice = "保存润色设置失败：" + err.Error()
			u.Err = true
		})
		return
	}
	c.cfg = cfg
	notice := "已开启润色"
	if !cfg.LLM.Enabled {
		notice = "已关闭润色，将直接输出识别原文"
		c.warn.Set("已关闭 LLM 润色，将直接输出识别原文")
	} else if strings.HasPrefix(c.warn.Get(), "已关闭 LLM 润色") {
		c.warn.Set("")
	}
	c.setSettingsUI(func(u *settingsUIState) {
		u.Notice = notice
		u.Err = false
	})
}

func tinyASRStatus() (string, bool) {
	if _, err := tinyasr.LocateHelper(); err != nil {
		return "缺少 TinyASR 组件", true
	}
	if !tinyasr.ModelsReady() {
		return "首次切换需下载 38 MB", true
	}
	return "已就绪", false
}
