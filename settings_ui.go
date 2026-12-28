package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"echogo/internal/config"
	"echogo/internal/tinyasr"
)

const (
	settingsWidth  = 920
	settingsHeight = 640
)

func (c *Controller) settingsView(cx *core.Scope) core.Node {
	p := panelPaletteFor(cx.Dark())
	return core.View{
		TestID: "settings-view",
		Style: core.Style{
			Direction:  core.Row,
			Width:      core.Pt(settingsWidth),
			Height:     core.Pt(settingsHeight),
			Background: p.PanelBg,
			Color:      p.Text,
		},
		Children: []core.Node{
			core.Dynamic(func(sc *core.Scope) core.Node { return c.settingsSidebar(sc) }),
			core.View{
				Style: core.Style{
					FlexGrow: 1, MinWidth: core.Pt(0), Height: core.Pt(settingsHeight),
				},
				Children: []core.Node{
					core.Dynamic(func(sc *core.Scope) core.Node { return c.settingsMain(sc) }),
				},
			},
		},
	}
}

func (c *Controller) settingsSidebar(cx *core.Scope) core.Node {
	p := panelPaletteFor(cx.Dark())
	activeTab := normalizeSettingsTab(c.settingsUI.Get().Tab)
	item := func(tab, label string, svg *core.SVG) core.Node {
		active := tab == activeTab
		style := core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9,
			Padding:      core.Edges{Top: 8, Right: 9, Bottom: 8, Left: 9},
			CornerRadius: 9, BorderWidth: 0,
			Color: p.Muted, Opacity: core.Alpha(0.55),
		}
		iconColor := p.Subtle
		if active {
			style.Background = p.CardBg
			style.BorderWidth = 1
			style.BorderColor = p.Accent.Faded(0.28)
			style.Opacity = core.Alpha(1)
			style.Color = p.Text
			iconColor = p.Accent
		}
		return base.Button{
			TestID: "settings-tab-" + tab,
			Label:  label,
			OnPress: func(core.PressEvent) {
				c.settingsSelectTab(tab)
			},
			Style: style,
			Children: []core.Node{
				core.Icon{SVG: svg, Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: iconColor}},
				core.Text{
					Content: label,
					Style: core.Style{
						FontSize: 12.5, LineHeight: 16, FontWeight: core.FontWeightMedium, Color: style.Color,
					},
				},
			},
		}
	}
	return core.View{
		Style: core.Style{
			Direction: core.Column, Width: core.Pt(204), Height: core.Pt(settingsHeight),
			Padding:     core.Edges{Top: 20, Right: 12, Bottom: 16, Left: 12},
			Background:  p.PanelBottom,
			BorderColor: p.CardBorder,
			Borders:     core.Edges{Right: 1},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9,
					Padding: core.Edges{Left: 8, Right: 8, Bottom: 18},
				},
				Children: []core.Node{
					c.panelMark(cx),
					core.Text{
						Content: "EchoGo",
						Style: core.Style{
							FontSize: 14, LineHeight: 18, FontWeight: core.FontWeightBold,
							LetterSpacingEm: -0.01, Color: p.Text,
						},
					},
				},
			},
			core.Text{
				Content: "设置",
				Style: core.Style{
					FontSize: 10.5, LineHeight: 14, FontWeight: core.FontWeightSemibold,
					LetterSpacingEm: 0.08, Color: p.Subtle,
					Padding: core.Edges{Left: 8, Right: 8, Bottom: 6},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Column, Gap: 3},
				Children: []core.Node{
					item(settingsTabGeneral, "通用", lucide.Settings()),
					item(settingsTabASR, "语音识别", lucide.Mic()),
					item(settingsTabPolish, "润色", lucide.Sparkles()),
					item(settingsTabDict, "词典", lucide.BookOpen()),
					item(settingsTabHistory, "历史", lucide.ClockArrowUp()),
				},
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			core.View{
				Style: core.Style{
					Padding:     core.Edges{Top: 12, Left: 8, Right: 8},
					BorderColor: p.CardBorder,
					Borders:     core.Edges{Top: 1},
					Gap:         5,
				},
				Children: []core.Node{
					core.Text{Content: "本地优先", Style: core.Style{FontSize: 10.5, LineHeight: 15, Color: p.Subtle}},
					core.Text{Content: "录音、识别与词典都留在本机。", Style: core.Style{FontSize: 10.5, LineHeight: 15, Color: p.Subtle}},
				},
			},
		},
	}
}

