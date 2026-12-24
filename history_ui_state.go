package main

import (
	"context"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"echogo/internal/dict"
	"echogo/internal/history"
	"echogo/internal/paste"
)

type historyUIState struct {
	Rev           int
	SelectedID    string
	Retrying      bool
	Notice        string
	Err           bool
	ConfirmDelete bool
	Limit         int
}

const historyPageSize = 20

func (c *Controller) setHistUI(fn func(*historyUIState)) {
	cur := c.histUI.Get()
	cur.Rev++
	fn(&cur)
	c.histUI.Set(cur)
}

func (c *Controller) bumpHistory() {
	c.refreshRecent()
	c.histRev.Set(c.histRev.Get() + 1)
}

func (c *Controller) histNotice(text string, isErr bool) {
	c.setHistUI(func(u *historyUIState) {
		u.Notice = text
		u.Err = isErr
	})
}

func (c *Controller) historyEntries() []history.Entry {
	all := history.List(c.historyPath)
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

func (c *Controller) historyFind(id string) (history.Entry, bool) {
	for _, e := range history.List(c.historyPath) {
		if e.ID == id {
			return e, true
		}
	}
	return history.Entry{}, false
}

func (c *Controller) ensureHistorySelection() {
	ui := c.histUI.Get()
	if ui.SelectedID != "" {
		if _, ok := c.historyFind(ui.SelectedID); ok {
			return
		}
	}
	entries := c.historyEntries()
	if len(entries) == 0 {
		c.setHistUI(func(u *historyUIState) { u.SelectedID = "" })
		c.histDraft.Set("")
		return
	}
	first := entries[0]
	c.histDraft.Set(first.Final)
	c.histSelection.Set("")
	c.setHistUI(func(u *historyUIState) { u.SelectedID = first.ID })
}

func (c *Controller) openHistoryWindow() {
	c.ensureHistorySelection()
	if c.app == nil {
		return
	}
	if c.histWindow != nil && !c.histWindow.Closed() {
		if !c.histWindow.Visible() && c.histUI.Get().Limit != 0 {
			c.setHistUI(func(u *historyUIState) { u.Limit = 0 })
		}
		c.histWindow.Focus()
		return
	}
	win := desktop.OpenWindow(c.app, desktop.WindowOptions{
		Key:    "echogo-history",
		Title:  "EchoGo · 历史",
		Width:  900,
		Height: 640,
	}, func(*core.Scope) core.Node { return c.historyView() })
	if win == nil {
		return
	}
	c.histWindow = win
	win.OnClosing(c.app, func(closing *desktop.WindowClosing) {
		closing.Cancel()
		win.Hide()
	})
}

func (c *Controller) histSelect(id string) {
	e, ok := c.historyFind(id)
	if !ok {
		return
	}
	c.histDraft.Set(e.Final)
	c.histSelection.Set("")
	c.setHistUI(func(u *historyUIState) {
		u.SelectedID = id
		u.Notice = ""
		u.Err = false
	})
}

func (c *Controller) histCopy() {
	e, ok := c.historyEntry(c.histUI.Get().SelectedID)
	if !ok {
		return
	}
	text := e.Final
	if text == "" {
		text = e.Raw
	}
	if text == "" {
		c.histNotice("没有可复制的文本", true)
		return
	}
	if c.copyFn != nil {
		if err := c.copyFn(text); err != nil {
			c.histNotice("复制失败："+err.Error(), true)
			return
		}
	}
	c.histNotice("已复制", false)
}

func (c *Controller) historyEntry(id string) (history.Entry, bool) {
	if id == "" {
		return history.Entry{}, false
	}
	return c.historyFind(id)
}

func (c *Controller) histRepaste() {
	e, ok := c.historyEntry(c.histUI.Get().SelectedID)
	if !ok || e.Final == "" {
		return
	}
	if c.histWindow != nil {
		c.histWindow.Hide()
	}
	text := e.Final
	go func() {
		time.Sleep(120 * time.Millisecond)
		outcome, err := c.pasteFn(text, 0, time.Duration(c.cfg.PasteRestoreDelayMs)*time.Millisecond)
		c.post(func() {
			if err != nil {
				c.histNotice("粘贴失败："+err.Error(), true)
				return
			}
			c.histNotice(outcomeText(outcome), outcome != paste.Pasted)
		})
	}()
}

func (c *Controller) histSaveDraft() {
	id := c.histUI.Get().SelectedID
	oldEntry, ok := c.historyEntry(id)
	if !ok {
		return
	}
	newFinal := c.histDraft.Get()
	_, err := history.UpdateFinal(c.historyPath, id, newFinal)
	if err != nil {
		c.histNotice("保存失败："+err.Error(), true)
		return
	}
	notice := "已保存修改"
	if s, ok := dict.SuggestionFromEdit(oldEntry.Final, newFinal); ok {
		added := false
		if c.dictStore != nil {
			_, derr := c.dictStore.Update(func(f *dict.File) error {
				added = dict.ProposeSuggestion(f, s, f.ActiveGroupID, time.Now())
				return nil
			})
			if derr == nil {
				if added {
					notice += " · 已生成词典建议"
				} else {
					notice += " · 已更新词典建议计数"
				}
			}
		}
	}
	c.histNotice(notice, false)
	c.bumpHistory()
}

func (c *Controller) histAskDelete() {
	if c.histUI.Get().SelectedID == "" {
		return
	}
	c.setHistUI(func(u *historyUIState) { u.ConfirmDelete = true })
}

func (c *Controller) histCancelDelete() {
	c.setHistUI(func(u *historyUIState) { u.ConfirmDelete = false })
}

func (c *Controller) histConfirmDelete() {
	id := c.histUI.Get().SelectedID
	if _, _, err := history.Delete(c.historyPath, id); err != nil {
		c.setHistUI(func(u *historyUIState) {
			u.ConfirmDelete = false
			u.Notice = "删除失败：" + err.Error()
			u.Err = true
		})
		return
	}
	c.setHistUI(func(u *historyUIState) {
		u.ConfirmDelete = false
		u.SelectedID = ""
	})
	c.ensureHistorySelection()
	c.histNotice("已删除记录", false)
	c.bumpHistory()
}

func (c *Controller) histRetry() {
	if c.histUI.Get().Retrying {
		return
	}
	e, ok := c.historyEntry(c.histUI.Get().SelectedID)
	if !ok {
		return
	}
	if e.WAV == "" {
		c.histNotice("这条记录没有保留录音，无法重试", true)
		return
	}
	c.setHistUI(func(u *historyUIState) {
		u.Retrying = true
		u.Notice = "正在重试识别…"
		u.Err = false
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		updated, err := c.retryEntry(ctx, e.ID)
		c.post(func() {
			if err != nil {
				c.setHistUI(func(u *historyUIState) {
					u.Retrying = false
					u.Notice = "重试失败：" + err.Error()
					u.Err = true
				})
				return
			}
			c.histDraft.Set(updated.Final)
			c.histSelection.Set("")
			c.setHistUI(func(u *historyUIState) {
				u.Retrying = false
				u.Notice = "重试完成 · 已保存到历史"
				u.Err = false
			})
			c.bumpHistory()
		})
	}()
}

func (c *Controller) histAddSelectionToDict() {
	sel := strings.TrimSpace(c.histSelection.Get())
	if sel == "" {
		return
	}
	c.dictStartNew(sel)
}
