package main

import (
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	panelWidth     = 420
	panelMinHeight = 356
	panelMaxHeight = 480
)

type panelPalette struct {
	PanelTop    core.Color
	PanelBottom core.Color
	PanelBg     core.Color
	Text        core.Color
	Muted       core.Color
	Subtle      core.Color

	CardBg, CardBorder               core.Color
	CardShadowSoft, CardShadowLift   core.Color
	SuccessText, SuccessBg           core.Color
	SuccessIcon, ReadyBg, ReadyIcon  core.Color
	StateBg, StateText, StateIdleDot core.Color
	RecordingDot, ProcessingDot      core.Color
	MarkBg, MarkBorder, MarkShadow   core.Color
	Accent                           core.Color

	CTABg, CTAHover, CTAActive, CTAText   core.Color
	CTAShadow, CTAHighlight               core.Color
	CTAKeyBg, CTAKeyBorder, CTAKeyText    core.Color
	ActionBg, ActionHoverBg               core.Color
	ActionBorder, ActionHoverBorder       core.Color
	ActionText, ActionHoverText           core.Color
	WarnBg, WarnBorder, WarnText          core.Color
	FooterText, KeyBg, KeyBorder, KeyText core.Color
	SpinnerTrack                          core.Color
}

var (
	panelLight = panelPalette{
		PanelTop:          core.RGB(0xfdfcfa),
		PanelBottom:       core.RGB(0xf7f5f0),
		PanelBg:           core.RGB(0xfaf8f4),
		Text:              core.RGB(0x1a1b1e),
		Muted:             core.RGB(0x6a665d),
		Subtle:            core.RGB(0x746f65),
		CardBg:            core.RGB(0xffffff),
		CardBorder:        core.RGBA(0x191814, 0.08),
		CardShadowSoft:    core.RGBA(0x191814, 0.04),
		CardShadowLift:    core.RGBA(0x191814, 0.25),
		SuccessText:       core.RGB(0x41654f),
		SuccessBg:         core.RGB(0x1f9d5f),
		SuccessIcon:       core.RGB(0xffffff),
		ReadyBg:           core.RGB(0xe8e5de),
		ReadyIcon:         core.RGB(0x7a766d),
		StateBg:           core.RGBA(0x17181b, 0.055),
		StateText:         core.RGB(0x62635f),
		StateIdleDot:      core.RGB(0x9b978e),
		RecordingDot:      core.RGB(0xef5a3c),
		ProcessingDot:     core.RGB(0xf59e0b),
		MarkBg:            core.RGB(0x17181b),
		MarkBorder:        core.RGBA(0x000000, 0),
		MarkShadow:        core.RGBA(0x17181b, 0.18),
		Accent:            core.RGB(0xff7e4d),
		CTABg:             core.RGB(0x17181b),
		CTAHover:          core.RGB(0x24262a),
		CTAActive:         core.RGB(0x101114),
		CTAText:           core.RGB(0xfaf8f3),
		CTAShadow:         core.RGBA(0x17181b, 0.55),
		CTAHighlight:      core.RGBA(0xffffff, 0.12),
		CTAKeyBg:          core.RGBA(0xffffff, 0.10),
		CTAKeyBorder:      core.RGBA(0xffffff, 0.16),
		CTAKeyText:        core.RGB(0xf0ede5),
		ActionBg:          core.RGBA(0xffffff, 0.62),
		ActionHoverBg:     core.RGB(0xffffff),
		ActionBorder:      core.RGBA(0x191814, 0.09),
		ActionHoverBorder: core.RGBA(0x191814, 0.16),
		ActionText:        core.RGB(0x3c3f44),
		ActionHoverText:   core.RGB(0x151619),
		WarnBg:            core.RGBA(0xea580c, 0.08),
		WarnBorder:        core.RGBA(0xea580c, 0.20),
		WarnText:          core.RGB(0x9a3f0b),
		FooterText:        core.RGB(0x6a665d),
		KeyBg:             core.RGBA(0x191814, 0.055),
		KeyBorder:         core.RGBA(0x191814, 0.06),
		KeyText:           core.RGB(0x55534e),
		SpinnerTrack:      core.RGBA(0x191814, 0.14),
	}
	panelDark = panelPalette{
		PanelTop:          core.RGB(0x1e1f23),
		PanelBottom:       core.RGB(0x18191c),
		PanelBg:           core.RGB(0x1b1c20),
		Text:              core.RGB(0xf5f2eb),
		Muted:             core.RGB(0xaaa59b),
		Subtle:            core.RGB(0x9a958c),
		CardBg:            core.RGB(0x24252a),
		CardBorder:        core.RGBA(0xffffff, 0.08),
		CardShadowSoft:    core.RGBA(0x000000, 0.22),
		CardShadowLift:    core.RGBA(0x000000, 0.35),
		SuccessText:       core.RGB(0x7cd6a4),
		SuccessBg:         core.RGB(0x249e64),
		SuccessIcon:       core.RGB(0xffffff),
		ReadyBg:           core.RGB(0x3a3b41),
		ReadyIcon:         core.RGB(0xb9b4aa),
		StateBg:           core.RGBA(0xffffff, 0.08),
		StateText:         core.RGB(0xc4bfb5),
		StateIdleDot:      core.RGB(0x8e8a81),
		RecordingDot:      core.RGB(0xff6b4a),
		ProcessingDot:     core.RGB(0xf5a524),
		MarkBg:            core.RGB(0x2c2d33),
		MarkBorder:        core.RGBA(0xffffff, 0.12),
		MarkShadow:        core.RGBA(0x000000, 0.35),
		Accent:            core.RGB(0xe8552f),
		CTABg:             core.RGB(0xf5f2eb),
		CTAHover:          core.RGB(0xffffff),
		CTAActive:         core.RGB(0xe7e2d8),
		CTAText:           core.RGB(0x17181b),
		CTAShadow:         core.RGBA(0x000000, 0.35),
		CTAHighlight:      core.RGBA(0xffffff, 0.65),
		CTAKeyBg:          core.RGBA(0x17181b, 0.10),
		CTAKeyBorder:      core.RGBA(0x17181b, 0.16),
		CTAKeyText:        core.RGB(0x2b2c31),
		ActionBg:          core.RGBA(0xffffff, 0.055),
		ActionHoverBg:     core.RGBA(0xffffff, 0.10),
		ActionBorder:      core.RGBA(0xffffff, 0.10),
		ActionHoverBorder: core.RGBA(0xffffff, 0.20),
		ActionText:        core.RGB(0xddd9d0),
		ActionHoverText:   core.RGB(0xffffff),
		WarnBg:            core.RGBA(0xff8a4c, 0.12),
		WarnBorder:        core.RGBA(0xff8a4c, 0.22),
		WarnText:          core.RGB(0xffb486),
		FooterText:        core.RGB(0xaaa59b),
		KeyBg:             core.RGBA(0xffffff, 0.07),
		KeyBorder:         core.RGBA(0xffffff, 0.08),
		KeyText:           core.RGB(0xd9d4ca),
		SpinnerTrack:      core.RGBA(0xffffff, 0.16),
	}
)

