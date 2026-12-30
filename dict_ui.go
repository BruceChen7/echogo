package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"echogo/internal/dict"
)

var dictFilterLabels = []struct{ key, label string }{
	{"all", "全部词条"},
	{"term", "术语"},
	{"correction", "纠错"},
	{"context", "上下文"},
	{"disabled", "已停用"},
}

func filterTitle(filter string) string {
	for _, f := range dictFilterLabels {
		if f.key == filter {
			return f.label
		}
	}
	return "全部词条"
}

func (c *Controller) dictNavButton(label, trailing, testID string, active bool, onPress func()) core.Node {
	class := "h-7 px-2 rounded-md flex-row items-center justify-between text-sm "
	if active {
		class += "bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300 font-medium"
	} else {
		class += "text-neutral-700 dark:text-neutral-200 active:bg-neutral-200 dark:active:bg-neutral-700"
	}
	return base.Button{
		TestID: testID,
		Class:  class,
		OnPress: func(core.PressEvent) {
			if onPress != nil {
				onPress()
			}
		},
		Children: []core.Node{
			core.Text{Class: "text-sm", Content: label},
			core.Text{Class: "text-xs text-neutral-500", Content: trailing},
		},
	}
}

func (c *Controller) dictSmallButton(label, testID string, onPress func()) core.Node {
	return ui.Button{
		Text:    label,
		Variant: ui.ButtonSecondary,
		Size:    ui.SizeSmall,
		TestID:  testID,
		OnPress: onPress,
	}
}

func (c *Controller) dictSidebar(uiState dictUIState, snap dict.File) core.Node {
	active := snap.ActiveGroupID
	budget := dict.GroupBudget(snap, active)
	children := []core.Node{
		core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
			core.Text{Class: "text-base font-semibold", Content: "词典"},
			core.Text{Class: "text-xs text-green-600", Content: "即时生效"},
		}},
		core.Text{Class: "text-xs text-neutral-500", Content: "当前分组"},
	}
	for _, g := range snap.Groups {
		group := g
		count := 0
		for _, e := range snap.Entries {
			if e.GroupID == group.ID {
				count++
			}
		}
		children = append(children, c.dictNavButton(group.Name, fmt.Sprintf("%d 条", count), "dict-group-"+group.ID, group.ID == active, func() {
			c.dictSelectGroup(group.ID)
		}))
	}
	children = append(children, core.View{Class: "flex-row flex-wrap gap-1", Children: []core.Node{
		c.dictSmallButton("+ 新建分组", "dict-group-new", func() { c.dictOpenGroupDialog("new", "") }),
		c.dictSmallButton("重命名", "dict-group-rename", func() { c.dictOpenGroupDialog("rename", active) }),
	}})
	if len(snap.Groups) > 1 {
		groupID := active
		groupName := dictGroupName(snap, active)
		children = append(children, c.dictSmallButton("删除当前分组", "dict-group-delete", func() {
			c.dictAskDeleteGroup(groupID, groupName)
		}))
	}
	children = append(children, core.Text{Class: "text-xs text-neutral-500 mt-2", Content: "筛选"})
	for _, f := range dictFilterLabels {
		filter := f
		trailing := fmt.Sprintf("%d", len(dict.FilterEntries(snap, active, "", filter.key)))
		if filter.key == "all" {
			trailing = fmt.Sprintf("%d", len(dict.FilterEntries(snap, active, "", "")))
		}
		children = append(children, c.dictNavButton(filter.label, trailing, "dict-filter-"+filter.key, uiState.Filter == filter.key, func() {
			c.setDictUI(func(u *dictUIState) { u.Filter = filter.key })
		}))
	}
	children = append(children, core.View{Class: "flex-1"})
	capText := fmt.Sprintf("识别提示词 %d / %d 字", budget.HintChars, budget.MaxHintChars)
	entryText := fmt.Sprintf("词条 %d / %d 条", budget.Entries, budget.MaxEntries)
	ctxText := fmt.Sprintf("上下文 %d / %d 字", budget.ContextChars, budget.MaxContextChars)
	capChildren := []core.Node{
		core.Text{Class: "text-xs font-medium", Content: capText},
		core.Text{Class: "text-xs text-neutral-500", Content: entryText},
		core.Text{Class: "text-xs text-neutral-500", Content: ctxText},
	}
	if budget.Over {
		capChildren = append(capChildren, core.Text{Class: "text-xs text-orange-600", Content: "超出预算：请停用、删除或调低权重后保存"})
	} else {
		capChildren = append(capChildren, core.Text{Class: "text-xs text-neutral-500", Content: "达上限会阻止保存，不会静默截断。"})
	}
	children = append(children, core.View{Class: "p-2 rounded-lg bg-neutral-100 dark:bg-neutral-800 gap-1", Children: capChildren})
	return core.View{
		Class:    "w-48 shrink-0 flex-col gap-2 p-3 bg-neutral-50 dark:bg-neutral-800 border-r border-neutral-200 dark:border-neutral-700",
		Children: children,
	}
}

