package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"echogo/internal/config"
	"echogo/internal/dict"
	"echogo/internal/history"
)

type settingsRowSpec struct {
	TestID string
	Title  string
	Desc   string
	Right  core.Node
}

type settingsTone uint8

const (
	settingsToneOK settingsTone = iota
	settingsToneWarn
	settingsToneNeutral
)

func settingsPageNode(testID string, children ...core.Node) core.Node {
	return core.View{
		TestID: testID,
		Style: core.Style{
			Direction: core.Column, FlexGrow: 1, Height: core.Pt(settingsHeight),
			Padding: core.Edges{Top: 26, Right: 30, Bottom: 20, Left: 30},
		},
		Children: children,
	}
}

func settingsHeaderNode(p panelPalette, title, subtitle, badge string, icon *core.SVG, cloud bool) core.Node {
	bg, fg, border := p.SuccessBg.Faded(0.12), p.SuccessText, p.SuccessBg.Faded(0.20)
	if cloud {
		bg, fg, border = p.StateBg, p.Muted, p.CardBorder
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignStart,
			JustifyContent: core.JustifySpaceBetween, Gap: 16,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Column, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{
					core.Text{
						Content: title,
						Style: core.Style{
							FontSize: 22, LineHeight: 27, FontWeight: core.FontWeightBold,
							LetterSpacingEm: -0.02, Color: p.Text,
						},
					},
					core.Text{
						Content: subtitle,
						Style:   core.Style{FontSize: 12.5, LineHeight: 19, Color: p.Muted, Margin: core.Edges{Top: 6}},
					},
				},
			},
			core.View{
				Style: core.Style{
					Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6,
					Height: core.Pt(26), Padding: core.Edges{Left: 10, Right: 10},
					CornerRadius: 13, Background: bg, BorderWidth: 1, BorderColor: border,
					FlexShrink: core.NoShrink,
				},
				Children: []core.Node{
					core.Icon{SVG: icon, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: fg}},
					core.Text{Content: badge, Style: core.Style{FontSize: 11, LineHeight: 15, FontWeight: core.FontWeightSemibold, Color: fg}},
				},
			},
		},
	}
}

func settingsRuleNode(p panelPalette) core.Node {
	return core.View{Style: core.Style{Height: core.Pt(1), Background: p.CardBorder, Margin: core.Edges{Top: 18, Bottom: 14}}}
}

func settingsSectionNode(p panelPalette, title, trailing string) core.Node {
	children := []core.Node{
		core.Text{Content: title, Style: core.Style{FontSize: 12, LineHeight: 16, FontWeight: core.FontWeightSemibold, Color: p.Muted}},
	}
	if trailing != "" {
		children = append(children, core.Text{Content: trailing, Style: core.Style{FontSize: 11, LineHeight: 16, Color: p.Subtle}})
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween, Margin: core.Edges{Bottom: 10},
		},
		Children: children,
	}
}

func settingsCardNode(p panelPalette, rows ...settingsRowSpec) core.Node {
	children := make([]core.Node, 0, len(rows))
	for i, row := range rows {
		left := []core.Node{
			core.Text{
				Content: row.Title,
				Style:   core.Style{FontSize: 12.5, LineHeight: 17, FontWeight: core.FontWeightSemibold, Color: p.Text},
			},
		}
		if row.Desc != "" {
			left = append(left, core.Text{
				Content: row.Desc,
				Style:   core.Style{FontSize: 11, LineHeight: 15, Color: p.Subtle, Margin: core.Edges{Top: 2}},
			})
		}
		rowChildren := []core.Node{
			core.View{
				Style:    core.Style{Direction: core.Column, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: left,
			},
		}
		if row.Right != nil {
			rowChildren = append(rowChildren, row.Right)
		}
		var borders core.Edges
		if i < len(rows)-1 {
			borders.Bottom = 1
		}
		children = append(children, core.View{
			TestID: row.TestID,
			Style: core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
				Padding:     core.Edges{Top: 10, Right: 14, Bottom: 10, Left: 14},
				BorderColor: p.CardBorder, Borders: borders,
			},
			Children: rowChildren,
		})
	}
	return core.View{
		Style: core.Style{
			Direction: core.Column, Background: p.ActionBg, BorderWidth: 1,
			BorderColor: p.CardBorder, CornerRadius: 14, Overflow: core.Hidden,
		},
		Children: children,
	}
}