var panelQuickTransition = core.Transition{
	Duration:   160 * time.Millisecond,
	Easing:     core.EaseOut,
	Properties: core.TransitionBackground | core.TransitionBorder | core.TransitionShadow,
}

func panelPaletteFor(dark bool) panelPalette {
	if dark {
		return panelDark
	}
	return panelLight
}

func panelStyleFunc(cx *core.Scope, fn func(panelPalette) core.Style) func() core.Style {
	return func() core.Style { return fn(panelPaletteFor(cx.Dark())) }
}

func panelPrimaryShadow(p panelPalette, y, blur, spread float32) []core.BoxShadow {
	return []core.BoxShadow{
		{Offset: core.Point{Y: core.Points(y)}, Blur: core.Points(blur), Spread: core.Points(spread), Color: p.CTAShadow},
		{Offset: core.Point{Y: 1}, Color: p.CTAHighlight, Inset: true},
	}
}

func panelStatusSuccess(status string) bool {
	status = strings.TrimSpace(status)
	return strings.HasPrefix(status, "已粘贴") || strings.HasPrefix(status, "已复制") || status == "完成"
}

func panelStatusTextColor(p panelPalette, phase, status string) core.Color {
	if phase == phaseIdle && panelStatusSuccess(status) {
		return p.SuccessText
	}
	return p.Muted
}

func panelPhaseDotColor(p panelPalette, phase string) core.Color {
	switch phase {
	case phaseRecording:
		return p.RecordingDot
	case phaseProcessing:
		return p.ProcessingDot
	default:
		return p.StateIdleDot
	}
}