func suggestionMeta(s dict.Suggestion) string {
	meta := s.Term
	if s.Heard != "" {
		meta = s.Term + " ← " + s.Heard
	}
	if s.Count > 1 {
		meta += fmt.Sprintf(" · 已纠正 %d 次", s.Count)
	}
	return meta
}

func entryMeta(e dict.Entry) string {
	var parts []string
	if len(e.Aliases) > 0 {
		parts = append(parts, "别名 "+strings.Join(e.Aliases, ", "))
	}
	if strings.TrimSpace(e.Context) != "" {
		parts = append(parts, "上下文 "+e.Context)
	}
	if e.Hits > 0 {
		parts = append(parts, fmt.Sprintf("命中 %d 次", e.Hits))
	}
	if !e.Enabled {
		parts = append(parts, "已停用")
	}
	if len(parts) == 0 {
		return "无别名 · 无上下文"
	}
	return strings.Join(parts, " · ")
}

func (c *Controller) dictEntryRow(e dict.Entry) core.Node {
	badge := "术语"
	if len(e.Aliases) > 0 {
		badge = "纠错"
	}
	left := core.View{Class: "flex-1 min-w-0 flex-col gap-1", Children: []core.Node{
		core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
			core.Text{Class: "text-sm font-medium", Content: e.Term},
			core.Text{Class: "text-xs px-1.5 py-0.5 rounded bg-neutral-200 dark:bg-neutral-700 text-neutral-600 dark:text-neutral-300", Content: badge},
			core.Text{Class: "text-xs px-1.5 py-0.5 rounded bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300", Content: fmt.Sprintf("权重 %d", e.Weight)},
		}},
		core.Text{Class: "text-xs text-neutral-500 truncate", Content: entryMeta(e)},
	}}
	enabledLabel := "停用"
	if !e.Enabled {
		enabledLabel = "启用"
	}
	entryID, term, enabled := e.ID, e.Term, e.Enabled
	right := core.View{Class: "flex-row items-center gap-1 shrink-0", Children: []core.Node{
		c.dictSmallButton("编辑", "dict-edit-"+entryID, func() { c.dictStartEdit(entryID) }),
		c.dictSmallButton(enabledLabel, "dict-toggle-"+entryID, func() { c.dictToggleEntry(entryID, !enabled) }),
		c.dictSmallButton("删除", "dict-delete-"+entryID, func() { c.dictAskDeleteEntry(entryID, term) }),
	}}
	rowClass := "flex-row items-center gap-3 px-3 py-2 rounded-lg bg-neutral-50 dark:bg-neutral-800"
	if !e.Enabled {
		rowClass += " opacity-60"
	}
	return core.View{TestID: "dict-row-" + e.ID, Class: rowClass, Children: []core.Node{left, right}}
}

func (c *Controller) dictSuggestions(uiState dictUIState, snap dict.File) core.Node {
	active := snap.ActiveGroupID
	var sugs []dict.Suggestion
	for _, s := range snap.Suggestions {
		if s.GroupID == "" || s.GroupID == active {
			sugs = append(sugs, s)
		}
	}
	if len(sugs) == 0 {
		return core.View{}
	}
	rows := []core.Node{
		core.Text{Class: "text-xs font-medium text-orange-700", Content: fmt.Sprintf("来自历史纠正的建议 · %d 条", len(sugs))},
	}
	for i, s := range sugs {
		key := dict.SuggestionKey(s)
		index := i
		rows = append(rows, core.View{Class: "flex-row items-center gap-2 px-2 py-1.5 rounded-md bg-white dark:bg-neutral-900", Children: []core.Node{
			core.Text{Class: "flex-1 text-xs truncate", Content: suggestionMeta(s)},
			c.dictSmallButton("采纳", fmt.Sprintf("dict-suggest-accept-%d", index), func() { c.dictAcceptSuggestion(key) }),
			c.dictSmallButton("忽略", fmt.Sprintf("dict-suggest-dismiss-%d", index), func() { c.dictDismissSuggestion(key) }),
		}})
	}
	return core.View{
		TestID:   "dict-suggestions",
		Class:    "p-2 gap-1 rounded-lg bg-amber-50 dark:bg-amber-950 border border-amber-200 dark:border-amber-900",
		Children: rows,
	}
}

