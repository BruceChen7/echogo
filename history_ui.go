package main

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"echogo/internal/history"
)

func utf16Slice(s string, start, end int) string {
	units := utf16.Encode([]rune(s))
	if start < 0 {
		start = 0
	}
	if end > len(units) {
		end = len(units)
	}
	if start >= end || start >= len(units) {
		return ""
	}
	return string(utf16.Decode(units[start:end]))
}

func matchesHistoryQuery(e history.Entry, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	hay := strings.ToLower(e.Final + "\n" + e.Raw + "\n" + e.Error + "\n" + e.Warning)
	return strings.Contains(hay, q)
}

func historyRowPreview(e history.Entry) string {
	text := e.Final
	if strings.TrimSpace(text) == "" {
		text = e.Raw
	}
	if strings.TrimSpace(text) == "" && e.Error != "" {
		text = "失败 · " + e.Error
	}
	if strings.TrimSpace(text) == "" {
		text = "（无文本）"
	}
	return history.Preview(text, 34)
}

func (c *Controller) historySidebar() core.Node {
	return core.View{
		Class: "w-80 shrink-0 flex-col gap-2 p-3 bg-neutral-50 dark:bg-neutral-800 border-r border-neutral-200 dark:border-neutral-700",
		Children: []core.Node{
			core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
				core.Text{Class: "text-base font-semibold", Content: "历史"},
				core.Text{Class: "text-xs text-neutral-500", Content: "最近记录"},
			}},
			base.Input{
				TestID: "hist-search",
				Value:  func() string { return c.histQuery.Get() },
				OnChange: func(s string) {
					c.histQuery.Set(s)
					if c.histUI.Get().Limit != 0 {
						c.setHistUI(func(u *historyUIState) { u.Limit = 0 })
					}
				},
				Placeholder: "搜索原文或最终文本",
				Class:       "h-8 px-2 rounded-md text-sm bg-neutral-100 dark:bg-neutral-800",
			},
			core.Dynamic(func(*core.Scope) core.Node { return c.historyList() }),
		},
	}
}

func (c *Controller) historyList() core.Node {
	_ = c.histRev.Get()
	uiState := c.histUI.Get()
	q := c.histQuery.Get()
	matches := []history.Entry{}
	for _, e := range c.historyEntries() {
		if matchesHistoryQuery(e, q) {
			matches = append(matches, e)
		}
	}
	shown := min(len(matches), historyPageSize+uiState.Limit)
	rows := []core.Node{}
	for _, e := range matches[:shown] {
		entry := e
		selected := uiState.SelectedID == e.ID
		class := "w-full px-2 py-1.5 rounded-lg flex-col gap-1 text-left "
		if selected {
			class += "bg-blue-100 dark:bg-blue-950"
		} else {
			class += "bg-white dark:bg-neutral-900 active:bg-neutral-200 dark:active:bg-neutral-700"
		}
		meta := history.ShortTime(e.Time, time.Now())
		if e.Status == history.StatusFailed {
			meta += " · 失败"
		}
		rows = append(rows, base.Button{
			TestID: "hist-entry-" + entry.ID,
			Class:  class,
			OnPress: func(core.PressEvent) {
				c.histSelect(entry.ID)
			},
			Children: []core.Node{
				core.Text{Class: "text-sm truncate", Content: historyRowPreview(e)},
				core.Text{Class: "text-xs text-neutral-500", Content: meta},
			},
		})
	}
	if len(matches) == 0 {
		rows = append(rows, core.View{Class: "p-4 items-center", Children: []core.Node{
			core.Text{Class: "text-xs text-neutral-500", Content: "还没有历史记录"},
		}})
	} else if shown < len(matches) {
		rows = append(rows, base.Button{
			TestID: "hist-more",
			Class:  "w-full px-2 py-1.5 rounded-lg items-center text-xs text-neutral-500 bg-neutral-100 dark:bg-neutral-800 active:bg-neutral-200 dark:active:bg-neutral-700",
			OnPress: func(core.PressEvent) {
				c.setHistUI(func(u *historyUIState) { u.Limit += historyPageSize })
			},
			Children: []core.Node{
				core.Text{Class: "text-xs text-neutral-500", Content: fmt.Sprintf("显示更多（还有 %d 条）", len(matches)-shown)},
			},
		})
	}
	return core.View{Class: "flex-1 min-h-0 overflow-y-auto gap-1", Children: rows}
}