func panelResultStyle(p panelPalette, empty bool) core.Style {
	if empty {
		return core.Style{
			Margin: core.Edges{Top: 12}, FontSize: 20, LineHeight: 27,
			FontWeight: core.FontWeightMedium, Color: p.Subtle,
		}
	}
	return core.Style{
		Margin: core.Edges{Top: 12}, FontSize: 23, LineHeight: 31,
		FontWeight: core.FontWeightSemibold, LetterSpacingEm: -0.01, Color: p.Text,
	}
}

func (c *Controller) panelView(cx *core.Scope) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			return core.Style{
				Direction:  core.Column,
				Width:      core.Pt(panelWidth),
				MinHeight:  core.Pt(panelMinHeight),
				Padding:    core.Edges{Top: 22, Right: 20, Bottom: 16, Left: 20},
				Background: p.PanelBg,
				Gradients:  []core.Gradient{core.LinearGradient(180, p.PanelTop, p.PanelBottom)},
				Color:      p.Text,
			}
		}),
		Children: []core.Node{
			c.panelHeader(cx),
			c.panelResultCard(cx),
			c.panelWarn(cx),
			c.panelPrimary(cx),
			c.panelActions(cx),
			core.View{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(18)}},
			c.panelFooter(cx),
		},
	}
}

func (c *Controller) panelHeader(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween,
			Height: core.Pt(32), FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
				Children: []core.Node{
					c.panelMark(cx),
					core.Text{
						Content: "EchoGo",
						StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
							return core.Style{
								FontSize: 16.5, LineHeight: 20, FontWeight: core.FontWeightBold,
								LetterSpacingEm: -0.02, Color: p.Text,
							}
						}),
					},
				},
			},
			c.panelPhasePill(cx),
		},
	}
}

func (c *Controller) panelMark(cx *core.Scope) core.Node {
	heights := [...]float32{7, 12, 18, 13, 8}
	bars := make([]core.Node, len(heights))
	for i, h := range heights {
		bars[i] = core.View{
			StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
				return core.Style{Width: core.Pt(2.6), Height: core.Pt(core.Points(h)), CornerRadius: 1.3, Background: p.Accent}
			}),
		}
	}
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			return core.Style{
				Width: core.Pt(32), Height: core.Pt(32), CornerRadius: 10,
				BorderWidth: 1, BorderColor: p.MarkBorder, Background: p.MarkBg,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				Shadows: []core.BoxShadow{{Offset: core.Point{Y: 5}, Blur: 12, Spread: -5, Color: p.MarkShadow}},
			}
		}),
		Children: []core.Node{
			core.View{
				Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 2},
				Children: bars,
			},
		},
	}
}

func (c *Controller) panelPhasePill(cx *core.Scope) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6,
				Height: core.Pt(24), Padding: core.Edges{Left: 9, Right: 9},
				CornerRadius: 999, Background: p.StateBg, Color: p.StateText,
			}
		}),
		Children: []core.Node{
			core.View{
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{
						Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 999,
						Background: panelPhaseDotColor(p, c.phase.Get()), FlexShrink: core.NoShrink,
					}
				}),
			},
			core.Text{
				TestID:      "phase",
				ContentFunc: func() string { return phaseLabel(c.phase.Get()) },
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{
						FontSize: 11.5, LineHeight: 14, FontWeight: core.FontWeightMedium,
						LetterSpacingEm: 0.01, Color: p.StateText,
					}
				}),
			},
		},
	}
}

func (c *Controller) panelResultCard(cx *core.Scope) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			return core.Style{
				Direction:    core.Column,
				Margin:       core.Edges{Top: 18},
				Padding:      core.Edges{Top: 17, Right: 17, Bottom: 19, Left: 17},
				CornerRadius: 16,
				BorderWidth:  1,
				BorderColor:  p.CardBorder,
				Background:   p.CardBg,
				Shadows: []core.BoxShadow{
					{Offset: core.Point{Y: 1}, Blur: 2, Color: p.CardShadowSoft},
					{Offset: core.Point{Y: 10}, Blur: 24, Spread: -18, Color: p.CardShadowLift},
				},
			}
		}),
		Children: []core.Node{c.panelCardMeta(cx), c.panelResult(cx)},
	}
}