func (c *Controller) settingsMain(cx *core.Scope) core.Node {
	switch normalizeSettingsTab(c.settingsUI.Get().Tab) {
	case settingsTabGeneral:
		return c.settingsGeneralMain(cx)
	case settingsTabPolish:
		return c.settingsPolishMain(cx)
	case settingsTabDict:
		return c.settingsDictMain(cx)
	case settingsTabHistory:
		return c.settingsHistoryMain(cx)
	default:
		return c.settingsASRMain(cx)
	}
}

func (c *Controller) settingsASRMain(cx *core.Scope) core.Node {
	p := panelPaletteFor(cx.Dark())
	ui := c.settingsUI.Get()
	selectedTiny := normalizeASRProvider(ui.Selected) == config.ASRProviderTinyASR

	var feedback core.Node
	if selectedTiny {
		feedback = c.settingsWarningBanner(p)
	} else {
		feedback = c.settingsInfoNote(p)
	}

	var notice core.Node
	if ui.Notice != "" {
		color := p.SuccessText
		if ui.Err {
			color = p.WarnText
		}
		notice = core.Text{
			TestID:  "settings-notice",
			Content: ui.Notice,
			Style: core.Style{
				FontSize: 11.5, LineHeight: 17, FontWeight: core.FontWeightMedium,
				Color: color, Margin: core.Edges{Top: 10},
			},
		}
	}

	metaText, metaIcon := c.settingsFooterMeta(ui)
	metaColor := p.Muted
	if ui.Busy {
		metaColor = p.Accent
	}

	return core.View{
		TestID: "settings-page-asr",
		Style: core.Style{
			Direction: core.Column, FlexGrow: 1, Height: core.Pt(settingsHeight),
			Padding: core.Edges{Top: 26, Right: 30, Bottom: 20, Left: 30},
		},
		Children: []core.Node{
			c.settingsHeader(p),
			core.View{Style: core.Style{Height: core.Pt(1), Background: p.CardBorder, Margin: core.Edges{Top: 18, Bottom: 14}}},
			core.View{
				Style: core.Style{
					Direction: core.Row, AlignItems: core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween, Margin: core.Edges{Bottom: 10},
				},
				Children: []core.Node{
					core.Text{Content: "识别引擎", Style: core.Style{FontSize: 12, LineHeight: 16, FontWeight: core.FontWeightSemibold, Color: p.Muted}},
					core.Text{Content: "2 个可选", Style: core.Style{FontSize: 11, LineHeight: 16, Color: p.Subtle}},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 12},
				Children: []core.Node{
					c.settingsEngineCard(cx, config.ASRProviderOmni),
					c.settingsEngineCard(cx, config.ASRProviderTinyASR),
				},
			},
			feedback,
			notice,
			core.View{Style: core.Style{FlexGrow: 1}},
			core.View{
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
							core.Icon{SVG: metaIcon, Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: metaColor, FlexShrink: core.NoShrink}},
							core.Text{
								TestID: "settings-footmeta", Content: metaText,
								Style: core.Style{FontSize: 11, LineHeight: 16, Color: metaColor},
							},
						},
					},
					c.settingsActions(p, ui),
				},
			},
		},
	}
}

func (c *Controller) settingsHeader(p panelPalette) core.Node {
	local := core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6,
			Height: core.Pt(26), Padding: core.Edges{Left: 10, Right: 10},
			CornerRadius: 13, Background: p.SuccessBg.Faded(0.12),
			BorderWidth: 1, BorderColor: p.SuccessBg.Faded(0.20), FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			core.Icon{SVG: lucide.ShieldCheck(), Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: p.SuccessText}},
			core.Text{Content: "全程本机", Style: core.Style{FontSize: 11, LineHeight: 15, FontWeight: core.FontWeightSemibold, Color: p.SuccessText}},
		},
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
						Content: "语音识别",
						Style: core.Style{
							FontSize: 22, LineHeight: 27, FontWeight: core.FontWeightBold,
							LetterSpacingEm: -0.02, Color: p.Text,
						},
					},
					core.Text{
						Content: "选择本机听写使用的引擎。切换后从下一次录音开始生效。",
						Style:   core.Style{FontSize: 12.5, LineHeight: 19, Color: p.Muted, Margin: core.Edges{Top: 6}},
					},
				},
			},
			local,
		},
	}
}

