package main

import (
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"echogo/internal/paste"
)

const (
	pillWidth         = 424
	pillHeight        = 56
	pillLeadWidth     = 50
	capsuleDoneLinger = 1200 * time.Millisecond
)

func formatPillKey(raw string) string {
	parts := strings.Split(strings.TrimSpace(raw), "+")
	if len(parts) == 0 {
		return ""
	}
	var mods strings.Builder
	key := ""
	for i, part := range parts {
		token := strings.ToLower(strings.TrimSpace(part))
		if i == len(parts)-1 {
			key = token
			continue
		}
		switch token {
		case "alt", "opt", "option":
			mods.WriteString("⌥")
		case "ctrl", "control":
			mods.WriteString("⌃")
		case "shift":
			mods.WriteString("⇧")
		case "cmd", "command", "meta", "super", "mod", "win":
			mods.WriteString("⌘")
		}
	}
	return mods.String() + pillKeyName(key)
}

func pillKeyName(name string) string {
	switch name {
	case "":
		return ""
	case "escape", "esc":
		return "Esc"
	case "space":
		return "Space"
	case "enter", "return":
		return "↩"
	case "tab":
		return "Tab"
	case "backspace":
		return "⌫"
	case "delete":
		return "⌦"
	case "up":
		return "↑"
	case "down":
		return "↓"
	case "left":
		return "←"
	case "right":
		return "→"
	}
	r := []rune(name)
	if len(r) == 0 {
		return ""
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func capsuleSpeech(partial string) string {
	return strings.TrimSpace(partial)
}

func tailForPill(s string, budget float32) string {
	rs := []rune(strings.TrimSpace(s))
	used := float32(0)
	i := len(rs)
	for i > 0 {
		w := pillRuneWidth(rs[i-1])
		if used+w > budget && i < len(rs) {
			break
		}
		used += w
		i--
	}
	return string(rs[i:])
}

func pillRuneWidth(r rune) float32 {
	if r == ' ' {
		return 4
	}
	if r < 0x2E80 {
		return 7.6
	}
	return 14
}

func capsuleDoneLabel(o paste.Outcome) string {
	switch o {
	case paste.Pasted:
		return "已粘贴到前台应用"
	case paste.CopiedNeedsAccessibility, paste.CopiedTargetChanged:
		return "已复制到剪贴板"
	default:
		return "完成"
	}
}

type capsuleKind uint8

const (
	capsuleHidden capsuleKind = iota
	capsuleRecording
	capsuleProcessing
	capsuleDone
)

type capsuleState struct {
	kind capsuleKind
	text string
}

func (s capsuleState) visible() bool { return s.kind != capsuleHidden }

func (c *Controller) setCapsuleState(next capsuleState) {
	prev := c.capsuleState.Get()
	if prev == next {
		return
	}
	c.stopCapsuleTimer()
	c.capsuleState.Set(next)
	if prev.visible() == next.visible() {
		return
	}
	if next.visible() {
		c.showCapsule()
	} else {
		c.hideCapsule()
	}
}

func (c *Controller) stopCapsuleTimer() {
	if c.capsuleTimerStop != nil {
		c.capsuleTimerStop()
		c.capsuleTimerStop = nil
	}
}

func (c *Controller) showCapsuleDone(outcome paste.Outcome) {
	c.stopCapsuleTimer()
	c.setCapsuleState(capsuleState{kind: capsuleDone, text: capsuleDoneLabel(outcome)})
	c.capsuleTimerStop = c.app.AfterFunc(capsuleDoneLinger, func() {
		c.capsuleTimerStop = nil
		if c.capsuleState.Get().kind != capsuleDone {
			return
		}
		c.setCapsuleState(capsuleState{})
	})
}

func (c *Controller) capsuleView(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Direction:      core.Row,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyEnd,
			Width:          core.Pt(pillWidth),
			Height:         core.Pt(pillHeight),
		},
		Children: []core.Node{
			core.Show{When: func() bool { return c.capsuleState.Get().kind == capsuleDone }, Then: func(*core.Scope) core.Node {
				return c.capsuleDonePill()
			}},
			core.Show{When: func() bool {
				kind := c.capsuleState.Get().kind
				return kind == capsuleRecording || kind == capsuleProcessing
			}, Then: func(*core.Scope) core.Node { return c.capsuleDarkPill() }},
		},
	}
}