func (c *Controller) panelCardMeta(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween, Gap: 8,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7,
					FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
				},
				Children: []core.Node{
					c.panelStatusMark(cx),
					core.Text{
						TestID:      "status",
						ContentFunc: func() string { return c.status.Get() },
						MaxLines:    2,
						StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
							return core.Style{
								FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
								FontSize: 12, LineHeight: 18, FontWeight: core.FontWeightMedium,
								LetterSpacingEm: 0.005,
								Color:           panelStatusTextColor(p, c.phase.Get(), c.status.Get()),
							}
						}),
					},
				},
			},
			core.Text{
				ContentFunc: func() string {
					if c.phase.Get() == phaseIdle {
						return "上次听写"
					}
					return "本次听写"
				},
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{
						FontSize: 11, LineHeight: 16, FontWeight: core.FontWeightMedium,
						LetterSpacingEm: 0.03, Color: p.Subtle,
						WhiteSpace: core.WhiteSpaceNoWrap, FlexShrink: core.NoShrink,
					}
				}),
			},
		},
	}
}

func (c *Controller) panelStatusMark(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Width: core.Pt(18), Height: core.Pt(18), FlexShrink: core.NoShrink,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return c.phase.Get() == phaseIdle },
				Then: func(sc *core.Scope) core.Node { return c.panelSuccessMark(sc) },
			},
			core.Show{
				When: func() bool { return c.phase.Get() == phaseRecording },
				Then: func(sc *core.Scope) core.Node { return c.panelRecordingMark(sc) },
			},
			core.Show{
				When: func() bool { return c.phase.Get() == phaseProcessing },
				Then: func(sc *core.Scope) core.Node {
					return c.panelSpinner(sc, func(p panelPalette) core.Color { return p.SpinnerTrack })
				},
			},
		},
	}
}

func (c *Controller) panelSuccessMark(cx *core.Scope) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			bg, fg := p.ReadyBg, p.ReadyIcon
			if panelStatusSuccess(c.status.Get()) {
				bg, fg = p.SuccessBg, p.SuccessIcon
			}
			return core.Style{
				Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 999,
				Background: bg, Color: fg,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				FlexShrink: core.NoShrink,
			}
		}),
		Children: []core.Node{
			core.Icon{SVG: lucide.Check(), Style: core.Style{Width: core.Pt(11), Height: core.Pt(11)}},
		},
	}
}

func (c *Controller) panelRecordingMark(cx *core.Scope) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			return core.Style{
				Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 999,
				Background: p.RecordingDot.Faded(0.18),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				FlexShrink: core.NoShrink,
			}
		}),
		Children: []core.Node{
			core.View{
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 999, Background: p.RecordingDot}
				}),
			},
		},
	}
}

func (c *Controller) panelSpinner(cx *core.Scope, track func(panelPalette) core.Color) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			dim := track(p)
			return core.Style{
				Width: core.Pt(16), Height: core.Pt(16), CornerRadius: 999,
				BorderWidth: 2,
				BorderColors: core.EdgeColors{
					Top: p.Accent, Right: dim, Bottom: dim, Left: dim,
				},
				Animation: core.KeyframeAnimation{Keyframes: core.KeyframesSpin, Duration: 800 * time.Millisecond},
			}
		}),
	}
}

func (c *Controller) panelLiveActive() bool {
	return c.phase.Get() != phaseIdle && strings.TrimSpace(c.partial.Get()) != ""
}

func (c *Controller) panelLastContent() string {
	if s := c.last.Get(); s != "" {
		return s
	}
	return "尚无结果"
}

func (c *Controller) panelResult(cx *core.Scope) core.Node {
	live := c.panelLiveActive
	return core.View{
		Style: core.Style{Direction: core.Column},
		Children: []core.Node{
			core.Show{
				When: live,
				Then: func(sc *core.Scope) core.Node {
					return core.Text{
						TestID:      "live",
						ContentFunc: func() string { return strings.TrimSpace(c.partial.Get()) },
						MaxLines:    2,
						StyleFunc: panelStyleFunc(sc, func(p panelPalette) core.Style {
							return panelResultStyle(p, false)
						}),
					}
				},
			},
			core.Show{
				When: func() bool { return !live() },
				Then: func(sc *core.Scope) core.Node {
					return core.Text{
						TestID:      "last",
						ContentFunc: c.panelLastContent,
						MaxLines:    2,
						StyleFunc: panelStyleFunc(sc, func(p panelPalette) core.Style {
							return panelResultStyle(p, c.last.Get() == "")
						}),
					}
				},
			},
			core.Show{
				When: live,
				Then: func(sc *core.Scope) core.Node {
					return core.View{
						Style: core.Style{
							Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
							Margin: core.Edges{Top: 9},
						},
						Children: []core.Node{
							core.Text{
								Content: "上次结果",
								StyleFunc: panelStyleFunc(sc, func(p panelPalette) core.Style {
									return core.Style{
										FontSize: 11, LineHeight: 16, FontWeight: core.FontWeightMedium,
										LetterSpacingEm: 0.02, Color: p.Subtle, FlexShrink: core.NoShrink,
									}
								}),
							},
							core.Text{
								TestID:      "last",
								ContentFunc: c.panelLastContent,
								MaxLines:    1,
								StyleFunc: panelStyleFunc(sc, func(p panelPalette) core.Style {
									return core.Style{
										FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
										FontSize: 12, LineHeight: 16, FontWeight: core.FontWeightMedium,
										Color: p.Subtle,
									}
								}),
							},
						},
					}
				},
			},
		},
	}
}