func settingsValueText(p panelPalette, text, testID string) core.Node {
	return core.Text{
		TestID:  testID,
		Content: text,
		Style:   core.Style{FontSize: 11.5, LineHeight: 16, FontWeight: core.FontWeightMedium, Color: p.Text, WhiteSpace: core.WhiteSpaceNoWrap},
	}
}

func settingsCodeText(p panelPalette, text, testID string) core.Node {
	return core.View{
		Style: core.Style{
			Padding: core.Edges{Top: 4, Right: 7, Bottom: 4, Left: 7}, CornerRadius: 6,
			Background: p.KeyBg, FlexShrink: core.NoShrink, MaxWidth: core.Pt(300),
		},
		Children: []core.Node{
			core.Text{
				TestID:   testID,
				Content:  text,
				MaxLines: 1,
				Style: core.Style{
					FontFamily: core.FontMonospace, FontSize: 10.5, LineHeight: 14,
					Color: p.Muted, WhiteSpace: core.WhiteSpaceNoWrap,
				},
			},
		},
	}
}

func settingsKeycapLabels(raw string) []string {
	key := formatPillKey(raw)
	if key == "" {
		return nil
	}
	var labels []string
	rest := key
	for rest != "" {
		r, size := utf8.DecodeRuneInString(rest)
		if strings.ContainsRune("⌃⌥⇧⌘", r) {
			labels = append(labels, string(r))
			rest = rest[size:]
			continue
		}
		labels = append(labels, rest)
		break
	}
	return labels
}

func settingsKeycaps(p panelPalette, raw, testID string) core.Node {
	labels := settingsKeycapLabels(raw)
	var children []core.Node
	if len(labels) == 0 {
		children = append(children, core.Text{Content: "未设置", Style: core.Style{FontSize: 11.5, LineHeight: 16, Color: p.Subtle}})
	}
	for _, label := range labels {
		children = append(children, core.View{
			Style: core.Style{
				Height: core.Pt(22), MinWidth: core.Pt(22), Padding: core.Edges{Left: 6, Right: 6},
				CornerRadius: 6, BorderWidth: 1, BorderColor: p.CardBorder, Background: p.KeyBg,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style: core.Style{
						FontFamily: core.FontMonospace, FontSize: 10.5, LineHeight: 14,
						FontWeight: core.FontWeightBold, Color: p.KeyText, WhiteSpace: core.WhiteSpaceNoWrap,
					},
				},
			},
		})
	}
	return core.View{
		TestID:   testID,
		Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, FlexShrink: core.NoShrink},
		Children: children,
	}
}

func settingsNoteNode(p panelPalette, title, body string, warn bool) core.Node {
	bg, border, icon, iconColor := p.StateBg, p.CardBorder, lucide.Info(), p.WarnText
	if warn {
		bg, border, icon = p.WarnBg, p.WarnBorder, lucide.TriangleAlert()
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignStart, Gap: 10, Margin: core.Edges{Top: 12},
			Padding:      core.Edges{Top: 10, Right: 12, Bottom: 10, Left: 12},
			CornerRadius: 11, BorderWidth: 1, BorderColor: border, Background: bg,
		},
		Children: []core.Node{
			core.Icon{SVG: icon, Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: iconColor, FlexShrink: core.NoShrink, Margin: core.Edges{Top: 1}}},
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{
					core.Text{Content: title, Style: core.Style{FontSize: 11.5, LineHeight: 16, FontWeight: core.FontWeightBold, Color: p.Text}},
					core.Text{Content: body, Style: core.Style{FontSize: 11, LineHeight: 17, Color: p.Muted, Margin: core.Edges{Top: 2}}},
				},
			},
		},
	}
}

func settingsNoticeNode(p panelPalette, ui settingsUIState) core.Node {
	if ui.Notice == "" {
		return nil
	}
	color := p.SuccessText
	if ui.Err {
		color = p.WarnText
	}
	return core.Text{
		TestID:  "settings-notice",
		Content: ui.Notice,
		Style: core.Style{
			FontSize: 11.5, LineHeight: 17, FontWeight: core.FontWeightMedium,
			Color: color, Margin: core.Edges{Top: 10},
		},
	}
}

