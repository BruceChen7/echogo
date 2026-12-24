package menubar

import (
	"strings"
	"testing"
)

func find(items []Item, id string) (Item, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
		if len(it.Items) > 0 {
			if got, ok := find(it.Items, id); ok {
				return got, true
			}
		}
	}
	return Item{}, false
}

func findPrefix(items []Item, prefix string) (Item, bool) {
	for _, it := range items {
		if strings.HasPrefix(it.ID, prefix) {
			return it, true
		}
		if len(it.Items) > 0 {
			if got, ok := findPrefix(it.Items, prefix); ok {
				return got, true
			}
		}
	}
	return Item{}, false
}

func baseState() State {
	return State{
		Phase:           PhaseIdle,
		Status:          "就绪",
		Recent:          []Result{{ID: "r1", Preview: "今天下午把本地识别…", When: "10:24"}, {ID: "r2", Preview: "整理 review", When: "昨天"}},
		Groups:          []Group{{ID: "work", Name: "工作", Count: 2}, {ID: "daily", Name: "日常", Count: 1}},
		ActiveGroupID:   "work",
		Microphones:     []Microphone{{ID: "m1", Name: "MacBook 麦克风"}, {ID: "m2", Name: "AirPods"}},
		ActiveMicID:     "m1",
		AccessTrusted:   true,
		Hotkey:          "alt+space",
		CancelHotkey:    "escape",
		PasteLastHotkey: "ctrl+alt+v",
	}
}

func TestBuildIdle(t *testing.T) {
	items := Build(baseState())
	status, ok := find(items, IDStatus)
	if !ok || status.Label != "EchoGo · 就绪" || !status.Disabled {
		t.Errorf("status = %+v ok=%v", status, ok)
	}
	toggle, ok := find(items, IDToggle)
	if !ok || toggle.Label != "开始听写" || toggle.Shortcut != "alt+space" || toggle.Disabled {
		t.Errorf("toggle = %+v ok=%v", toggle, ok)
	}
	paste, ok := find(items, IDPasteLast)
	if !ok || paste.Label != "粘贴上次结果" || paste.Shortcut != "ctrl+alt+v" || paste.Disabled {
		t.Errorf("paste = %+v ok=%v", paste, ok)
	}
	recent, ok := find(items, CopyRecentID("r1"))
	if !ok || recent.Label != "10:24 · 今天下午把本地识别…" || recent.Disabled {
		t.Errorf("recent = %+v ok=%v", recent, ok)
	}
	if _, ok := find(items, IDOpenHistory); !ok {
		t.Error("missing open history")
	}
	group, ok := find(items, DictGroupID("work"))
	if !ok || !group.Radio || !group.Checked || group.Disabled || group.Label != "工作 (2 条)" {
		t.Errorf("group = %+v ok=%v", group, ok)
	}
	other, _ := find(items, DictGroupID("daily"))
	if other.Checked || other.Disabled {
		t.Errorf("daily = %+v", other)
	}
	manage, _ := find(items, IDManageGroups)
	newGroup, _ := find(items, IDNewGroup)
	if manage.Disabled || newGroup.Disabled {
		t.Errorf("group management disabled: %+v %+v", manage, newGroup)
	}
	sysMic, ok := find(items, MicrophoneID(""))
	if !ok || !sysMic.Radio || sysMic.Checked {
		t.Errorf("system mic = %+v ok=%v", sysMic, ok)
	}
	mic, _ := find(items, MicrophoneID("m1"))
	if !mic.Checked || !mic.Radio {
		t.Errorf("m1 = %+v", mic)
	}
	settings, _ := find(items, IDOpenSettings)
	quit, _ := find(items, IDQuit)
	if settings.Shortcut != "mod+," || quit.Shortcut != "mod+q" {
		t.Errorf("settings=%+v quit=%+v", settings, quit)
	}
	if _, ok := find(items, IDWarnAccess); ok {
		t.Error("accessibility warning shown when trusted")
	}
	if _, ok := find(items, IDWarnReadiness); ok {
		t.Error("readiness warning shown when ready")
	}
}