func (c *Controller) panelWarn(cx *core.Scope) core.Node {
	return core.Show{
		When: func() bool { return c.warn.Get() != "" },
		Then: func(sc *core.Scope) core.Node {
			return core.View{
				StyleFunc: panelStyleFunc(sc, func(p panelPalette) core.Style {
					return core.Style{
						Direction: core.Row, AlignItems: core.AlignStart, Gap: 8,
						Margin:       core.Edges{Top: 10},
						Padding:      core.Edges{Top: 9, Right: 12, Bottom: 9, Left: 12},
						CornerRadius: 12, BorderWidth: 1, BorderColor: p.WarnBorder,
						Background: p.WarnBg,
					}
				}),
				Children: []core.Node{
					core.Icon{
						SVG: lucide.TriangleAlert(),
						StyleFunc: panelStyleFunc(sc, func(p panelPalette) core.Style {
							return core.Style{
								Width: core.Pt(14), Height: core.Pt(14), Margin: core.Edges{Top: 2},
								Color: p.WarnText, FlexShrink: core.NoShrink,
							}
						}),
					},
					core.Text{
						TestID:      "warn",
						ContentFunc: func() string { return c.warn.Get() },
						MaxLines:    3,
						StyleFunc: panelStyleFunc(sc, func(p panelPalette) core.Style {
							return core.Style{
								FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
								FontSize: 12, LineHeight: 17, FontWeight: core.FontWeightMedium,
								Color: p.WarnText,
							}
						}),
					},
				},
			}
		},
	}
}

func (c *Controller) panelPrimary(cx *core.Scope) core.Node {
	hotkey := formatPillKey(c.cfg.Hotkey)
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10,
			Height: core.Pt(56), Margin: core.Edges{Top: 16}, FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return c.phase.Get() == phaseIdle },
				Then: func(sc *core.Scope) core.Node {
					return c.panelCTAButton(sc, "start", "开始录音", c.Toggle, c.panelMicMark(sc), hotkey)
				},
			},
			core.Show{
				When: func() bool { return c.phase.Get() == phaseRecording },
				Then: func(sc *core.Scope) core.Node {
					return c.panelCTAButton(sc, "stop", "结束录音", c.Toggle, c.panelStopMark(sc), hotkey)
				},
			},
			core.Show{
				When: func() bool { return c.phase.Get() == phaseProcessing },
				Then: func(sc *core.Scope) core.Node { return c.panelProcessingBar(sc) },
			},
			core.Show{
				When: func() bool { return c.phase.Get() != phaseIdle },
				Then: func(sc *core.Scope) core.Node { return c.panelCancelButton(sc) },
			},
		},
	}
}

func (c *Controller) panelCTAButton(cx *core.Scope, testID, label string, onPress func(), leading core.Node, hotkey string) core.Node {
	children := []core.Node{
		leading,
		core.Text{
			Content: label,
			Style: core.Style{
				FlexGrow: 1, FlexShrink: core.Shrink(1), FontSize: 15.5, LineHeight: 20,
				FontWeight: core.FontWeightSemibold, LetterSpacingEm: 0.01,
				WhiteSpace: core.WhiteSpaceNoWrap,
			},
		},
	}
	if hotkey != "" {
		children = append(children, c.panelPrimaryKeycap(cx, hotkey))
	}
	return base.Button{
		TestID:    testID,
		Label:     label,
		OnPress:   func(core.PressEvent) { onPress() },
		StyleFunc: c.panelCTAStyle(cx),
		Children:  children,
	}
}