func settingsFooterNode(p panelPalette, meta string, icon *core.SVG, actions core.Node) core.Node {
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween,
			Gap: 12, Padding: core.Edges{Top: 13},
			BorderColor: p.CardBorder, Borders: core.Edges{Top: 1},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6,
					FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
				},
				Children: []core.Node{
					core.Icon{SVG: icon, Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: p.Subtle, FlexShrink: core.NoShrink}},
					core.Text{
						TestID: "settings-footmeta", Content: meta, MaxLines: 1,
						Style: core.Style{
							FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
							FontSize: 11, LineHeight: 16, Color: p.Subtle,
						},
					},
				},
			},
			actions,
		},
	}
}

func (c *Controller) settingsCloseActions(p panelPalette, ui settingsUIState) core.Node {
	return core.View{
		Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink},
		Children: []core.Node{
			base.Button{
				TestID: "settings-cancel", Label: "取消",
				OnPress: func(core.PressEvent) { c.settingsCancel() },
				Style:   settingsSecondaryButtonStyle(p),
				Children: []core.Node{
					settingsButtonText("取消", "settings-cancel-label"),
				},
			},
			base.Button{
				TestID: "settings-apply", Label: "完成",
				OnPress: func(core.PressEvent) { c.settingsApply() },
				Style:   settingsPrimaryButtonStyle(p),
				Children: []core.Node{
					settingsButtonText("完成", "settings-apply-label"),
				},
			},
		},
	}
}

func settingsSpacerNode() core.Node {
	return core.View{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(12)}}
}

func settingsDisplayPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if path == home {
			return "~"
		}
		if strings.HasPrefix(path, home+string(os.PathSeparator)) {
			return "~" + strings.TrimPrefix(path, home)
		}
	}
	return path
}

func (c *Controller) settingsDeviceLabel() string {
	id := c.currentInputDevice()
	if strings.TrimSpace(id) == "" {
		return "系统默认麦克风"
	}
	for _, d := range c.micDevices {
		if d.ID == id && strings.TrimSpace(d.Name) != "" {
			return d.Name
		}
	}
	return id
}

func (c *Controller) settingsGeneralMain(cx *core.Scope) core.Node {
	p := panelPaletteFor(cx.Dark())
	ui := c.settingsUI.Get()
	hotkey := formatPillKey(c.cfg.Hotkey)
	silence := "关闭"
	if c.cfg.SilenceAutoStopSeconds > 0 {
		silence = fmt.Sprintf("%d 秒", c.cfg.SilenceAutoStopSeconds)
	}
	conflictKey := hotkey
	if conflictKey == "" {
		conflictKey = "快捷键"
	}
	children := []core.Node{
		settingsHeaderNode(p, "通用", "快捷键、输入设备和听写行为。", "本机设置", lucide.ShieldCheck(), false),
		settingsRuleNode(p),
		settingsSectionNode(p, "快捷键", "3 个可配置快捷键"),
		settingsCardNode(p,
			settingsRowSpec{
				Title: "开始 / 结束听写", Desc: "按一次开始，再按一次结束并粘贴。",
				Right: settingsKeycaps(p, c.cfg.Hotkey, "settings-general-hotkey"),
			},
			settingsRowSpec{
				Title: "取消本次听写", Desc: "丢弃当前录音，不粘贴，也不写入历史。",
				Right: settingsKeycaps(p, c.cfg.CancelHotkey, "settings-general-cancel"),
			},
			settingsRowSpec{
				Title: "粘贴上次结果", Desc: "将最近一次结果粘贴到前台应用。",
				Right: settingsKeycaps(p, pasteLastKey(c.cfg.PasteLastHotkey), "settings-general-paste"),
			},
		),
		core.View{Style: core.Style{Height: core.Pt(14)}},
		settingsSectionNode(p, "输入与行为", "下一次听写生效"),
		settingsCardNode(p,
			settingsRowSpec{
				Title: "输入设备", Desc: "未指定时跟随系统默认麦克风。",
				Right: settingsValueText(p, c.settingsDeviceLabel(), "settings-general-device"),
			},
			settingsRowSpec{
				Title: "静音自动结束", Desc: "连续无声超过该时长后自动结束录音。",
				Right: settingsValueText(p, silence, "settings-general-silence"),
			},
		),
		settingsNoteNode(p, "快捷键冲突时仍可手动听写", fmt.Sprintf("若 %s 被其他应用占用，可以从菜单栏开始和结束听写。", conflictKey), false),
	}
	if notice := settingsNoticeNode(p, ui); notice != nil {
		children = append(children, notice)
	}
	configPath := filepath.Base(c.cfgPath)
	if configPath == "" || configPath == "." {
		configPath = "config.json"
	}
	children = append(children,
		settingsSpacerNode(),
		settingsFooterNode(p, "设置保存在本机 "+configPath, lucide.Lock(), c.settingsCloseActions(p, ui)),
	)
	return settingsPageNode("settings-page-general", children...)
}

