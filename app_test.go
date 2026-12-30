package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/config"
	"echogo/internal/dict"
	"echogo/internal/history"
	"echogo/internal/omni"
	"echogo/internal/paste"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

type fakeCapture struct {
	mu      sync.Mutex
	samples func([]int16)
	ended   chan struct{}
	stopped bool
}

func (f *fakeCapture) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.stopped {
		f.stopped = true
		close(f.ended)
	}
}

func (f *fakeCapture) Ended() <-chan struct{} { return f.ended }

func (f *fakeCapture) push(values []int16) {
	f.mu.Lock()
	cb := f.samples
	f.mu.Unlock()
	if cb != nil {
		cb(values)
	}
}

type fakeLive struct {
	mu       sync.Mutex
	sent     int
	events   chan string
	finish   string
	finishEr error
	closed   bool
	once     sync.Once
}

func newFakeLive(finish string) *fakeLive {
	return &fakeLive{events: make(chan string, 8), finish: finish}
}

func (f *fakeLive) Send(pcm []byte) error {
	f.mu.Lock()
	f.sent += len(pcm)
	f.mu.Unlock()
	return nil
}

func (f *fakeLive) Events() <-chan string { return f.events }

func (f *fakeLive) Finish(context.Context) (string, error) { return f.finish, f.finishEr }

func (f *fakeLive) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		f.once.Do(func() { close(f.events) })
	}
}

func testConfig(t *testing.T, dir string) config.Config {
	t.Helper()
	t.Setenv("ECHOGO_CONFIG_DIR", dir)
	cfg := config.Default()
	cfg.Normalize(dir)
	cfg.DictionaryPath = filepath.Join(dir, "dictionary.json")
	cfg.LLM.Enabled = false
	cfg.ASR.Language = "zh"
	return cfg
}

func TestRecordStreamsPartialThenPastesFinal(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	vocabPath := filepath.Join(dir, "vocab.txt")
	if err := os.WriteFile(vocabPath, []byte("SwiftPM\nK8S -> Kubernetes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.VocabPath = vocabPath

	var (
		capture   *fakeCapture
		live      *fakeLive
		gotPrompt string
		gotLang   string
		pasted    string
		pastePID  = -1
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl := newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture = &fakeCapture{ended: make(chan struct{})}
		live = newFakeLive("今天试一下 SwiftPM")
		ctl.capture = func(_ int, samples func([]int16)) (captureStream, error) {
			capture.mu.Lock()
			capture.samples = samples
			capture.mu.Unlock()
			return capture, nil
		}
		ctl.openLive = func(_ context.Context, opts omni.StreamOptions) (liveSession, error) {
			gotPrompt, gotLang = opts.Prompt, opts.Language
			return live, nil
		}
		ctl.pasteFn = func(text string, pid int, delay time.Duration) (paste.Outcome, error) {
			pasted, pastePID = text, pid
			return paste.CopiedNeedsAccessibility, nil
		}
		return ctl.panelView(cx)
	})

	app.Press("id:start")
	app.WaitUntil(2*time.Second, func() bool {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		return capture.samples != nil
	})
	capture.push(make([]int16, 6000))
	live.events <- "今天试一下"
	app.WaitFor("id:live", 2*time.Second)
	if got := app.Find("id:live").Text; !strings.Contains(got, "今天试一下") {
		t.Errorf("live text = %q", got)
	}
	if gotLang != "zh" || gotPrompt != "SwiftPM\nKubernetes" {
		t.Errorf("open live opts: lang=%q prompt=%q", gotLang, gotPrompt)
	}

	app.Press("id:stop")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Find("id:last").Text == "今天试一下 SwiftPM"
	})
	if pasted != "今天试一下 SwiftPM" || pastePID != 0 {
		t.Errorf("pasted = %q pid %d", pasted, pastePID)
	}
	if got := app.Find("id:phase").Text; got != "空闲" {
		t.Errorf("phase = %q", got)
	}
	if got := app.Find("id:status").Text; !strings.Contains(got, "剪贴板") {
		t.Errorf("status = %q", got)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "history", "entries.jsonl")); err != nil || !strings.Contains(string(data), "今天试一下 SwiftPM") {
		t.Errorf("history = %q, err=%v", data, err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "recordings"))
	if len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), ".wav") {
		t.Errorf("recordings = %v", entries)
	}
}

func TestStartFailsWithoutOmniRuntime(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl := newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture := &fakeCapture{ended: make(chan struct{})}
		ctl.capture = func(int, func([]int16)) (captureStream, error) { return capture, nil }
		ctl.openLive = func(context.Context, omni.StreamOptions) (liveSession, error) {
			return nil, omni.ErrRuntimeMissing
		}
		return ctl.panelView(cx)
	})
	app.Press("id:start")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:warn") && strings.Contains(app.Find("id:warn").Text, "运行时")
	})
	if got := app.Find("id:phase").Text; got != "空闲" {
		t.Errorf("phase after failure = %q", got)
	}
	if got := app.Find("id:status").Text; got != "就绪" {
		t.Errorf("status after failure = %q", got)
	}
}