func (c *Controller) settingsEngineCard(cx *core.Scope, provider string) core.Node {
	p := panelPaletteFor(cx.Dark())
	ui := c.settingsUI.Get()
	selected := normalizeASRProvider(ui.Selected) == provider
	current := c.currentASRProvider()

	name := "Qwen3-ASR"
	tagText := "推荐"
	tagRec := true
	sub := "1.7B · 8-bit · MLX"
	desc := "中文和中英混输最稳，适合技术术语、工具名与日常听写。"
	scene := "中英混输 · 技术术语"
	size := "2.3 GB"
	runtime := "本地 MLX 运行时"
	status := "已就绪"
	statusWarn := false
	if provider == config.ASRProviderTinyASR {
		name = "TinyASR"
		tagText = "轻量"
		tagRec = false
		sub = "INT4 · 中文模型 48 MB"
		desc = "体积小、启动快，适合英文或简单中文；中英混输更容易错字、漏词。"
		scene = "英文 · 简单中文"
		size = "约 48 MB"
		runtime = "本地 CPU"
		status, statusWarn = tinyASRStatus()
	} else if c.readinessFor(config.ASRProviderOmni) != "" {
		status = "缺少运行时或模型"
		statusWarn = true
	}
	hint := "可随时切换"
	if selected {
		hint = "当前选择"
	}
	if current == provider && !ui.Busy {
		hint = "当前在用"
	}

	style := core.Style{
		Direction: core.Column, FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
		Padding:      core.Edges{Top: 15, Right: 15, Bottom: 13, Left: 15},
		CornerRadius: 14, BorderWidth: 1, BorderColor: p.CardBorder,
		Background: p.ActionBg,
	}
	if selected {
		style.BorderWidth = 1.5
		style.BorderColor = p.Accent
		style.Background = p.CardBg
		style.Shadows = []core.BoxShadow{
			{Offset: core.Point{Y: 8}, Blur: 22, Spread: -6, Color: p.Accent.Faded(0.10)},
			{Offset: core.Point{Y: 1}, Blur: 2, Color: p.CardShadowSoft},
		}
	}

	radio := core.View{
		Style: core.Style{
			Width: core.Pt(17), Height: core.Pt(17), CornerRadius: 9, BorderWidth: 1.5,
			BorderColor: p.Subtle, Background: p.CardBg,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			Margin: core.Edges{Top: 1}, FlexShrink: core.NoShrink,
		},
	}
	if selected {
		radio.Style.BorderColor = p.Accent
		radio.Children = []core.Node{
			core.View{Style: core.Style{Width: core.Pt(9), Height: core.Pt(9), CornerRadius: 9, Background: p.Accent}},
		}
	}

	tagBg, tagFg := p.StateBg, p.StateText
	if tagRec {
		tagBg, tagFg = p.WarnBg, p.WarnText
	}
	statusColor := p.SuccessText
	dotColor := p.SuccessBg
	if statusWarn {
		statusColor = p.WarnText
		dotColor = p.ProcessingDot
	}

	return base.Button{
		TestID: "settings-engine-" + asrEngineKey(provider),
		Label:  name,
		OnPress: func(core.PressEvent) {
			c.settingsSelect(provider)
		},
		Style: style,
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignStart, Gap: 10},
				Children: []core.Node{
					radio,
					core.View{
						Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
								Children: []core.Node{
									core.Text{
										Content: name,
										Style: core.Style{
											FontSize: 15, LineHeight: 19, FontWeight: core.FontWeightBold,
											LetterSpacingEm: -0.01, Color: p.Text,
										},
									},
									core.View{
										Style: core.Style{
											Padding:      core.Edges{Top: 4, Right: 6, Bottom: 4, Left: 6},
											CornerRadius: 5, Background: tagBg,
										},
										Children: []core.Node{
											core.Text{Content: tagText, Style: core.Style{FontSize: 10, LineHeight: 10, FontWeight: core.FontWeightSemibold, Color: tagFg}},
										},
									},
								},
							},
							core.Text{
								Content: sub,
								Style:   core.Style{FontSize: 11, LineHeight: 15, Color: p.Subtle, Margin: core.Edges{Top: 4}},
							},
						},
					},
				},
			},
			core.Text{
				Content: desc,
				Style: core.Style{
					FontSize: 12, LineHeight: 18, Color: p.Muted,
					Margin: core.Edges{Top: 11, Bottom: 12}, MinHeight: core.Pt(36),
				},
			},
			core.View{
				Style: core.Style{Direction: core.Column, BorderColor: p.CardBorder, Borders: core.Edges{Top: 1}},
				Children: []core.Node{
					settingsSpecRow(p, "擅长场景", scene),
					settingsSpecRow(p, "模型体积", size),
					settingsSpecRow(p, "运行方式", runtime),
				},
			},
			core.View{
				Style: core.Style{
					Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween,
					Gap: 8, Margin: core.Edges{Top: 11},
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 6, Background: dotColor}},
							core.Text{
								TestID: "settings-engine-status-" + asrEngineKey(provider), Content: status,
								Style: core.Style{FontSize: 11, LineHeight: 16, FontWeight: core.FontWeightSemibold, Color: statusColor},
							},
						},
					},
					core.Text{Content: hint, Style: core.Style{FontSize: 10.5, LineHeight: 15, Color: p.Subtle}},
				},
			},
		},
	}
}