func settingsToggleButton(p panelPalette, on bool, onPress func()) core.Node {
	bg := p.Subtle.Faded(0.40)
	justify := core.JustifyStart
	if on {
		bg = p.Accent
		justify = core.JustifyEnd
	}
	return base.Button{
		TestID: "settings-polish-toggle", Label: "启用润色",
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: justify,
			Width: core.Pt(30), Height: core.Pt(18), Padding: core.Edges{Left: 2, Right: 2},
			CornerRadius: 9, Background: bg,
			FocusVisible: &core.Style{OutlineWidth: 2, OutlineOffset: 2, OutlineColor: p.Accent},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width: core.Pt(14), Height: core.Pt(14), CornerRadius: 7, Background: core.RGB(0xffffff),
					Shadows: []core.BoxShadow{{Offset: core.Point{Y: 1}, Blur: 2, Color: p.CardShadowSoft}},
				},
			},
		},
	}
}

func settingsShortURL(raw string) string {
	u := strings.TrimSpace(raw)
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimPrefix(u, "http://")
	return strings.TrimRight(u, "/")
}

func (c *Controller) settingsPolishMain(cx *core.Scope) core.Node {
	p := panelPaletteFor(cx.Dark())
	ui := c.settingsUI.Get()
	cfg := c.cfg.LLM
	children := []core.Node{
		settingsHeaderNode(p, "润色", "用 OpenAI 兼容接口清理口语、补标点，并保留原意。", "云端 · 可关闭", lucide.Cloud(), true),
		settingsRuleNode(p),
		settingsSectionNode(p, "润色模型", "OpenAI 兼容接口"),
		settingsCardNode(p,
			settingsRowSpec{
				Title: "启用润色", Desc: "关闭后直接输出识别原文，不发送任何请求。",
				Right: settingsToggleButton(p, cfg.Enabled, c.settingsTogglePolish),
			},
			settingsRowSpec{
				Title: "模型", Desc: "OpenCode Go 提供的轻量对话模型。",
				Right: settingsCodeText(p, cfg.Model, "settings-polish-model"),
			},
			settingsRowSpec{
				Title: "接口地址", Desc: "OpenAI 兼容的 /chat/completions 接口。",
				Right: settingsCodeText(p, settingsShortURL(cfg.BaseURL), "settings-polish-baseurl"),
			},
		),
		core.View{Style: core.Style{Height: core.Pt(14)}},
		settingsSectionNode(p, "行为", "2 项"),
		settingsCardNode(p,
			settingsRowSpec{
				Title: "最短润色长度", Desc: "更短的片段直接输出识别原文。",
				Right: settingsValueText(p, fmt.Sprintf("%d 个字符", cfg.MinCharsToPolish), "settings-polish-minchars"),
			},
			settingsRowSpec{
				Title: "请求超时", Desc: "超过时限自动回退到识别原文，不阻塞粘贴。",
				Right: settingsValueText(p, fmt.Sprintf("%d 秒", cfg.TimeoutSeconds), "settings-polish-timeout"),
			},
		),
		settingsNoteNode(p, "润色失败不会丢失听写", "接口不可用或超时时，会直接使用本机识别结果。", false),
	}
	if notice := settingsNoticeNode(p, ui); notice != nil {
		children = append(children, notice)
	}
	children = append(children,
		settingsSpacerNode(),
		settingsFooterNode(p, "润色请求发送到上方接口；录音与识别仍在本机", lucide.Cloud(), c.settingsCloseActions(p, ui)),
	)
	return settingsPageNode("settings-page-polish", children...)
}