func TestBuildRecordingAndProcessing(t *testing.T) {
	s := baseState()
	s.Phase = PhaseRecording
	s.Elapsed = "0:04"
	s.LivePreview = "实时文字"
	items := Build(s)
	toggle, ok := find(items, IDToggle)
	if !ok || toggle.Label != "结束并粘贴" || toggle.Shortcut != "alt+space" || toggle.Disabled {
		t.Errorf("recording toggle = %+v ok=%v", toggle, ok)
	}
	cancel, ok := find(items, IDCancel)
	if !ok || cancel.Label != "取消本次录音" || cancel.Shortcut != "escape" {
		t.Errorf("recording cancel = %+v ok=%v", cancel, ok)
	}
	live, ok := find(items, IDLive)
	if !ok || live.Label != "实时：实时文字" || !live.Disabled {
		t.Errorf("live = %+v ok=%v", live, ok)
	}
	for _, id := range []string{DictGroupID("work"), IDManageGroups, IDNewGroup, IDAddTerm, MicrophoneID("m1"), IDRefreshMic} {
		it, ok := find(items, id)
		if !ok || !it.Disabled {
			t.Errorf("%s should be disabled while recording: %+v ok=%v", id, it, ok)
		}
	}
	openDict, _ := find(items, IDOpenDict)
	if openDict.Disabled {
		t.Error("open dictionary should stay enabled while recording")
	}
	paste, _ := find(items, IDPasteLast)
	if paste.Disabled {
		t.Error("paste last should stay enabled while recording")
	}

	s.Phase = PhaseProcessing
	s.Elapsed = "0:05"
	items = Build(s)
	if _, ok := find(items, IDToggle); ok {
		t.Error("processing should not show toggle")
	}
	cancel, ok = find(items, IDCancel)
	if !ok || cancel.Label != "取消整理" {
		t.Errorf("processing cancel = %+v ok=%v", cancel, ok)
	}
	if live, ok := find(items, IDLive); ok {
		t.Errorf("processing should not show live: %+v", live)
	}
	status, _ := find(items, IDStatus)
	if status.Label != "正在整理 0:05" {
		t.Errorf("processing status = %q", status.Label)
	}
}

func TestBuildWarningsAndEmptyStates(t *testing.T) {
	s := baseState()
	s.AccessTrusted = false
	items := Build(s)
	warn, ok := find(items, IDWarnAccess)
	if !ok || !warn.Disabled || !strings.Contains(warn.Label, "辅助功能未授权") {
		t.Errorf("access warning = %+v ok=%v", warn, ok)
	}
	fix, ok := find(items, IDFixAccessibility)
	if !ok || fix.Disabled {
		t.Errorf("fix access = %+v ok=%v", fix, ok)
	}
	toggle, _ := find(items, IDToggle)
	if toggle.Disabled {
		t.Error("toggle should stay enabled without accessibility")
	}

	s = baseState()
	s.ReadinessMessage = "找不到 Qwen3-ASR 本地模型"
	items = Build(s)
	warn, ok = find(items, IDWarnReadiness)
	if !ok || !warn.Disabled || !strings.Contains(warn.Label, "找不到 Qwen3-ASR") {
		t.Errorf("readiness warning = %+v ok=%v", warn, ok)
	}
	if _, ok := find(items, IDOpenReadiness); !ok {
		t.Error("missing open readiness action")
	}
	if _, ok := find(items, IDRecheckRuntime); !ok {
		t.Error("missing recheck action")
	}
	toggle, _ = find(items, IDToggle)
	if !toggle.Disabled {
		t.Error("toggle should be disabled when local recognition unavailable")
	}

	s = baseState()
	s.Recent = nil
	s.Microphones = nil
	s.PasteLastHotkey = ""
	items = Build(s)
	paste, _ := find(items, IDPasteLast)
	if !paste.Disabled || paste.Shortcut != "" {
		t.Errorf("empty recent paste = %+v", paste)
	}
	if _, ok := findPrefix(items, "copy-recent:"); ok {
		t.Error("recent rows present with no recent results")
	}
	if _, ok := find(items, IDRecentHeader); ok {
		t.Error("recent header present with no recent results")
	}
	mic, ok := find(items, IDMicrophone)
	if !ok || len(mic.Items) != 1 || !mic.Items[0].Disabled || mic.Items[0].Label != "没有可用的麦克风" {
		t.Errorf("empty mic submenu = %+v ok=%v", mic, ok)
	}
}