func settingsSpecRow(p panelPalette, label, value string) core.Node {
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween,
			Gap: 8, Padding: core.Edges{Top: 7, Bottom: 7},
			BorderColor: p.CardBorder, Borders: core.Edges{Bottom: 1},
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{FontSize: 11.5, LineHeight: 16, Color: p.Subtle}},
			core.Text{Content: value, Style: core.Style{FontSize: 11.5, LineHeight: 16, FontWeight: core.FontWeightSemibold, Color: p.Text}},
		},
	}
}

func (c *Controller) settingsWarningBanner(p panelPalette) core.Node {
	return core.View{
		TestID: "settings-warning",
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignStart, Gap: 10,
			Margin:       core.Edges{Top: 12},
			Padding:      core.Edges{Top: 11, Right: 12, Bottom: 11, Left: 12},
			CornerRadius: 11, BorderWidth: 1, BorderColor: p.WarnBorder, Background: p.WarnBg,
		},
		Children: []core.Node{
			core.Icon{SVG: lucide.TriangleAlert(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: p.WarnText, FlexShrink: core.NoShrink, Margin: core.Edges{Top: 1}}},
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{
					core.Text{TestID: "settings-warning-title", Content: "中英混输时准确率会明显下降", Style: core.Style{FontSize: 11.5, LineHeight: 16, FontWeight: core.FontWeightBold, Color: p.WarnText}},
					core.Text{
						Content: "TinyASR 更小更快，但中文技术内容容易漏词或误识别（例如把“侧边栏”识别成“特别难”）。若你主要说中文或中英混着说，建议继续使用 Qwen3-ASR。",
						Style:   core.Style{FontSize: 11, LineHeight: 17, Color: p.Muted, Margin: core.Edges{Top: 3}},
					},
				},
			},
		},
	}
}

func (c *Controller) settingsInfoNote(p panelPalette) core.Node {
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignStart, Gap: 10,
			Margin:       core.Edges{Top: 12},
			Padding:      core.Edges{Top: 10, Right: 12, Bottom: 10, Left: 12},
			CornerRadius: 11, BorderWidth: 1, BorderColor: p.CardBorder, Background: p.StateBg,
		},
		Children: []core.Node{
			core.Icon{SVG: lucide.Info(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: p.Subtle, FlexShrink: core.NoShrink, Margin: core.Edges{Top: 1}}},
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{
					core.Text{Content: "经常中英文混着说？", Style: core.Style{FontSize: 11.5, LineHeight: 16, FontWeight: core.FontWeightBold, Color: p.Text}},
					core.Text{
						Content: "含代码、工具名或技术术语的听写，建议保持 Qwen3-ASR；只在想省内存或主要说英文时考虑 TinyASR。",
						Style:   core.Style{FontSize: 11, LineHeight: 17, Color: p.Muted, Margin: core.Edges{Top: 2}},
					},
				},
			},
		},
	}
}