func settingsStatNode(p panelPalette, label, value, unit, testID string, tone settingsTone) core.Node {
	valueColor := p.Text
	if tone == settingsToneWarn {
		valueColor = p.WarnText
	}
	return core.View{
		Style: core.Style{
			FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
			Background: p.ActionBg, BorderWidth: 1, BorderColor: p.CardBorder,
			CornerRadius: 12, Padding: core.Edges{Top: 9, Right: 12, Bottom: 9, Left: 12},
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{FontSize: 10.5, LineHeight: 14, FontWeight: core.FontWeightSemibold, Color: p.Subtle}},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignBaseline, Gap: 4, Margin: core.Edges{Top: 2}},
				Children: []core.Node{
					core.Text{TestID: testID, Content: value, Style: core.Style{FontSize: 17, LineHeight: 22, FontWeight: core.FontWeightBold, Color: valueColor}},
					core.Text{Content: unit, Style: core.Style{FontSize: 10.5, LineHeight: 14, FontWeight: core.FontWeightMedium, Color: p.Subtle}},
				},
			},
		},
	}
}

func settingsStatRow(children ...core.Node) core.Node {
	return core.View{
		Style:    core.Style{Direction: core.Row, Gap: 10, Margin: core.Edges{Bottom: 14}},
		Children: children,
	}
}

func settingsStatusPill(p panelPalette, label string, tone settingsTone) core.Node {
	bg, fg, dot := p.SuccessBg.Faded(0.12), p.SuccessText, p.SuccessBg
	if tone == settingsToneWarn {
		bg, fg, dot = p.WarnBg, p.WarnText, p.ProcessingDot
	} else if tone == settingsToneNeutral {
		bg, fg, dot = p.StateBg, p.Muted, p.Subtle
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5,
			Height: core.Pt(22), Padding: core.Edges{Left: 8, Right: 8},
			CornerRadius: 11, Background: bg, FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(5), Height: core.Pt(5), CornerRadius: 5, Background: dot}},
			core.Text{Content: label, Style: core.Style{FontSize: 10.5, LineHeight: 14, FontWeight: core.FontWeightSemibold, Color: fg, WhiteSpace: core.WhiteSpaceNoWrap}},
		},
	}
}

func (c *Controller) settingsDictMain(cx *core.Scope) core.Node {
	p := panelPaletteFor(cx.Dark())
	ui := c.settingsUI.Get()
	children := []core.Node{
		settingsHeaderNode(p, "词典", "让专有名词、工具名和中英混输按你希望的方式出现。", "全程本机", lucide.ShieldCheck(), false),
		settingsRuleNode(p),
	}
	if c.dictStore == nil {
		children = append(children,
			settingsNoteNode(p, "词典不可用", "无法读取词典文件，请检查 dictionary.json 的权限或格式。", true),
			settingsSpacerNode(),
			settingsFooterNode(p, "词典保存在 "+settingsDisplayPath(c.cfg.DictionaryPath), lucide.Folder(), c.settingsCloseActions(p, ui)),
		)
		return settingsPageNode("settings-page-dict", children...)
	}
	snap := c.dictSnapshot()
	active := snap.ActiveGroupID
	groupName := dictGroupName(snap, active)
	if groupName == "" {
		groupName = "默认"
	}
	entries := make([]dict.Entry, 0, len(snap.Entries))
	for _, e := range snap.Entries {
		if e.GroupID == active {
			entries = append(entries, e)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Weight > entries[j].Weight
	})
	suggestionUnit := "暂无建议"
	suggestionTone := settingsToneOK
	if n := len(snap.Suggestions); n > 0 {
		suggestionUnit = "条来自历史纠正"
		suggestionTone = settingsToneWarn
	}
	children = append(children,
		settingsStatRow(
			settingsStatNode(p, "分组", fmt.Sprintf("%d", len(snap.Groups)), "个", "settings-dict-stat-groups", settingsToneOK),
			settingsStatNode(p, "词条", fmt.Sprintf("%d", len(snap.Entries)), "条", "settings-dict-stat-entries", settingsToneOK),
			settingsStatNode(p, "待确认建议", fmt.Sprintf("%d", len(snap.Suggestions)), suggestionUnit, "settings-dict-stat-suggestions", suggestionTone),
		),
		settingsSectionNode(p, "当前分组 · "+groupName, "改动立即用于下一次听写"),
	)
	rows := []core.Node{}
	if len(entries) == 0 {
		rows = append(rows, core.View{
			Style: core.Style{Padding: core.Edges{Top: 16, Right: 14, Bottom: 16, Left: 14}, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "还没有词条", Style: core.Style{FontSize: 12, LineHeight: 17, Color: p.Subtle}},
			},
		})
	} else {
		shown := min(len(entries), 4)
		for i, e := range entries[:shown] {
			rows = append(rows, settingsTermRow(p, e, i == shown-1))
		}
	}
	children = append(children,
		core.View{
			Style: core.Style{
				Direction: core.Column, Background: p.ActionBg, BorderWidth: 1,
				BorderColor: p.CardBorder, CornerRadius: 14, Overflow: core.Hidden,
			},
			Children: rows,
		},
		settingsNoteNode(p, "词条会同时进入识别提示与润色提示", "别名会在输出文本里替换为正确写法；停用后保留记录，但不参与识别和润色。", false),
	)
	if notice := settingsNoticeNode(p, ui); notice != nil {
		children = append(children, notice)
	}
	children = append(children,
		settingsSpacerNode(),
		settingsFooterNode(p, "词典保存在 "+settingsDisplayPath(c.cfg.DictionaryPath), lucide.Folder(), c.settingsCloseActions(p, ui)),
	)
	return settingsPageNode("settings-page-dict", children...)
}

