package main

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"echogo/internal/dict"
)

type dictNotice struct {
	Text string
	Err  bool
}

type dictEditorState struct {
	Open    bool
	ID      string
	GroupID string
	Weight  int
	Enabled bool
	Source  string
	Err     string
}

type dictImportState struct {
	Open     bool
	FileName string
	Plan     dict.ImportPlan
	Err      string
}

type dictGroupDialogState struct {
	Open     bool
	Mode     string
	TargetID string
	Err      string
}

type dictConfirmState struct {
	Open  bool
	Kind  string
	ID    string
	Label string
}

type dictUIState struct {
	Rev     int
	Filter  string
	Notice  dictNotice
	Editor  dictEditorState
	Import  dictImportState
	Group   dictGroupDialogState
	Confirm dictConfirmState
}

func (c *Controller) setDictUI(fn func(*dictUIState)) {
	cur := c.dictUI.Get()
	cur.Rev++
	fn(&cur)
	c.dictUI.Set(cur)
}

func (c *Controller) dictNotice(text string, isErr bool) {
	c.setDictUI(func(u *dictUIState) {
		u.Notice = dictNotice{Text: text, Err: isErr}
	})
}

func (c *Controller) openDictionaryWindow() {
	if c.app == nil {
		return
	}
	if c.dictWindow != nil && !c.dictWindow.Closed() {
		c.dictWindow.Focus()
		return
	}
	win := desktop.OpenWindow(c.app, desktop.WindowOptions{
		Key:    "echogo-dictionary",
		Title:  "EchoGo · 词典",
		Width:  960,
		Height: 680,
	}, func(*core.Scope) core.Node { return c.dictView() })
	if win == nil {
		return
	}
	c.dictWindow = win
	win.OnClosing(c.app, func(closing *desktop.WindowClosing) {
		closing.Cancel()
		win.Hide()
	})
}

func (c *Controller) dictStartNew(term string) {
	if c.dictStore == nil {
		return
	}
	snap := c.dictStore.Snapshot()
	c.dictTerm.Set(term)
	c.dictAliases.Set("")
	c.dictContext.Set("")
	c.setDictUI(func(u *dictUIState) {
		u.Editor = dictEditorState{
			Open:    true,
			GroupID: snap.ActiveGroupID,
			Weight:  dict.DefaultWeight,
			Enabled: true,
			Source:  dict.SourceManual,
		}
		u.Notice = dictNotice{}
	})
	c.openDictionaryWindow()
}

func (c *Controller) dictStartEdit(id string) {
	snap := c.dictStore.Snapshot()
	for _, e := range snap.Entries {
		if e.ID != id {
			continue
		}
		c.dictTerm.Set(e.Term)
		c.dictAliases.Set(strings.Join(e.Aliases, ", "))
		c.dictContext.Set(e.Context)
		c.setDictUI(func(u *dictUIState) {
			u.Editor = dictEditorState{
				Open:    true,
				ID:      e.ID,
				GroupID: e.GroupID,
				Weight:  e.Weight,
				Enabled: e.Enabled,
				Source:  e.Source,
			}
			u.Notice = dictNotice{}
		})
		return
	}
}

func (c *Controller) dictCloseEditor() {
	c.setDictUI(func(u *dictUIState) { u.Editor = dictEditorState{} })
}

func (c *Controller) dictSaveEditor() {
	ed := c.dictUI.Get().Editor
	weight := ed.Weight
	if weight == 0 {
		weight = dict.DefaultWeight
	}
	term := c.dictTerm.Get()
	aliases := dict.SplitAliases(c.dictAliases.Get())
	contextText := c.dictContext.Get()
	_, err := c.dictStore.Update(func(f *dict.File) error {
		if ed.ID == "" {
			_, err := dict.AddEntry(f, dict.Entry{
				GroupID: ed.GroupID,
				Term:    term,
				Aliases: aliases,
				Context: contextText,
				Weight:  weight,
				Enabled: ed.Enabled,
				Source:  dict.SourceManual,
			}, time.Now())
			return err
		}
		return dict.UpdateEntry(f, dict.Entry{
			ID:      ed.ID,
			GroupID: ed.GroupID,
			Term:    term,
			Aliases: aliases,
			Context: contextText,
			Weight:  weight,
			Enabled: ed.Enabled,
			Source:  ed.Source,
		}, time.Now())
	})
	if err != nil {
		c.setDictUI(func(u *dictUIState) { u.Editor.Err = err.Error() })
		return
	}
	c.setDictUI(func(u *dictUIState) {
		u.Editor = dictEditorState{}
		u.Notice = dictNotice{Text: "已保存 · 下一次听写立即生效"}
	})
}