func (c *Controller) panelCTAStyle(cx *core.Scope) func() core.Style {
	return panelStyleFunc(cx, func(p panelPalette) core.Style {
		return core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10,
			FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
			Height: core.Pt(56), Padding: core.Edges{Left: 16, Right: 16},
			CornerRadius: 16, Background: p.CTABg, Color: p.CTAText,
			Shadows:    panelPrimaryShadow(p, 8, 18, -10),
			Transition: panelQuickTransition,
			Hover: &core.Style{
				Background: p.CTAHover,
				Shadows:    panelPrimaryShadow(p, 12, 24, -12),
			},
			Active:       &core.Style{Background: p.CTAActive},
			FocusVisible: &core.Style{OutlineWidth: 3, OutlineOffset: 2, OutlineColor: p.Accent},
		}
	})
}

func (c *Controller) panelMicMark(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Width: core.Pt(19), Height: core.Pt(19), FlexShrink: core.NoShrink,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		},
		Children: []core.Node{
			core.Icon{
				SVG: lucide.Mic(),
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{Width: core.Pt(19), Height: core.Pt(19), Color: p.Accent}
				}),
			},
		},
	}
}

func (c *Controller) panelStopMark(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Width: core.Pt(19), Height: core.Pt(19), FlexShrink: core.NoShrink,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		},
		Children: []core.Node{
			core.View{
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{Width: core.Pt(10), Height: core.Pt(10), CornerRadius: 3, Background: p.Accent}
				}),
			},
		},
	}
}

func (c *Controller) panelPrimaryKeycap(cx *core.Scope, key string) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			return core.Style{
				Height: core.Pt(24), Padding: core.Edges{Left: 8, Right: 8}, CornerRadius: 7,
				BorderWidth: 1, BorderColor: p.CTAKeyBorder, Background: p.CTAKeyBg,
				Color: p.CTAKeyText, FlexShrink: core.NoShrink,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			}
		}),
		Children: []core.Node{
			core.Text{
				Content: key,
				Style: core.Style{
					FontFamily: core.FontMonospace, FontSize: 11.5, LineHeight: 14,
					FontWeight: core.FontWeightBold, LetterSpacingEm: 0.03,
					WhiteSpace: core.WhiteSpaceNoWrap,
				},
			},
		},
	}
}

func (c *Controller) panelProcessingBar(cx *core.Scope) core.Node {
	return core.View{
		StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10,
				FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
				Height: core.Pt(56), Padding: core.Edges{Left: 16, Right: 16}, CornerRadius: 16,
				Background: p.CTABg, Color: p.CTAText,
				Shadows: panelPrimaryShadow(p, 8, 18, -10),
			}
		}),
		Children: []core.Node{
			c.panelSpinner(cx, func(p panelPalette) core.Color { return p.CTAKeyBorder }),
			core.Text{
				Content: "本地识别中…",
				Style: core.Style{
					FlexGrow: 1, FontSize: 15.5, LineHeight: 20,
					FontWeight: core.FontWeightMedium, LetterSpacingEm: 0.01,
				},
			},
		},
	}
}

func (c *Controller) panelCancelButton(cx *core.Scope) core.Node {
	return base.Button{
		TestID:    "cancel",
		Label:     "取消",
		OnPress:   func(core.PressEvent) { c.Cancel() },
		StyleFunc: c.panelCancelStyle(cx),
		Children: []core.Node{
			core.Icon{
				SVG:   lucide.X(),
				Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Opacity: core.Alpha(0.72)},
			},
			core.Text{
				Content: "取消",
				Style: core.Style{
					FontSize: 13.5, LineHeight: 18, FontWeight: core.FontWeightMedium,
					WhiteSpace: core.WhiteSpaceNoWrap,
				},
			},
		},
	}
}

func (c *Controller) panelCancelStyle(cx *core.Scope) func() core.Style {
	return panelStyleFunc(cx, func(p panelPalette) core.Style {
		return core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 5,
			Width: core.Pt(84), Height: core.Pt(56), Padding: core.Edges{Left: 10, Right: 10},
			CornerRadius: 16, BorderWidth: 1, BorderColor: p.ActionBorder,
			Background: p.ActionBg, Color: p.ActionText, FlexShrink: core.NoShrink,
			Transition:   panelQuickTransition,
			Hover:        &core.Style{Background: p.ActionHoverBg, BorderColor: p.ActionHoverBorder, Color: p.ActionHoverText},
			Active:       &core.Style{Background: p.ActionHoverBg, BorderColor: p.ActionHoverBorder, Color: p.ActionHoverText},
			FocusVisible: &core.Style{OutlineWidth: 2, OutlineOffset: 2, OutlineColor: p.Accent},
		}
	})
}