func settingsTermRow(p panelPalette, e dict.Entry, last bool) core.Node {
	var borders core.Edges
	if !last {
		borders.Bottom = 1
	}
	statusText, statusColor, dotColor := "启用", p.SuccessText, p.SuccessBg
	if !e.Enabled {
		statusText, statusColor, dotColor = "已停用", p.Subtle, p.Subtle
	}
	return core.View{
		TestID: "settings-dict-entry-" + e.ID,
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
			Padding:     core.Edges{Top: 10, Right: 14, Bottom: 10, Left: 14},
			BorderColor: p.CardBorder, Borders: borders,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Column, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{
					core.Text{Content: e.Term, Style: core.Style{FontSize: 13, LineHeight: 17, FontWeight: core.FontWeightBold, Color: p.Text}},
					core.Text{Content: entryMeta(e), MaxLines: 1, Style: core.Style{FontSize: 11, LineHeight: 15, Color: p.Subtle, Margin: core.Edges{Top: 3}}},
				},
			},
			core.View{
				Style: core.Style{
					Padding: core.Edges{Top: 3, Right: 7, Bottom: 3, Left: 7}, CornerRadius: 5,
					Background: p.KeyBg, FlexShrink: core.NoShrink,
				},
				Children: []core.Node{
					core.Text{Content: fmt.Sprintf("权重 %d", e.Weight), Style: core.Style{FontSize: 10.5, LineHeight: 14, FontWeight: core.FontWeightSemibold, Color: p.Muted, WhiteSpace: core.WhiteSpaceNoWrap}},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5, FlexShrink: core.NoShrink},
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 6, Background: dotColor}},
					core.Text{Content: statusText, Style: core.Style{FontSize: 10.5, LineHeight: 14, FontWeight: core.FontWeightSemibold, Color: statusColor, WhiteSpace: core.WhiteSpaceNoWrap}},
				},
			},
		},
	}
}

func settingsHistoryTitle(e history.Entry) string {
	text := strings.TrimSpace(e.Final)
	if text == "" {
		text = strings.TrimSpace(e.Raw)
	}
	if text == "" {
		if e.Status == history.StatusFailed && e.WAV != "" {
			return "识别失败，已保留录音"
		}
		if e.Status == history.StatusFailed {
			return "识别失败"
		}
		return "（无文本）"
	}
	return history.Preview(text, 34)
}

func settingsHistoryMeta(e history.Entry, now time.Time) string {
	parts := []string{history.ShortTime(e.Time, now)}
	if e.Status == history.StatusFailed {
		parts = append(parts, "失败")
		if msg := strings.TrimSpace(e.Error); msg != "" {
			parts = append(parts, history.Preview(msg, 18))
		}
		if e.WAV != "" {
			parts = append(parts, "可重试")
		}
	} else if e.Polished {
		parts = append(parts, "已润色")
	} else {
		parts = append(parts, "已完成")
	}
	return strings.Join(parts, " · ")
}