func (c *Controller) dictToggleEntry(id string, enabled bool) {
	_, err := c.dictStore.Update(func(f *dict.File) error {
		return dict.SetEntryEnabled(f, id, enabled, time.Now())
	})
	if err != nil {
		c.dictNotice("无法修改："+err.Error(), true)
		return
	}
	c.dictNotice("已更新 · 下一次听写立即生效", false)
}

func (c *Controller) dictAskDeleteEntry(id string, label string) {
	c.setDictUI(func(u *dictUIState) {
		u.Confirm = dictConfirmState{Open: true, Kind: "entry", ID: id, Label: label}
	})
}

func (c *Controller) dictAcceptSuggestion(key string) {
	var entry dict.Entry
	_, err := c.dictStore.Update(func(f *dict.File) error {
		e, err := dict.AcceptSuggestion(f, key, time.Now())
		entry = e
		return err
	})
	if err != nil {
		c.dictNotice("无法采纳："+err.Error(), true)
		return
	}
	c.setDictUI(func(u *dictUIState) {
		u.Notice = dictNotice{Text: "已采纳 " + entry.Term + " · 立即生效"}
	})
}

func (c *Controller) dictDismissSuggestion(key string) {
	_, err := c.dictStore.Update(func(f *dict.File) error {
		if !dict.DismissSuggestion(f, key) {
			return nil
		}
		return nil
	})
	if err != nil {
		c.dictNotice("忽略失败："+err.Error(), true)
		return
	}
	c.dictNotice("已忽略该建议", false)
}

func (c *Controller) dictSelectGroup(id string) {
	_, err := c.dictStore.Update(func(f *dict.File) error {
		return dict.SetActiveGroup(f, id)
	})
	if err != nil {
		c.dictNotice("切换分组失败："+err.Error(), true)
	}
}

func (c *Controller) dictOpenGroupDialog(mode, targetID string) {
	name := ""
	if mode == "rename" {
		snap := c.dictStore.Snapshot()
		for _, g := range snap.Groups {
			if g.ID == targetID {
				name = g.Name
			}
		}
	}
	c.dictGroupName.Set(name)
	c.setDictUI(func(u *dictUIState) {
		u.Group = dictGroupDialogState{Open: true, Mode: mode, TargetID: targetID}
	})
}

func (c *Controller) dictSaveGroupDialog() {
	dlg := c.dictUI.Get().Group
	name := c.dictGroupName.Get()
	_, err := c.dictStore.Update(func(f *dict.File) error {
		if dlg.Mode == "rename" {
			return dict.RenameGroup(f, dlg.TargetID, name)
		}
		g, err := dict.AddGroup(f, name, time.Now())
		if err != nil {
			return err
		}
		return dict.SetActiveGroup(f, g.ID)
	})
	if err != nil {
		c.setDictUI(func(u *dictUIState) { u.Group.Err = err.Error() })
		return
	}
	c.setDictUI(func(u *dictUIState) {
		u.Group = dictGroupDialogState{}
		u.Notice = dictNotice{Text: "分组已保存"}
	})
}

func (c *Controller) dictAskDeleteGroup(id, name string) {
	c.setDictUI(func(u *dictUIState) {
		u.Confirm = dictConfirmState{Open: true, Kind: "group", ID: id, Label: name}
	})
}

func (c *Controller) dictConfirmYes() {
	cf := c.dictUI.Get().Confirm
	var (
		err   error
		after = "已删除"
	)
	switch cf.Kind {
	case "entry":
		_, err = c.dictStore.Update(func(f *dict.File) error {
			if !dict.DeleteEntry(f, cf.ID) {
				return &dict.ValidationError{Msg: "词条不存在"}
			}
			return nil
		})
		after = "已删除词条"
	case "group":
		_, err = c.dictStore.Update(func(f *dict.File) error {
			return dict.DeleteGroup(f, cf.ID)
		})
		after = "已删除分组"
	}
	if err != nil {
		c.setDictUI(func(u *dictUIState) {
			u.Confirm = dictConfirmState{}
			u.Notice = dictNotice{Text: err.Error(), Err: true}
		})
		return
	}
	c.setDictUI(func(u *dictUIState) {
		u.Confirm = dictConfirmState{}
		if u.Editor.ID == cf.ID {
			u.Editor = dictEditorState{}
		}
		u.Notice = dictNotice{Text: after}
	})
}