func (c *Controller) panelActions(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Direction: core.Row, Gap: 8, Height: core.Pt(42),
			Margin: core.Edges{Top: 10}, FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			c.panelActionButton(cx, "copy", "复制上次", lucide.Copy(), c.copyLast),
			c.panelActionButton(cx, "open-settings", "打开设置", lucide.Settings(), c.openSettings),
			c.panelActionButton(cx, "accessibility", "辅助功能权限", lucide.Accessibility(), c.guideAccessibility),
		},
	}
}

func (c *Controller) panelActionButton(cx *core.Scope, testID, label string, svg *core.SVG, onPress func()) core.Node {
	return base.Button{
		TestID:    testID,
		Label:     label,
		OnPress:   func(core.PressEvent) { onPress() },
		StyleFunc: c.panelActionStyle(cx),
		Children: []core.Node{
			core.Icon{
				SVG:   svg,
				Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Opacity: core.Alpha(0.72), FlexShrink: core.NoShrink},
			},
			core.Text{
				Content: label,
				Style: core.Style{
					FontSize: 12.5, LineHeight: 16, FontWeight: core.FontWeightMedium,
					WhiteSpace: core.WhiteSpaceNoWrap,
				},
			},
		},
	}
}

func (c *Controller) panelActionStyle(cx *core.Scope) func() core.Style {
	return panelStyleFunc(cx, func(p panelPalette) core.Style {
		return core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 6,
			FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
			Height: core.Pt(42), Padding: core.Edges{Left: 6, Right: 6},
			CornerRadius: 12, BorderWidth: 1, BorderColor: p.ActionBorder,
			Background: p.ActionBg, Color: p.ActionText,
			Transition:   panelQuickTransition,
			Hover:        &core.Style{Background: p.ActionHoverBg, BorderColor: p.ActionHoverBorder, Color: p.ActionHoverText},
			Active:       &core.Style{Background: p.ActionHoverBg, BorderColor: p.ActionHoverBorder, Color: p.ActionHoverText},
			FocusVisible: &core.Style{OutlineWidth: 2, OutlineOffset: 2, OutlineColor: p.Accent},
		}
	})
}

func (c *Controller) panelFooter(cx *core.Scope) core.Node {
	hotkey := formatPillKey(c.cfg.Hotkey)
	cancelKey := formatPillKey(c.cfg.CancelHotkey)
	var children []core.Node
	if hotkey != "" {
		children = append(children, c.panelFooterHint(cx, hotkey, "按一次开始，再按一次结束并粘贴"))
	}
	if cancelKey != "" {
		children = append(children, c.panelFooterHint(cx, cancelKey, "取消"))
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween, Gap: 10,
			Height: core.Pt(20), FlexShrink: core.NoShrink,
		},
		Children: children,
	}
}

func (c *Controller) panelFooterHint(cx *core.Scope, key, label string) core.Node {
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, FlexShrink: core.NoShrink},
		Children: []core.Node{
			core.View{
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{
						Height: core.Pt(20), Padding: core.Edges{Left: 6, Right: 6}, CornerRadius: 5,
						BorderWidth: 1, BorderColor: p.KeyBorder, Background: p.KeyBg, Color: p.KeyText,
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
					}
				}),
				Children: []core.Node{
					core.Text{
						Content: key,
						Style: core.Style{
							FontFamily: core.FontMonospace, FontSize: 10.5, LineHeight: 14,
							FontWeight: core.FontWeightBold, LetterSpacingEm: 0.02,
							WhiteSpace: core.WhiteSpaceNoWrap,
						},
					},
				},
			},
			core.Text{
				Content: label,
				StyleFunc: panelStyleFunc(cx, func(p panelPalette) core.Style {
					return core.Style{
						FontSize: 11.5, LineHeight: 20, FontWeight: core.FontWeightNormal,
						Color: p.FooterText, WhiteSpace: core.WhiteSpaceNoWrap,
					}
				}),
			},
		},
	}
}