func (c *Controller) dictMainShell() core.Node {
	return core.View{
		Class: "flex-1 min-w-0 flex-col gap-3 p-4",
		Children: []core.Node{
			core.Dynamic(func(*core.Scope) core.Node { return c.dictMainHeader() }),
			core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
				base.Input{
					TestID:      "dict-search",
					Value:       func() string { return c.dictQuery.Get() },
					OnChange:    func(s string) { c.dictQuery.Set(s) },
					Placeholder: "搜索词条、别名、上下文或错误写法",
					Class:       "flex-1 h-8 px-2 rounded-md text-sm bg-neutral-100 dark:bg-neutral-800",
				},
			}},
			core.Dynamic(func(*core.Scope) core.Node { return c.dictMainBody() }),
		},
	}
}

func (c *Controller) dictMainHeader() core.Node {
	uiState := c.dictUI.Get()
	snap := c.readOnlyDictSnapshot()
	active := snap.ActiveGroupID
	groupName := dictGroupName(snap, active)
	q := c.dictQuery.Get()
	title := filterTitle(uiState.Filter)
	if q != "" {
		title = "搜索 · " + q
	}
	return core.View{Class: "flex-row items-start justify-between gap-3", Children: []core.Node{
		core.View{Class: "flex-col gap-1", Children: []core.Node{
			core.Text{TestID: "dict-title", Class: "text-lg font-semibold", Content: title},
			core.Text{Class: "text-xs text-neutral-500", Content: fmt.Sprintf("「%s」分组 · 改动立即用于下一次听写与润色", groupName)},
		}},
		core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
			ui.Button{Text: "导入", Variant: ui.ButtonOutline, Size: ui.SizeSmall, TestID: "dict-import", OnPress: c.dictStartImport},
			ui.Button{Text: "导出", Variant: ui.ButtonOutline, Size: ui.SizeSmall, TestID: "dict-export", OnPress: c.dictExport},
			ui.Button{Text: "+ 添加词条", Variant: ui.ButtonPrimary, Size: ui.SizeSmall, TestID: "dict-add", OnPress: func() { c.dictStartNew("") }},
		}},
	}}
}

func (c *Controller) dictMainBody() core.Node {
	uiState := c.dictUI.Get()
	snap := c.readOnlyDictSnapshot()
	active := snap.ActiveGroupID
	q := c.dictQuery.Get()
	entries := dict.FilterEntries(snap, active, q, uiState.Filter)

	listHeader := core.View{Class: "flex-row items-center justify-between px-3 py-1", Children: []core.Node{
		core.Text{Class: "text-xs text-neutral-500", Content: fmt.Sprintf("词条 · 别名 · 上下文（%d）", len(entries))},
		core.Text{Class: "text-xs text-neutral-500", Content: "点击右侧按钮编辑、启停或删除"},
	}}

	var listChildren []core.Node
	if len(entries) == 0 {
		msg := "还没有词条，点击「添加词条」开始。"
		if q != "" {
			msg = "没有匹配的词条。"
		}
		listChildren = append(listChildren, core.View{Class: "p-6 items-center", Children: []core.Node{
			core.Text{Class: "text-sm text-neutral-500", Content: msg},
		}})
	} else {
		for _, e := range entries {
			listChildren = append(listChildren, c.dictEntryRow(e))
		}
	}
	list := core.View{
		Class:    "flex-1 min-h-0 overflow-y-auto gap-1 p-2 rounded-lg border border-neutral-200 dark:border-neutral-700",
		Children: listChildren,
	}

	noticeText := "已自动保存并通知语音会话 · 下一次听写立即生效"
	noticeClass := "text-xs text-green-600"
	if uiState.Notice.Text != "" {
		noticeText = uiState.Notice.Text
		if uiState.Notice.Err {
			noticeClass = "text-xs text-red-500"
		} else {
			noticeClass = "text-xs text-green-600"
		}
	}
	footer := core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
		core.Text{TestID: "dict-notice", Class: noticeClass, Content: noticeText},
		core.Text{Class: "text-xs text-neutral-500", Content: "本地单机 · 保存即写回 dictionary.json"},
	}}
	return core.View{Class: "flex-1 min-h-0 flex-col gap-3", Children: []core.Node{c.dictSuggestions(uiState, snap), listHeader, list, footer}}
}