func settingsHistoryEntryRow(p panelPalette, e history.Entry, now time.Time, last bool) core.Node {
	var borders core.Edges
	if !last {
		borders.Bottom = 1
	}
	label, tone := "已完成", settingsToneOK
	if e.Status == history.StatusFailed {
		if e.WAV != "" {
			label = "可重试"
		} else {
			label = "失败"
		}
		tone = settingsToneWarn
	} else if e.Polished {
		label = "已润色"
	}
	return core.View{
		TestID: "settings-history-entry-" + e.ID,
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
			Padding:     core.Edges{Top: 10, Right: 14, Bottom: 10, Left: 14},
			BorderColor: p.CardBorder, Borders: borders,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Column, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{
					core.Text{Content: settingsHistoryTitle(e), MaxLines: 1, Style: core.Style{FontSize: 12.5, LineHeight: 17, FontWeight: core.FontWeightSemibold, Color: p.Text}},
					core.Text{Content: settingsHistoryMeta(e, now), MaxLines: 1, Style: core.Style{FontSize: 10.5, LineHeight: 14, Color: p.Subtle, Margin: core.Edges{Top: 3}}},
				},
			},
			settingsStatusPill(p, label, tone),
		},
	}
}

func (c *Controller) settingsHistoryMain(cx *core.Scope) core.Node {
	p := panelPaletteFor(cx.Dark())
	ui := c.settingsUI.Get()
	_ = c.histRev.Get()
	entries := c.historyEntries()
	now := time.Now()
	weekCount, failedCount := 0, 0
	for _, e := range entries {
		if e.Status == history.StatusFailed && e.WAV != "" {
			failedCount++
		}
		if t, err := time.Parse(time.RFC3339, e.Time); err == nil {
			if age := now.Sub(t); age >= 0 && age <= 7*24*time.Hour {
				weekCount++
			}
		}
	}
	hits := 0
	if c.dictStore != nil {
		_ = c.dictRev.Get()
		for _, e := range c.dictStore.Snapshot().Entries {
			hits += e.Hits
		}
	}
	failedUnit, failedTone := "暂无待重试", settingsToneOK
	if failedCount > 0 {
		failedUnit, failedTone = "条可重试", settingsToneWarn
	}
	hitUnit := "暂无命中"
	if hits > 0 {
		hitUnit = "次替换"
	}
	children := []core.Node{
		settingsHeaderNode(p, "历史", "最近听写的结果、状态和保留的录音。", "仅本机", lucide.ShieldCheck(), false),
		settingsRuleNode(p),
		settingsStatRow(
			settingsStatNode(p, "近 7 天", fmt.Sprintf("%d", weekCount), "次听写", "settings-history-stat-week", settingsToneOK),
			settingsStatNode(p, "失败保留", fmt.Sprintf("%d", failedCount), failedUnit, "settings-history-stat-failed", failedTone),
			settingsStatNode(p, "词典命中", fmt.Sprintf("%d", hits), hitUnit, "settings-history-stat-hits", settingsToneOK),
		),
		settingsSectionNode(p, "最近记录", "按时间倒序"),
	}
	rows := []core.Node{}
	if len(entries) == 0 {
		rows = append(rows, core.View{
			Style: core.Style{Padding: core.Edges{Top: 16, Right: 14, Bottom: 16, Left: 14}, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "还没有历史记录", Style: core.Style{FontSize: 12, LineHeight: 17, Color: p.Subtle}},
			},
		})
	} else {
		shown := min(len(entries), 5)
		for i, e := range entries[:shown] {
			rows = append(rows, settingsHistoryEntryRow(p, e, now, i == shown-1))
		}
	}
	children = append(children,
		core.View{
			Style: core.Style{
				Direction: core.Column, Background: p.ActionBg, BorderWidth: 1,
				BorderColor: p.CardBorder, CornerRadius: 14, Overflow: core.Hidden,
			},
			Children: rows,
		},
	)
	if notice := settingsNoticeNode(p, ui); notice != nil {
		children = append(children, notice)
	}
	recordings := settingsDisplayPath(filepath.Join(config.Dir(), "recordings"))
	if recordings == "" {
		recordings = "~/.config/echogo/recordings"
	}
	children = append(children,
		settingsSpacerNode(),
		settingsFooterNode(p, "录音默认保留在 "+recordings, lucide.Clock(), c.settingsCloseActions(p, ui)),
	)
	return settingsPageNode("settings-page-history", children...)
}