type blockingLive struct {
	events chan string
	finish chan struct{}
	out    string
	once   sync.Once
}

func (b *blockingLive) Send([]byte) error     { return nil }
func (b *blockingLive) Events() <-chan string { return b.events }
func (b *blockingLive) Close()                { b.once.Do(func() { close(b.events) }) }
func (b *blockingLive) Finish(ctx context.Context) (string, error) {
	select {
	case <-b.finish:
		return b.out, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestToggleIgnoredWhileProcessing(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	finish := make(chan struct{})
	var ctl *Controller
	var capture *fakeCapture
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture = &fakeCapture{ended: make(chan struct{})}
		ctl.capture = func(_ int, samples func([]int16)) (captureStream, error) {
			capture.mu.Lock()
			capture.samples = samples
			capture.mu.Unlock()
			return capture, nil
		}
		ctl.openLive = func(context.Context, omni.StreamOptions) (liveSession, error) {
			return &blockingLive{events: make(chan string), finish: finish, out: "ok text"}, nil
		}
		ctl.pasteFn = func(string, int, time.Duration) (paste.Outcome, error) { return paste.Pasted, nil }
		return ctl.panelView(cx)
	})
	app.Press("id:start")
	app.WaitFor("id:stop", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		return capture.samples != nil
	})
	capture.push(make([]int16, 6000))
	app.Press("id:stop")
	app.WaitFor("text:本地识别中…", 2*time.Second)
	app.Post(func() { ctl.Toggle() })
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:phase").Text == "识别中" })
	close(finish)
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:last").Text == "ok text" })
}

func TestTrayClickOpensPanel(t *testing.T) {
	t.Setenv("ECHOGO_CONFIG_DIR", t.TempDir())
	app := nsgotest.StartApp(t, App)
	if len(app.Trays()) == 0 {
		t.Skip("needs a desktop target: go tool nsgo test -target macos")
	}
	app.ClickTray("index:0", core.MouseButtonLeft)
	app.WaitFor("id:start", 2*time.Second)
	app.Press("id:start")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("id:warn") || app.Exists("id:stop")
	})
	if len(app.Trays()) == 0 {
		t.Fatal("tray icon disappeared after opening the panel")
	}
}

func TestCancelRecordingDiscardsWithoutPaste(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var (
		capture *fakeCapture
		live    *fakeLive
		pasted  string
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl := newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture = &fakeCapture{ended: make(chan struct{})}
		ctl.capture = func(_ int, samples func([]int16)) (captureStream, error) {
			capture.mu.Lock()
			capture.samples = samples
			capture.mu.Unlock()
			return capture, nil
		}
		live = newFakeLive("不应该被粘贴")
		ctl.openLive = func(context.Context, omni.StreamOptions) (liveSession, error) { return live, nil }
		ctl.pasteFn = func(text string, pid int, delay time.Duration) (paste.Outcome, error) {
			pasted = text
			return paste.Pasted, nil
		}
		return ctl.panelView(cx)
	})
	app.Press("id:start")
	app.WaitUntil(2*time.Second, func() bool {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		return capture.samples != nil
	})
	capture.push(make([]int16, 6000))
	app.Press("cancel")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:phase").Text == "空闲"
	})
	if got := app.Find("id:warn").Text; got != "已取消" {
		t.Errorf("warn = %q", got)
	}
	if pasted != "" {
		t.Errorf("pasted %q after cancel", pasted)
	}
	app.WaitUntil(2*time.Second, func() bool {
		live.mu.Lock()
		defer live.mu.Unlock()
		return live.closed
	})
	if _, err := os.Stat(filepath.Join(dir, "recordings")); err == nil {
		if entries, _ := os.ReadDir(filepath.Join(dir, "recordings")); len(entries) != 0 {
			t.Errorf("recording left behind: %v", entries)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "history", "entries.jsonl")); err == nil && len(data) > 0 {
		t.Errorf("history written after cancel: %s", data)
	}
}

func TestSilenceDoesNotPasteEmptyText(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var (
		capture *fakeCapture
		pasted  string
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl := newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture = &fakeCapture{ended: make(chan struct{})}
		ctl.capture = func(_ int, samples func([]int16)) (captureStream, error) {
			capture.mu.Lock()
			capture.samples = samples
			capture.mu.Unlock()
			return capture, nil
		}
		ctl.openLive = func(context.Context, omni.StreamOptions) (liveSession, error) {
			return newFakeLive(""), nil
		}
		ctl.pasteFn = func(text string, _ int, _ time.Duration) (paste.Outcome, error) {
			pasted = text
			return paste.Pasted, nil
		}
		return ctl.panelView(cx)
	})
	app.Press("id:start")
	app.WaitUntil(2*time.Second, func() bool {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		return capture.samples != nil
	})
	capture.push(make([]int16, 16000))
	app.Press("id:stop")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:warn") && strings.Contains(app.Find("id:warn").Text, "未识别到语音")
	})
	if pasted != "" {
		t.Errorf("silence pasted %q", pasted)
	}
	entries := history.List(filepath.Join(dir, "history", "entries.jsonl"))
	if len(entries) != 1 || entries[0].Status != history.StatusFailed || entries[0].Error != "未识别到语音" {
		t.Errorf("history = %+v", entries)
	}
}