func labeled(label string, class string, children ...core.Node) core.Node {
	return core.View{Class: "flex-col gap-1", Children: append([]core.Node{
		core.Text{Class: class, Content: label},
	}, children...)}
}

func (c *Controller) dictEditorDialog(snap dict.File) core.Node {
	ed := c.dictUI.Get().Editor
	title := "新建词条"
	if ed.ID != "" {
		title = "编辑词条"
	}
	children := []core.Node{
		labeled("正确写法", "text-xs text-neutral-500", base.Input{
			TestID:      "dict-editor-term",
			Value:       func() string { return c.dictTerm.Get() },
			OnChange:    func(s string) { c.dictTerm.Set(s) },
			Placeholder: "识别与润色都按它输出",
			Class:       "h-8 px-2 rounded-md text-sm bg-neutral-100 dark:bg-neutral-800",
		}),
	}
	groupButtons := []core.Node{}
	for _, g := range snap.Groups {
		group := g
		variant := ui.ButtonOutline
		if group.ID == ed.GroupID {
			variant = ui.ButtonTinted
		}
		groupButtons = append(groupButtons, ui.Button{
			Text:    group.Name,
			Variant: variant,
			Size:    ui.SizeSmall,
			TestID:  "dict-editor-group-" + group.ID,
			OnPress: func() { c.setDictUI(func(u *dictUIState) { u.Editor.GroupID = group.ID }) },
		})
	}
	children = append(children, labeled("分组", "text-xs text-neutral-500", core.View{Class: "flex-row flex-wrap gap-1", Children: groupButtons}))

	children = append(children,
		labeled("别名 / 常见误写", "text-xs text-neutral-500", base.Input{
			TestID:      "dict-editor-aliases",
			Value:       func() string { return c.dictAliases.Get() },
			OnChange:    func(s string) { c.dictAliases.Set(s) },
			Placeholder: "用逗号分隔，如 k8s, kube",
			Class:       "h-8 px-2 rounded-md text-sm bg-neutral-100 dark:bg-neutral-800",
		}),
		core.Text{Class: "text-xs text-neutral-500", Content: "进入润色提示词，并在输出文本里替换为正确写法。"},
		labeled("上下文说明（可选，只发给语言模型）", "text-xs text-neutral-500", base.Input{
			TestID:      "dict-editor-context",
			Value:       func() string { return c.dictContext.Get() },
			OnChange:    func(s string) { c.dictContext.Set(s) },
			Placeholder: "最多 200 字",
			Multiline:   true,
			Class:       "p-2 rounded-md text-sm bg-neutral-100 dark:bg-neutral-800",
			Style:       core.Style{Height: core.Pt(76)},
		}),
	)

	weightButtons := []core.Node{}
	for w := dict.MinWeight; w <= dict.MaxWeight; w++ {
		weight := w
		variant := ui.ButtonOutline
		if ed.Weight == weight {
			variant = ui.ButtonTinted
		}
		weightButtons = append(weightButtons, ui.Button{
			Text:    fmt.Sprintf("%d", weight),
			Variant: variant,
			Size:    ui.SizeSmall,
			TestID:  fmt.Sprintf("dict-editor-weight-%d", weight),
			OnPress: func() { c.setDictUI(func(u *dictUIState) { u.Editor.Weight = weight }) },
		})
	}
	children = append(children, labeled("权重", "text-xs text-neutral-500", core.View{Class: "flex-row items-center gap-1", Children: weightButtons}),
		core.Text{Class: "text-xs text-neutral-500", Content: "权重高的词条在提示词预算不足时优先保留。"})

	children = append(children, core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
		ui.Switch{
			TestID:   "dict-editor-enabled",
			Checked:  func() bool { return c.dictUI.Get().Editor.Enabled },
			OnChange: func(v bool) { c.setDictUI(func(u *dictUIState) { u.Editor.Enabled = v }) },
			Label:    "启用此词条",
		},
		core.Text{Class: "text-sm", Content: "启用此词条"},
		core.Text{Class: "text-xs text-neutral-500", Content: "停用后保留记录与统计，不参与识别和润色"},
	}})
	if ed.Err != "" {
		children = append(children, core.Text{TestID: "dict-editor-err", Class: "text-xs text-red-500", Content: ed.Err})
	} else {
		children = append(children, core.Text{TestID: "dict-editor-err", Class: "text-xs text-neutral-500", Content: "保存即写回并通知运行中的识别/润色会话。"})
	}

	footer := []core.Node{}
	if ed.ID != "" {
		entryID := ed.ID
		footer = append(footer, ui.Button{
			Text:    "删除词条",
			Variant: ui.ButtonDanger,
			Size:    ui.SizeSmall,
			TestID:  "dict-editor-delete",
			OnPress: func() {
				term := c.dictTerm.Get()
				c.dictCloseEditor()
				c.dictAskDeleteEntry(entryID, term)
			},
		})
	}
	footer = append(footer,
		ui.Button{Text: "取消", Variant: ui.ButtonSecondary, TestID: "dict-editor-cancel", OnPress: c.dictCloseEditor},
		ui.Button{Text: "保存并生效", Variant: ui.ButtonPrimary, TestID: "dict-editor-save", OnPress: c.dictSaveEditor},
	)
	return ui.Dialog{
		Open:   func() bool { return c.dictUI.Get().Editor.Open },
		Title:  title,
		TestID: "dict-editor-dialog",
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				c.dictCloseEditor()
			}
		},
		Children: children,
		Footer:   footer,
		Style:    core.Style{Width: core.Pt(560)},
	}
}