func (c *Controller) capsuleDonePill() core.Node {
	return core.View{
		TestID: "capsule-done",
		Style: core.Style{
			Direction:       core.Row,
			AlignItems:      core.AlignCenter,
			Gap:             9,
			Height:          core.Pt(52),
			Padding:         core.Edges{Left: 14, Right: 18},
			CornerRadius:    26,
			BorderWidth:     1,
			BorderColor:     core.RGBA(0x0f172a, 0.08),
			Background:      core.RGBA(0xffffff, 0.94),
			BackdropFilters: []core.Filter{core.Blur(20)},
			Shadows:         []core.BoxShadow{{Offset: core.Point{Y: 1}, Color: core.RGBA(0xffffff, 0.9), Inset: true}},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 999,
					Background: core.RGB(0x22c55e), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				},
				Children: []core.Node{
					core.Icon{SVG: lucide.Check(), Style: core.Style{Width: core.Pt(11), Height: core.Pt(11), Color: core.RGB(0xffffff)}},
				},
			},
			core.Text{
				TestID: "capsule-done-text",
				Style: core.Style{
					FontSize: 14, LineHeight: 20, FontWeight: core.FontWeightMedium, Color: core.RGB(0x18181b),
				},
				ContentFunc: func() string { return c.capsuleState.Get().text },
			},
		},
	}
}

func (c *Controller) capsuleDarkPill() core.Node {
	recording := func() bool { return c.capsuleState.Get().kind == capsuleRecording }
	processing := func() bool { return c.capsuleState.Get().kind == capsuleProcessing }
	hotkey := formatPillKey(c.cfg.Hotkey)
	cancelKey := formatPillKey(c.cfg.CancelHotkey)
	children := []core.Node{
		core.View{
			Style: core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10,
				Width: core.Pt(pillLeadWidth), Height: core.Pt(24),
				FlexShrink: core.NoShrink, Margin: core.Edges{Right: 10},
			},
			Children: []core.Node{
				showIf(recording, c.capsuleDot()),
				showIf(recording, c.capsuleWaveform()),
				showIf(processing, c.capsuleSpinner()),
			},
		},
		c.capsuleSay(pillTextBudget(hotkey, cancelKey)),
		core.View{Style: core.Style{Width: core.Pt(1), Height: core.Pt(20), Background: core.RGBA(0xffffff, 0.12), FlexShrink: core.NoShrink}},
	}
	keyChildren := []core.Node{}
	if hotkey != "" {
		keyChildren = append(keyChildren, showIf(recording, pillPair(hotkey, "结束")))
	}
	if cancelKey != "" {
		keyChildren = append(keyChildren, pillPair(cancelKey, "取消"))
	}
	children = append(children, core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10,
			FlexShrink: core.NoShrink, Padding: core.Edges{Left: 12},
		},
		Children: keyChildren,
	})
	return core.View{
		TestID: "capsule",
		Style: core.Style{
			Direction:       core.Row,
			AlignItems:      core.AlignCenter,
			Width:           core.Pt(pillWidth),
			Height:          core.Pt(pillHeight),
			Padding:         core.Edges{Left: 16, Right: 12},
			CornerRadius:    28,
			BorderWidth:     1,
			BorderColor:     core.RGBA(0xffffff, 0.10),
			Background:      core.RGBA(0x18181b, 0.86),
			BackdropFilters: []core.Filter{core.Blur(24), core.Saturate(1.5)},
			Shadows:         []core.BoxShadow{{Offset: core.Point{Y: 1}, Color: core.RGBA(0xffffff, 0.08), Inset: true}},
		},
		Children: children,
	}
}

func pillPair(key, label string) core.Node {
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Height: core.Pt(18), Padding: core.Edges{Left: 5, Right: 5},
					BorderWidth: 1, BorderColor: core.RGBA(0xffffff, 0.14),
					Background: core.RGBA(0xffffff, 0.10), CornerRadius: 5,
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				},
				Children: []core.Node{
					core.Text{
						Style: core.Style{
							FontFamily: core.FontMonospace, FontSize: 10, LineHeight: 12,
							FontWeight: core.FontWeightSemibold, Color: core.RGB(0xe4e4e7),
						},
						Content: key,
					},
				},
			},
			core.Text{Style: core.Style{FontSize: 11, LineHeight: 16, Color: core.RGB(0xa1a1aa)}, Content: label},
		},
	}
}