func (c *Controller) settingsFooterMeta(ui settingsUIState) (string, *core.SVG) {
	if ui.Busy {
		return fmt.Sprintf("正在下载 TinyASR 中文模型… %d%%", int(ui.Progress*100)), lucide.Download()
	}
	if normalizeASRProvider(ui.Selected) == config.ASRProviderTinyASR {
		if _, err := tinyasr.LocateHelper(); err != nil {
			return "需要先运行 make tinyasr 安装 TinyASR 组件", lucide.TriangleAlert()
		}
		if !tinyasr.ModelsReady() {
			return "首次使用需下载中文模型约 38 MB", lucide.Download()
		}
	}
	return "识别在本机完成，不上传录音", lucide.Lock()
}

func settingsSecondaryButtonStyle(p panelPalette) core.Style {
	return core.Style{
		Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		Height: core.Pt(34), Padding: core.Edges{Left: 14, Right: 14}, CornerRadius: 9,
		BorderWidth: 1, BorderColor: p.ActionBorder, Background: p.ActionBg, Color: p.ActionText,
		Hover: &core.Style{Background: p.ActionHoverBg, BorderColor: p.ActionHoverBorder, Color: p.ActionHoverText},
	}
}

func settingsPrimaryButtonStyle(p panelPalette) core.Style {
	return core.Style{
		Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		Height: core.Pt(34), Padding: core.Edges{Left: 14, Right: 14}, CornerRadius: 9,
		BorderWidth: 1, BorderColor: p.CTABg, Background: p.CTABg, Color: p.CTAText,
		Hover:   &core.Style{Background: p.CTAHover},
		Shadows: []core.BoxShadow{{Offset: core.Point{Y: 4}, Blur: 12, Color: p.CTAShadow}},
	}
}

func settingsButtonText(label, testID string) core.Node {
	return core.Text{
		TestID:  testID,
		Content: label,
		Style: core.Style{
			FontSize: 12, LineHeight: 16, FontWeight: core.FontWeightSemibold,
			WhiteSpace: core.WhiteSpaceNoWrap,
		},
	}
}

func (c *Controller) settingsActions(p panelPalette, ui settingsUIState) core.Node {
	current := c.currentASRProvider()
	selected := normalizeASRProvider(ui.Selected)
	cancelLabel := "取消"
	if ui.Selected == config.ASRProviderTinyASR && current != config.ASRProviderTinyASR {
		cancelLabel = "保持 Qwen3-ASR"
	}
	applyLabel := "应用"
	if ui.Busy {
		applyLabel = fmt.Sprintf("下载中 %d%%", int(ui.Progress*100))
	} else if selected == config.ASRProviderTinyASR && !tinyasr.ModelsReady() {
		if selected == current {
			applyLabel = "下载模型"
		} else {
			applyLabel = "下载并切换"
		}
	} else if selected == current {
		applyLabel = "完成"
	}

	secondaryStyle := settingsSecondaryButtonStyle(p)
	if ui.Busy {
		secondaryStyle.Opacity = core.Alpha(0.5)
	}
	primaryStyle := settingsPrimaryButtonStyle(p)
	if ui.Busy {
		primaryStyle.Opacity = core.Alpha(0.65)
	}
	return core.View{
		Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink},
		Children: []core.Node{
			base.Button{
				TestID: "settings-cancel", Label: cancelLabel,
				Disabled: func() bool { return c.settingsUI.Get().Busy },
				OnPress:  func(core.PressEvent) { c.settingsCancel() },
				Style:    secondaryStyle,
				Children: []core.Node{settingsButtonText(cancelLabel, "settings-cancel-label")},
			},
			base.Button{
				TestID: "settings-apply", Label: applyLabel,
				Disabled: func() bool { return c.settingsUI.Get().Busy },
				OnPress:  func(core.PressEvent) { c.settingsApply() },
				Style:    primaryStyle,
				Children: []core.Node{settingsButtonText(applyLabel, "settings-apply-label")},
			},
		},
	}
}