func importActionLabel(a dict.ImportAction) string {
	switch a {
	case dict.ImportAdd:
		return "新增"
	case dict.ImportUpdate:
		return "更新"
	default:
		return "跳过"
	}
}

func (c *Controller) dictImportDialog(uiState dictUIState) core.Node {
	imp := uiState.Import
	children := []core.Node{
		core.Text{TestID: "dict-import-summary", Class: "text-sm", Content: fmt.Sprintf("新增 %d · 更新 %d · 跳过 %d", imp.Plan.Added, imp.Plan.Updated, imp.Plan.Skipped)},
	}
	rows := []core.Node{}
	limit := len(imp.Plan.Items)
	if limit > 30 {
		limit = 30
	}
	for i := 0; i < limit; i++ {
		item := imp.Plan.Items[i]
		label := importActionLabel(item.Action)
		detail := item.Term
		if len(item.Aliases) > 0 {
			detail += " · 别名 " + strings.Join(item.Aliases, ", ")
		}
		if item.Reason != "" {
			detail += " · " + item.Reason
		}
		rows = append(rows, core.View{Class: "flex-row items-center gap-2 px-2 py-1 rounded-md bg-neutral-50 dark:bg-neutral-800", Children: []core.Node{
			core.Text{Class: "text-xs px-1.5 py-0.5 rounded bg-neutral-200 dark:bg-neutral-700", Content: label},
			core.Text{Class: "flex-1 text-xs truncate", Content: detail},
		}})
	}
	if len(imp.Plan.Items) > limit {
		rows = append(rows, core.Text{Class: "text-xs text-neutral-500", Content: fmt.Sprintf("…其余 %d 条", len(imp.Plan.Items)-limit)})
	}
	children = append(children, core.View{
		Class:    "flex-col gap-1 overflow-y-auto",
		Style:    core.Style{Height: core.Pt(220)},
		Children: rows,
	})
	if imp.Err != "" {
		children = append(children, core.Text{TestID: "dict-import-err", Class: "text-xs text-red-500", Content: imp.Err})
	}
	title := "导入预览"
	if imp.FileName != "" {
		title += " · " + imp.FileName
	}
	return ui.Dialog{
		Open:   func() bool { return c.dictUI.Get().Import.Open },
		Title:  title,
		TestID: "dict-import-dialog",
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				c.dictCloseImport()
			}
		},
		Children: children,
		Footer: []core.Node{
			ui.Button{Text: "取消", Variant: ui.ButtonSecondary, TestID: "dict-import-cancel", OnPress: c.dictCloseImport},
			ui.Button{Text: fmt.Sprintf("导入 %d 条", imp.Plan.Added+imp.Plan.Updated), Variant: ui.ButtonPrimary, TestID: "dict-import-confirm", OnPress: c.dictConfirmImport},
		},
		Style: core.Style{Width: core.Pt(560)},
	}
}

