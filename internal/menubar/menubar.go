package menubar

import "fmt"

const (
	PhaseIdle       = "idle"
	PhaseRecording  = "recording"
	PhaseProcessing = "processing"
)

const (
	IDStatus           = "status"
	IDLive             = "live"
	IDToggle           = "toggle"
	IDCancel           = "cancel"
	IDPasteLast        = "paste-last"
	IDRecentHeader     = "recent-header"
	IDOpenHistory      = "open-history"
	IDDictGroups       = "dict-groups"
	IDManageGroups     = "dict-manage-groups"
	IDNewGroup         = "dict-new-group"
	IDAddTerm          = "dict-add"
	IDOpenDict         = "dict-open"
	IDMicrophone       = "microphone"
	IDRefreshMic       = "mic-refresh"
	IDFixAccessibility = "fix-accessibility"
	IDWarnAccess       = "warn-accessibility"
	IDOpenReadiness    = "open-readiness"
	IDRecheckRuntime   = "recheck-runtime"
	IDWarnReadiness    = "warn-readiness"
	IDOpenSettings     = "open-settings"
	IDQuit             = "quit"
)

type Result struct {
	ID      string
	Preview string
	When    string
}

type Group struct {
	ID    string
	Name  string
	Count int
}

type Microphone struct {
	ID   string
	Name string
}

type State struct {
	Phase            string
	Status           string
	Elapsed          string
	LivePreview      string
	Recent           []Result
	Groups           []Group
	ActiveGroupID    string
	Microphones      []Microphone
	ActiveMicID      string
	AccessTrusted    bool
	ReadinessMessage string
	Hotkey           string
	CancelHotkey     string
	PasteLastHotkey  string
}

type Item struct {
	ID        string
	Label     string
	Shortcut  string
	Disabled  bool
	Radio     bool
	Checked   bool
	Separator bool
	Items     []Item
}

func CopyRecentID(id string) string { return "copy-recent:" + id }
func DictGroupID(id string) string  { return "dict-group:" + id }
func MicrophoneID(id string) string { return "mic:" + id }

func sep() Item { return Item{Separator: true} }

func Build(s State) []Item {
	var items []Item
	phase := s.Phase
	if phase == "" {
		phase = PhaseIdle
	}

	header := "EchoGo"
	if phase == PhaseIdle {
		if s.Status != "" {
			header += " · " + s.Status
		}
	} else if phase == PhaseRecording {
		header = "正在录音"
		if s.Elapsed != "" {
			header += " " + s.Elapsed
		}
	} else {
		header = "正在整理"
		if s.Elapsed != "" {
			header += " " + s.Elapsed
		}
	}
	items = append(items, Item{ID: IDStatus, Label: header, Disabled: true})

	if s.ReadinessMessage != "" {
		items = append(items,
			Item{ID: IDWarnReadiness, Label: "本地识别不可用：" + s.ReadinessMessage, Disabled: true},
			Item{ID: IDOpenReadiness, Label: "打开模型与运行时设置…"},
			Item{ID: IDRecheckRuntime, Label: "重新检查本地识别"},
			sep(),
		)
	}
	if !s.AccessTrusted {
		items = append(items,
			Item{ID: IDWarnAccess, Label: "辅助功能未授权：结果只会复制到剪贴板", Disabled: true},
			Item{ID: IDFixAccessibility, Label: "去系统设置授权…"},
			sep(),
		)
	}

	switch phase {
	case PhaseRecording:
		items = append(items,
			Item{ID: IDToggle, Label: "结束并粘贴", Shortcut: s.Hotkey},
			Item{ID: IDCancel, Label: "取消本次录音", Shortcut: s.CancelHotkey},
		)
		if s.LivePreview != "" {
			items = append(items, Item{ID: IDLive, Label: "实时：" + s.LivePreview, Disabled: true})
		}
	case PhaseProcessing:
		items = append(items, Item{ID: IDCancel, Label: "取消整理", Shortcut: s.CancelHotkey})
	default:
		items = append(items, Item{ID: IDToggle, Label: "开始听写", Shortcut: s.Hotkey, Disabled: s.ReadinessMessage != ""})
	}
	items = append(items, Item{ID: IDPasteLast, Label: "粘贴上次结果", Shortcut: s.PasteLastHotkey, Disabled: len(s.Recent) == 0})

	if len(s.Recent) > 0 {
		items = append(items, sep(), Item{ID: IDRecentHeader, Label: "最近结果（点击复制）", Disabled: true})
		for _, r := range s.Recent {
			label := r.Preview
			if r.When != "" {
				label = r.When + " · " + r.Preview
			}
			items = append(items, Item{ID: CopyRecentID(r.ID), Label: label})
		}
	}
	items = append(items, Item{ID: IDOpenHistory, Label: "查看全部历史…"})
	items = append(items, sep())

	locked := phase != PhaseIdle
	groupItems := make([]Item, 0, len(s.Groups)+3)
	for _, g := range s.Groups {
		groupItems = append(groupItems, Item{
			ID:       DictGroupID(g.ID),
			Label:    fmt.Sprintf("%s (%d 条)", g.Name, g.Count),
			Radio:    true,
			Checked:  g.ID == s.ActiveGroupID,
			Disabled: locked,
		})
	}
	groupItems = append(groupItems,
		sep(),
		Item{ID: IDManageGroups, Label: "管理分组…", Disabled: locked},
		Item{ID: IDNewGroup, Label: "新建分组…", Disabled: locked},
	)
	items = append(items,
		Item{ID: IDDictGroups, Label: "词典分组", Items: groupItems},
		Item{ID: IDAddTerm, Label: "添加词条…", Disabled: locked},
		Item{ID: IDOpenDict, Label: "打开词典…"},
	)

	var micItems []Item
	if len(s.Microphones) == 0 {
		micItems = []Item{{ID: MicrophoneID(""), Label: "没有可用的麦克风", Disabled: true}}
	} else {
		micItems = append(micItems, Item{
			ID:       MicrophoneID(""),
			Label:    "系统默认",
			Radio:    true,
			Checked:  s.ActiveMicID == "",
			Disabled: locked,
		})
		for _, m := range s.Microphones {
			micItems = append(micItems, Item{
				ID:       MicrophoneID(m.ID),
				Label:    m.Name,
				Radio:    true,
				Checked:  m.ID == s.ActiveMicID,
				Disabled: locked,
			})
		}
		micItems = append(micItems, sep(), Item{ID: IDRefreshMic, Label: "刷新设备列表", Disabled: locked})
	}
	items = append(items,
		sep(),
		Item{ID: IDMicrophone, Label: "麦克风", Items: micItems},
		sep(),
		Item{ID: IDOpenSettings, Label: "打开设置…", Shortcut: "mod+,"},
		Item{ID: IDQuit, Label: "退出 EchoGo", Shortcut: "mod+q"},
	)
	return items
}