func (c *Controller) capsuleDot() core.Node {
	return core.View{
		Style: core.Style{
			Width: core.Pt(10), Height: core.Pt(10), CornerRadius: 999,
			Background: core.RGB(0xef4444),
			Shadows: []core.BoxShadow{
				{Spread: 4, Color: core.RGBA(0xef4444, 0.20)},
				{Blur: 12, Color: core.RGBA(0xef4444, 0.45)},
			},
			Animation: core.KeyframeAnimation{Keyframes: core.KeyframesPulse, Duration: 1600 * time.Millisecond},
		},
	}
}

var capsuleBarHeights = [...]float32{8, 15, 23, 13, 19, 9}

func (c *Controller) capsuleWaveform() core.Node {
	bars := make([]core.Node, len(capsuleBarHeights))
	for i, h := range capsuleBarHeights {
		bars[i] = core.View{
			Style: core.Style{
				Width: core.Pt(3), Height: core.Pt(core.Points(h)), CornerRadius: 2, Background: core.RGB(0xf4f4f5),
				Animation: core.KeyframeAnimation{
					Keyframes: core.KeyframesPulse,
					Duration:  time.Second,
					Delay:     time.Duration(i) * 110 * time.Millisecond,
				},
			},
		}
	}
	return core.View{
		StyleFunc: func() core.Style {
			st := core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 2.5, Height: core.Pt(24),
			}
			if c.capsuleState.Get().kind == capsuleRecording && capsuleSpeech(c.partial.Get()) == "" {
				st.Opacity = core.Alpha(0.42)
			}
			return st
		},
		Children: bars,
	}
}

func (c *Controller) capsuleSpinner() core.Node {
	dim := core.RGBA(0xffffff, 0.22)
	return core.View{
		Style: core.Style{
			Width: core.Pt(15), Height: core.Pt(15), CornerRadius: 999,
			BorderWidth: 2,
			BorderColors: core.EdgeColors{
				Top: core.RGB(0x7dd3fc), Right: dim, Bottom: dim, Left: dim,
			},
			Animation: core.KeyframeAnimation{Keyframes: core.KeyframesSpin, Duration: 800 * time.Millisecond},
		},
	}
}

func pillTextBudget(hotkey, cancelKey string) float32 {
	content := float32(0)
	first := true
	for _, key := range []string{hotkey, cancelKey} {
		if key == "" {
			continue
		}
		if !first {
			content += 10
		}
		first = false
		content += 12 + float32(len([]rune(key)))*6.2 + 5 + 22
	}
	budget := float32(pillWidth-16-12) - float32(60+10+1+12) - content - 4
	if budget < 60 {
		return 60
	}
	return budget
}

func (c *Controller) capsuleSay(budget float32) core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			st := core.Style{
				Direction: core.Column, JustifyContent: core.JustifyCenter,
				FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
				Height: core.Pt(20), Margin: core.Edges{Right: 10}, Overflow: core.Hidden,
			}
			if c.capsuleState.Get().kind == capsuleRecording && capsuleSpeech(c.partial.Get()) != "" {
				mask := pillFadeMask()
				st.Mask = &mask
			}
			return st
		},
		Children: []core.Node{
			core.Text{
				TestID:   "capsule-text",
				MaxLines: 1,
				StyleFunc: func() core.Style {
					st := core.Style{
						FlexGrow: 1, FontSize: 14, LineHeight: 20,
						FontWeight: core.FontWeightMedium, Color: core.RGB(0xfafafa),
					}
					if c.capsuleState.Get().kind == capsuleRecording && capsuleSpeech(c.partial.Get()) == "" {
						st.FontWeight = core.FontWeightNormal
						st.Color = core.RGB(0xa1a1aa)
					}
					return st
				},
				ContentFunc: func() string {
					switch c.capsuleState.Get().kind {
					case capsuleRecording:
						if live := capsuleSpeech(c.partial.Get()); live != "" {
							return tailForPill(live, budget)
						}
						return "正在聆听…"
					case capsuleProcessing:
						return "正在本地识别…"
					default:
						return ""
					}
				},
			},
		},
	}
}

func pillFadeMask() core.Gradient {
	g := core.LinearGradient(90, core.Transparent, core.RGB(0))
	g.Stops[1].At = core.Pt(26)
	return g
}