func (c *Controller) historyDetail() core.Node {
	uiState := c.histUI.Get()
	_ = c.histRev.Get()
	e, ok := c.historyEntry(uiState.SelectedID)
	if !ok {
		return core.View{Class: "flex-1 items-center justify-center", Children: []core.Node{
			core.Text{Class: "text-sm text-neutral-500", Content: "选择左侧一条记录查看详情"},
		}}
	}
	status := "已完成"
	if e.Status == history.StatusFailed {
		status = "失败"
	} else if e.Status == "" {
		status = "已完成"
	}
	duration := fmt.Sprintf("%.1f 秒", float64(e.DurationMs)/1000)
	header := core.View{Class: "flex-row items-start justify-between gap-3", Children: []core.Node{
		core.View{Class: "flex-col gap-1", Children: []core.Node{
			core.Text{Class: "text-lg font-semibold", Content: history.ShortTime(e.Time, time.Now())},
			core.Text{Class: "text-xs text-neutral-500", Content: fmt.Sprintf("%s · %s · %s", status, duration, e.Time)},
		}},
		core.View{Class: "flex-row items-center gap-1 flex-wrap justify-end", Children: []core.Node{
			ui.Button{Text: "复制", Variant: ui.ButtonOutline, Size: ui.SizeSmall, TestID: "hist-copy", OnPress: c.histCopy},
			ui.Button{Text: "重新粘贴", Variant: ui.ButtonOutline, Size: ui.SizeSmall, TestID: "hist-repaste", OnPress: c.histRepaste},
			ui.Button{
				Text: "重试识别", Variant: ui.ButtonOutline, Size: ui.SizeSmall, TestID: "hist-retry",
				Disabled: func() bool { return e.WAV == "" || c.histUI.Get().Retrying },
				OnPress:  c.histRetry,
			},
			ui.Button{Text: "删除", Variant: ui.ButtonDanger, Size: ui.SizeSmall, TestID: "hist-delete", OnPress: c.histAskDelete},
		}},
	}}
	children := []core.Node{header}
	if e.Error != "" {
		children = append(children, core.Text{TestID: "hist-error", Class: "text-xs text-red-500", Content: "错误：" + e.Error})
	}
	if e.Warning != "" {
		children = append(children, core.Text{Class: "text-xs text-orange-600", Content: "提示：" + e.Warning})
	}
	raw := e.Raw
	if strings.TrimSpace(raw) == "" {
		raw = "—"
	}
	children = append(children,
		labeled("识别原文", "text-xs text-neutral-500", core.View{
			Class: "p-2 rounded-lg bg-neutral-100 dark:bg-neutral-800",
			Children: []core.Node{
				core.Text{TestID: "hist-raw", Class: "text-sm", Content: raw},
			},
		}),
		labeled("最终文本（可编辑；选中文字后可加入词典）", "text-xs text-neutral-500", base.Input{
			TestID:    "hist-final",
			Value:     func() string { return c.histDraft.Get() },
			OnChange:  func(s string) { c.histDraft.Set(s) },
			Multiline: true,
			Class:     "p-2 rounded-md text-sm bg-neutral-100 dark:bg-neutral-800",
			Style:     core.Style{Height: core.Pt(150)},
			OnSelectionChange: func(r core.TextRange) {
				c.histSelection.Set(utf16Slice(c.histDraft.Get(), r.Start, r.End))
			},
		}),
		core.Dynamic(func(*core.Scope) core.Node { return c.historySelectionRow() }),
		core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
			ui.Button{Text: "保存修改", Variant: ui.ButtonPrimary, Size: ui.SizeSmall, TestID: "hist-save", OnPress: c.histSaveDraft},
		}},
	)
	noticeText := uiState.Notice
	noticeClass := "text-xs text-green-600"
	if noticeText == "" {
		noticeText = "编辑后保存，会把改动写回历史；改了识别错词时会生成词典建议。"
		noticeClass = "text-xs text-neutral-500"
	} else if uiState.Err {
		noticeClass = "text-xs text-red-500"
	}
	children = append(children, core.Text{TestID: "hist-notice", Class: noticeClass, Content: noticeText})
	return core.View{Class: "flex-1 min-w-0 flex-col gap-3 p-4", Children: children}
}

func (c *Controller) historySelectionRow() core.Node {
	sel := strings.TrimSpace(c.histSelection.Get())
	text := "在文本里选中文字可加入词典"
	if sel != "" {
		text = "已选中：" + history.Preview(sel, 30)
	}
	return core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
		core.Text{TestID: "hist-selection", Class: "flex-1 text-xs text-neutral-500 truncate", Content: text},
		ui.Button{
			Text:     "加入词典",
			Variant:  ui.ButtonOutline,
			Size:     ui.SizeSmall,
			TestID:   "hist-add-dict",
			Disabled: func() bool { return strings.TrimSpace(c.histSelection.Get()) == "" },
			OnPress:  c.histAddSelectionToDict,
		},
	}}
}

func (c *Controller) historyConfirmDialog() core.Node {
	return ui.Dialog{
		Open:        func() bool { return c.histUI.Get().ConfirmDelete },
		Title:       "确认删除",
		Description: "删除后这条历史记录和保留的录音都会移除，无法撤销。",
		TestID:      "hist-delete-dialog",
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				c.histCancelDelete()
			}
		},
		Footer: []core.Node{
			ui.Button{Text: "取消", Variant: ui.ButtonSecondary, TestID: "hist-delete-no", OnPress: c.histCancelDelete},
			ui.Button{Text: "删除", Variant: ui.ButtonDanger, TestID: "hist-delete-yes", OnPress: c.histConfirmDelete},
		},
		Style: core.Style{Width: core.Pt(420)},
	}
}

func (c *Controller) historyView() core.Node {
	return core.View{
		Class: "flex-row h-full w-full bg-white dark:bg-neutral-900 text-neutral-900 dark:text-white",
		Children: []core.Node{
			c.historySidebar(),
			core.Dynamic(func(*core.Scope) core.Node { return c.historyDetail() }),
			core.Dynamic(func(*core.Scope) core.Node { return c.historyConfirmDialog() }),
		},
	}
}