func (c *Controller) dictCloseConfirm() {
	c.setDictUI(func(u *dictUIState) { u.Confirm = dictConfirmState{} })
}

func (c *Controller) dictStartImport() {
	if c.pickImport == nil {
		return
	}
	c.pickImport(func(name string, data []byte, err error) {
		c.post(func() {
			if err != nil {
				c.dictNotice("读取文件失败："+err.Error(), true)
				return
			}
			if name == "" {
				return
			}
			rows, perr := dict.ParseImport(name, data)
			if perr != nil {
				c.dictNotice("无法解析导入文件："+perr.Error(), true)
				return
			}
			snap := c.dictStore.Snapshot()
			plan := dict.PlanImport(snap, snap.ActiveGroupID, rows)
			c.setDictUI(func(u *dictUIState) {
				u.Import = dictImportState{Open: true, FileName: name, Plan: plan}
			})
		})
	})
}

func (c *Controller) dictConfirmImport() {
	view := c.dictUI.Get().Import
	_, err := c.dictStore.Update(func(f *dict.File) error {
		return dict.ApplyImport(f, view.Plan, time.Now())
	})
	if err != nil {
		c.setDictUI(func(u *dictUIState) { u.Import.Err = err.Error() })
		return
	}
	plan := view.Plan
	c.setDictUI(func(u *dictUIState) {
		u.Import = dictImportState{}
		u.Notice = dictNotice{Text: fmt.Sprintf("已导入：新增 %d · 更新 %d · 跳过 %d", plan.Added, plan.Updated, plan.Skipped)}
	})
}

func (c *Controller) dictCloseImport() {
	c.setDictUI(func(u *dictUIState) { u.Import = dictImportState{} })
}

func (c *Controller) dictExport() {
	if c.saveExport == nil || c.dictStore == nil {
		return
	}
	snap := c.dictStore.Snapshot()
	data, err := dict.ExportCSV(snap, snap.ActiveGroupID)
	if err != nil {
		c.dictNotice("导出失败："+err.Error(), true)
		return
	}
	name := "echogo-dictionary-" + safeFileName(dictGroupName(snap, snap.ActiveGroupID)) + ".csv"
	c.saveExport(name, data, func(saved bool, path string, err error) {
		c.post(func() {
			switch {
			case err != nil:
				c.dictNotice("导出失败："+err.Error(), true)
			case saved:
				c.dictNotice("已导出到 "+path, false)
			}
		})
	})
}

func safeFileName(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	if b.Len() == 0 {
		return "dictionary"
	}
	return b.String()
}

func (c *Controller) defaultPickImport(done func(name string, data []byte, err error)) {
	if c.app == nil {
		done("", nil, fmt.Errorf("窗口不可用"))
		return
	}
	c.app.PickFiles(core.PickFilesOptions{
		Types:     []string{".csv", ".txt", ".json"},
		TypesName: "词典文件",
		Title:     "导入词典",
	}, func(files []core.File, err error) {
		if err != nil {
			done("", nil, err)
			return
		}
		if len(files) == 0 {
			done("", nil, nil)
			return
		}
		f := files[0]
		rc, err := f.Open()
		if err != nil {
			done(f.Name, nil, err)
			return
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, dict.MaxImportBytes+1))
		done(f.Name, data, err)
	})
}

func (c *Controller) defaultSaveExport(name string, data []byte, done func(saved bool, path string, err error)) {
	if c.app == nil {
		done(false, "", fmt.Errorf("窗口不可用"))
		return
	}
	c.app.SaveFile(core.SaveOptions{Name: name, MIME: "text/csv", Data: data}, done)
}

func dictGroupName(f dict.File, id string) string {
	for _, g := range f.Groups {
		if g.ID == id {
			return g.Name
		}
	}
	return ""
}

func findDictEntry(f dict.File, id string) (dict.Entry, bool) {
	for _, e := range f.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return dict.Entry{}, false
}