func TestFailedRecognitionRetainsRecordingAndRetry(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var (
		capture *fakeCapture
		ctl     *Controller
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture = &fakeCapture{ended: make(chan struct{})}
		ctl.capture = func(_ int, samples func([]int16)) (captureStream, error) {
			capture.mu.Lock()
			capture.samples = samples
			capture.mu.Unlock()
			return capture, nil
		}
		ctl.openLive = func(context.Context, omni.StreamOptions) (liveSession, error) {
			l := newFakeLive("")
			l.finishEr = errors.New("识别失败了")
			return l, nil
		}
		return ctl.panelView(cx)
	})
	app.Press("id:start")
	app.WaitUntil(2*time.Second, func() bool {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		return capture.samples != nil
	})
	capture.push(make([]int16, 6000))
	app.Press("id:stop")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:warn") && strings.Contains(app.Find("id:warn").Text, "识别失败")
	})
	var failed history.Entry
	app.WaitUntil(2*time.Second, func() bool {
		entries := history.List(filepath.Join(dir, "history", "entries.jsonl"))
		if len(entries) == 1 {
			failed = entries[0]
			return failed.Status == history.StatusFailed
		}
		return false
	})
	if failed.WAV == "" {
		t.Fatalf("failed entry lost WAV: %+v", failed)
	}
	if _, err := os.Stat(failed.WAV); err != nil {
		t.Errorf("WAV removed: %v", err)
	}
	var gotPrompt string
	ctl.retryRecog = func(_ context.Context, pcm []byte, opts omni.StreamOptions) (string, error) {
		if len(pcm) == 0 {
			t.Errorf("empty retry pcm")
		}
		gotPrompt = opts.Prompt
		return "重试后的原文", nil
	}
	updated, err := ctl.retryEntry(context.Background(), failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != history.StatusDone || updated.Final != "重试后的原文" || updated.Raw != "重试后的原文" {
		t.Errorf("updated = %+v", updated)
	}
	if entries := history.Recent(filepath.Join(dir, "history", "entries.jsonl"), 5); len(entries) != 1 || entries[0].ID != failed.ID {
		t.Errorf("entries = %+v", entries)
	}
	_ = gotPrompt
}

func TestDictionaryHotReloadAffectsNextPrompt(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	var (
		capture *fakeCapture
		ctl     *Controller
		prompt  string
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.authorize = func() error { return nil }
		capture = &fakeCapture{ended: make(chan struct{})}
		ctl.capture = func(_ int, samples func([]int16)) (captureStream, error) {
			capture.mu.Lock()
			capture.samples = samples
			capture.mu.Unlock()
			return capture, nil
		}
		ctl.openLive = func(_ context.Context, opts omni.StreamOptions) (liveSession, error) {
			prompt = opts.Prompt
			return newFakeLive("测试"), nil
		}
		ctl.pasteFn = func(string, int, time.Duration) (paste.Outcome, error) { return paste.Pasted, nil }
		return ctl.panelView(cx)
	})
	rev, err := ctl.dictStore.Update(func(f *dict.File) error {
		_, err := dict.AddEntry(f, dict.Entry{Term: "Alpha", Weight: 5, Enabled: true}, time.Now())
		return err
	})
	if err != nil || rev != 1 {
		t.Fatalf("update rev=%d err=%v", rev, err)
	}
	app.Press("id:start")
	app.WaitUntil(2*time.Second, func() bool {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		return capture.samples != nil
	})
	capture.push(make([]int16, 6000))
	app.Press("id:stop")
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:phase").Text == "空闲" })
	if prompt != "Alpha" {
		t.Errorf("prompt = %q", prompt)
	}
}

func TestNewControllerWiresLiveSessionOpener(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.ASR.ServerPath = filepath.Join(dir, "missing-server")
	cfg.ASR.ModelDir = dir
	var ctl *Controller
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.panelView(cx)
	})
	if ctl.openLive == nil || ctl.capture == nil || ctl.authorize == nil || ctl.pasteFn == nil {
		t.Fatalf("controller hooks not wired: openLive=%v capture=%v authorize=%v paste=%v", ctl.openLive != nil, ctl.capture != nil, ctl.authorize != nil, ctl.pasteFn != nil)
	}
	if _, err := ctl.openLive(context.Background(), omni.StreamOptions{}); err == nil {
		t.Fatal("openLive without runtime should fail, not panic")
	}
}