func (c *Controller) dictGroupDialog(uiState dictUIState) core.Node {
	dlg := uiState.Group
	title := "新建分组"
	if dlg.Mode == "rename" {
		title = "重命名分组"
	}
	children := []core.Node{
		labeled("分组名称", "text-xs text-neutral-500", base.Input{
			TestID:      "dict-group-name",
			Value:       func() string { return c.dictGroupName.Get() },
			OnChange:    func(s string) { c.dictGroupName.Set(s) },
			Placeholder: "例如：工作",
			Class:       "h-8 px-2 rounded-md text-sm bg-neutral-100 dark:bg-neutral-800",
		}),
	}
	if dlg.Err != "" {
		children = append(children, core.Text{TestID: "dict-group-err", Class: "text-xs text-red-500", Content: dlg.Err})
	}
	return ui.Dialog{
		Open:   func() bool { return c.dictUI.Get().Group.Open },
		Title:  title,
		TestID: "dict-group-dialog",
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				c.setDictUI(func(u *dictUIState) { u.Group = dictGroupDialogState{} })
			}
		},
		Children: children,
		Footer: []core.Node{
			ui.Button{Text: "取消", Variant: ui.ButtonSecondary, TestID: "dict-group-cancel", OnPress: func() {
				c.setDictUI(func(u *dictUIState) { u.Group = dictGroupDialogState{} })
			}},
			ui.Button{Text: "保存", Variant: ui.ButtonPrimary, TestID: "dict-group-save", OnPress: c.dictSaveGroupDialog},
		},
		Style: core.Style{Width: core.Pt(420)},
	}
}

func (c *Controller) dictConfirmDialog(uiState dictUIState) core.Node {
	cf := uiState.Confirm
	msg := "确认删除「" + cf.Label + "」？"
	extra := "词条删除后立即从识别与润色中移除。"
	if cf.Kind == "group" {
		msg = "确认删除分组「" + cf.Label + "」？"
		extra = "该分组里的词条和待确认建议会一并删除，无法撤销。"
	}
	return ui.Dialog{
		Open:        func() bool { return c.dictUI.Get().Confirm.Open },
		Title:       "确认删除",
		Description: msg,
		TestID:      "dict-confirm-dialog",
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				c.dictCloseConfirm()
			}
		},
		Children: []core.Node{
			core.Text{Class: "text-sm text-neutral-500", Content: extra},
		},
		Footer: []core.Node{
			ui.Button{Text: "取消", Variant: ui.ButtonSecondary, TestID: "dict-confirm-no", OnPress: c.dictCloseConfirm},
			ui.Button{Text: "删除", Variant: ui.ButtonDanger, TestID: "dict-confirm-yes", OnPress: c.dictConfirmYes},
		},
		Style: core.Style{Width: core.Pt(420)},
	}
}

type dictSnapshotEntry struct {
	rev  int
	file *dict.File
}

func (c *Controller) readOnlyDictSnapshot() dict.File {
	if c.dictStore == nil {
		return dict.File{}
	}
	_ = c.dictRev.Get()
	rev := c.dictStore.Revision()
	c.dictSnapMu.Lock()
	defer c.dictSnapMu.Unlock()
	if c.dictSnap.file == nil || c.dictSnap.rev != rev {
		snap := c.dictStore.Snapshot()
		c.dictSnap = dictSnapshotEntry{rev: rev, file: &snap}
	}
	return *c.dictSnap.file
}

func (c *Controller) dictView() core.Node {
	if c.dictStore == nil {
		return core.View{Class: "p-4", Children: []core.Node{core.Text{Content: "词典不可用"}}}
	}
	return core.View{
		Class: "flex-row h-full w-full bg-white dark:bg-neutral-900 text-neutral-900 dark:text-white",
		Children: []core.Node{
			core.Dynamic(func(*core.Scope) core.Node { return c.dictSidebar(c.dictUI.Get(), c.readOnlyDictSnapshot()) }),
			c.dictMainShell(),
			core.Dynamic(func(*core.Scope) core.Node { return c.dictEditorDialog(c.readOnlyDictSnapshot()) }),
			core.Dynamic(func(*core.Scope) core.Node { return c.dictImportDialog(c.dictUI.Get()) }),
			core.Dynamic(func(*core.Scope) core.Node { return c.dictGroupDialog(c.dictUI.Get()) }),
			core.Dynamic(func(*core.Scope) core.Node { return c.dictConfirmDialog(c.dictUI.Get()) }),
		},
	}
}
