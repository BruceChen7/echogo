// Command echogo is an NSGo app: a local voice input tool using Voxt's on-device Qwen3-ASR runtime.
package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/microphone"

	"echogo/internal/config"
	"echogo/internal/dict"
	"echogo/internal/dictstore"
	"echogo/internal/history"
	"echogo/internal/menubar"
	"echogo/internal/omni"
	"echogo/internal/paste"
	"echogo/internal/pipeline"
	"echogo/internal/polish"
	"echogo/internal/wav"
)

const (
	phaseIdle       = "idle"
	phaseRecording  = "recording"
	phaseProcessing = "processing"
)

type captureStream interface {
	Stop()
	Ended() <-chan struct{}
}

type captureFunc func(rate int, samples func([]int16)) (captureStream, error)

type liveSession interface {
	Send(pcm []byte) error
	Events() <-chan string
	Finish(ctx context.Context) (string, error)
	Close()
}

type liveOpener func(ctx context.Context, opts omni.StreamOptions) (liveSession, error)

type Controller struct {
	app *core.Scope
	cfg config.Config

	cfgPath     string
	historyPath string

	dictStore      *dictstore.Store
	dictRev        *core.Signal[int]
	dictUI         *core.Signal[dictUIState]
	dictQuery      *core.Signal[string]
	dictTerm       *core.Signal[string]
	dictAliases    *core.Signal[string]
	dictContext    *core.Signal[string]
	dictGroupName  *core.Signal[string]
	histUI         *core.Signal[historyUIState]
	histQuery      *core.Signal[string]
	histDraft      *core.Signal[string]
	histSelection  *core.Signal[string]
	histRev        *core.Signal[int]
	histWindow     *desktop.Window
	copyFn         func(string) error
	accessTrusted  func() bool
	probeReadiness func() string
	readiness      string
	inputMu        sync.RWMutex
	inputDevice    string
	micDevices     []microphone.Device
	recent         []history.Result
	startedAt      time.Time
	processingAt   time.Time
	pickImport     func(done func(name string, data []byte, err error))
	saveExport     func(name string, data []byte, done func(saved bool, path string, err error))
	polisher       polish.Polisher
	pasteFn        pipeline.Paster
	authorize      func() error
	capture        captureFunc
	openLive       liveOpener
	retryRecog     func(ctx context.Context, pcm []byte, opts omni.StreamOptions) (string, error)
	runtime        *omni.Runtime
	recordingFn    func() string

	phase   *core.Signal[string]
	status  *core.Signal[string]
	last    *core.Signal[string]
	partial *core.Signal[string]
	warn    *core.Signal[string]

	sessionID    int64
	stopCh       chan struct{}
	cancelCh     chan struct{}
	activeCancel context.CancelFunc
	cancelScope  *core.Scope
	frontPID     int
	capsule      *desktop.Window
	tray         *desktop.Tray
}

func NewController(app *core.Scope) *Controller {
	cfg, err := config.Load()
	if err != nil {
		cfg = config.Default()
		cfg.Normalize("")
	}
	return newController(app, cfg)
}

func newController(app *core.Scope, cfg config.Config) *Controller {
	llmKey := cfg.ResolvedLLMKey(nil)
	rt := omni.NewRuntime(omni.Config{
		RuntimeDir: cfg.ASR.RuntimeDir,
		ServerPath: cfg.ASR.ServerPath,
		ModelDir:   cfg.ASR.ModelDir,
	})
	c := &Controller{
		app:           app,
		cfg:           cfg,
		cfgPath:       config.Path(),
		historyPath:   config.HistoryPath(),
		pasteFn:       paste.Paste,
		runtime:       rt,
		authorize:     microphone.Authorize,
		accessTrusted: paste.AccessibilityTrusted,
		inputDevice:   cfg.InputDevice,
		phase:         core.NewSignal(app, phaseIdle),
		status:        core.NewSignal(app, "就绪"),
		last:          core.NewSignal(app, ""),
		partial:       core.NewSignal(app, ""),
		warn:          core.NewSignal(app, ""),
		dictRev:       core.NewSignal(app, 0),
		dictUI: core.NewSignalFunc(app, dictUIState{Filter: "all"}, func(a, b dictUIState) bool {
			return a.Rev == b.Rev
		}),
		dictQuery:     core.NewSignal(app, ""),
		dictTerm:      core.NewSignal(app, ""),
		dictAliases:   core.NewSignal(app, ""),
		dictContext:   core.NewSignal(app, ""),
		dictGroupName: core.NewSignal(app, ""),
		histUI: core.NewSignalFunc(app, historyUIState{}, func(a, b historyUIState) bool {
			return a.Rev == b.Rev
		}),
		histQuery:     core.NewSignal(app, ""),
		histDraft:     core.NewSignal(app, ""),
		histSelection: core.NewSignal(app, ""),
		histRev:       core.NewSignal(app, 0),
	}
	dictPath := cfg.DictionaryPath
	if dictPath == "" {
		dictPath = filepath.Join(config.Dir(), "dictionary.json")
	}
	store, loadErr := dictstore.Open(dictPath, cfg.VocabPath, nil, nil)
	if store != nil {
		c.dictStore = store
		store.SetOnChange(func() {
			c.post(func() { c.dictRev.Set(c.dictRev.Get() + 1) })
		})
		ctx, cancel := context.WithCancel(context.Background())
		go store.Watch(ctx, time.Second)
		app.Cleanup(cancel)
	}
	c.capture = func(rate int, samples func([]int16)) (captureStream, error) {
		return microphone.CaptureFrom(c.currentInputDevice(), rate, samples)
	}
	c.openLive = func(ctx context.Context, opts omni.StreamOptions) (liveSession, error) {
		return rt.Open(ctx, opts)
	}
	c.probeReadiness = c.defaultReadiness
	c.copyFn = paste.Copy
	c.pickImport = c.defaultPickImport
	c.saveExport = c.defaultSaveExport
	c.polisher = polish.OpenAI{
		BaseURL:         cfg.LLM.BaseURL,
		Model:           cfg.LLM.Model,
		APIKey:          llmKey,
		DisableThinking: cfg.LLM.DisableThinking,
		Glossary: func() string {
			if c.dictStore == nil {
				return ""
			}
			snap := c.dictStore.Snapshot()
			return dict.PolishPrompt(snap, snap.ActiveGroupID)
		},
		Client: &http.Client{Timeout: time.Duration(cfg.LLM.TimeoutSeconds) * time.Second},
	}
	if !cfg.LLM.Enabled {
		c.warn.Set("已关闭 LLM 润色，将直接输出识别原文")
	}
	if loadErr != nil {
		c.warn.Set("词典读取失败，已使用空词典：" + loadErr.Error())
	}
	c.refreshRecent()
	c.refreshMicDevices()
	c.refreshReadiness()
	app.Cleanup(rt.Close)
	return c
}

func main() { nsgo.Run(App, nsgo.HideDock()) }

// App opens the tray icon, the panel under it, the recording capsule and the global shortcut.
func App(app *core.Scope) {
	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)
	c := NewController(app)

	panel := desktop.OpenPanel(app, desktop.PanelOptions{
		Width:      420,
		Height:     380,
		FitContent: true,
		HideOnBlur: true,
	}, c.panelView)

	c.capsule = desktop.OpenPanel(app, desktop.PanelOptions{
		Width:       520,
		Height:      76,
		FitContent:  true,
		Transparent: true,
		NoActivate:  true,
	}, c.capsuleView)
	c.capsule.Hide()

	c.tray = desktop.NewTray(app, desktop.TrayOptions{
		Tooltip: "EchoGo — 本地语音输入",
		Width:   36,
		View:    c.trayView,
		Panel:   panel,
		Menu:    c.trayMenu,
	})

	hotkey := desktop.RegisterHotKey(app, c.cfg.Hotkey, c.Toggle)
	if hotkey.State() == core.HotKeyTaken || hotkey.State() == core.HotKeyUnsupported {
		c.warn.Set("全局快捷键 " + c.cfg.Hotkey + " 注册失败，请在菜单或面板里操作")
	}
	if key := pasteLastKey(c.cfg.PasteLastHotkey); key != "" {
		pk := desktop.RegisterHotKey(app, key, c.pasteLastResult)
		if pk.State() == core.HotKeyTaken || pk.State() == core.HotKeyUnsupported {
			c.warn.Set("粘贴上次快捷键 " + key + " 注册失败，可在菜单里操作")
		}
	}
	stopDevices := microphone.WatchDevices(func() {
		c.post(c.refreshMicDevices)
	})
	app.Cleanup(stopDevices)
}

func (c *Controller) trayView(cx *core.Scope) core.Node {
	return core.View{
		Class: "flex-row items-center justify-center gap-1 h-full",
		Children: []core.Node{
			core.Icon{SVG: lucide.Mic(), Class: "size-4 text-black dark:text-white"},
			showIf(func() bool { return c.phase.Get() == phaseRecording },
				core.View{Class: "w-2 h-2 rounded-full bg-red-500"}),
			showIf(func() bool { return c.phase.Get() == phaseProcessing },
				core.View{Class: "w-2 h-2 rounded-full bg-blue-500"}),
		},
	}
}

func (c *Controller) capsuleView(cx *core.Scope) core.Node {
	return core.View{
		Class: "flex-row items-center gap-3 px-5 py-3 bg-neutral-900",
		Style: core.Style{CornerRadius: 28},
		Children: []core.Node{
			showIf(func() bool { return c.phase.Get() == phaseRecording },
				core.View{Class: "w-2.5 h-2.5 rounded-full bg-red-500"}),
			showIf(func() bool { return c.phase.Get() == phaseProcessing },
				core.Text{Class: "text-sm text-neutral-400", Content: "● ● ●"}),
			core.Text{TestID: "capsule-text", Class: "flex-1 text-sm text-white",
				ContentFunc: func() string {
					live := c.partial.Get()
					switch c.phase.Get() {
					case phaseRecording:
						if live != "" {
							return live
						}
						return "正在聆听…"
					case phaseProcessing:
						if live != "" {
							return live + " —— 正在整理"
						}
						return "正在本地识别…"
					default:
						return "就绪"
					}
				}},
			showIf(func() bool { return c.phase.Get() != phaseIdle },
				core.Text{Class: "text-xs text-neutral-400", Content: c.cfg.Hotkey + " 结束 · " + c.cfg.CancelHotkey + " 取消"}),
		},
	}
}

func (c *Controller) trayMenu() []desktop.MenuItem {
	return c.toDesktopMenu(menubar.Build(c.menuState()))
}

func (c *Controller) panelView(cx *core.Scope) core.Node {
	return core.View{
		Class: "flex-1 p-4 gap-3 bg-white dark:bg-neutral-900",
		Children: []core.Node{
			core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
				core.Icon{SVG: lucide.Mic(), Class: "size-5 text-black dark:text-white"},
				core.Text{Class: "text-base font-semibold text-neutral-900 dark:text-white", Content: "EchoGo"},
				core.Text{TestID: "phase", Class: "text-xs text-neutral-500 dark:text-neutral-400",
					ContentFunc: func() string { return phaseLabel(c.phase.Get()) }},
			}},
			core.Text{TestID: "status", Class: "text-sm text-neutral-600 dark:text-neutral-300",
				ContentFunc: func() string { return c.status.Get() }},
			showIf(func() bool { return c.partial.Get() != "" && c.phase.Get() != phaseIdle },
				core.Text{TestID: "live", Class: "text-sm text-neutral-900 dark:text-neutral-100",
					ContentFunc: func() string { return c.partial.Get() }}),
			core.Text{TestID: "last", Class: "text-sm text-neutral-900 dark:text-neutral-100",
				ContentFunc: func() string {
					if s := c.last.Get(); s != "" {
						return s
					}
					return "尚无结果"
				}},
			showIf(func() bool { return c.warn.Get() != "" },
				core.Text{TestID: "warn", Class: "text-xs text-orange-600 dark:text-orange-400",
					ContentFunc: func() string { return c.warn.Get() }}),
			core.View{Class: "flex-row flex-wrap gap-2", Children: []core.Node{
				showIf(func() bool { return c.phase.Get() == phaseIdle }, c.button("开始录音", "start", c.Toggle)),
				showIf(func() bool { return c.phase.Get() == phaseRecording }, c.button("结束录音", "stop", c.Toggle)),
				showIf(func() bool { return c.phase.Get() == phaseProcessing },
					core.Text{Class: "text-sm text-neutral-500 dark:text-neutral-400", Content: "本地识别中…"}),
				showIf(func() bool { return c.phase.Get() != phaseIdle }, c.button("取消", "cancel", c.Cancel)),
				c.button("复制上次", "copy", c.copyLast),
				c.button("打开配置", "open-config", c.openConfig),
				c.button("辅助功能权限", "accessibility", c.guideAccessibility),
			}},
			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400",
				Content: "快捷键 " + c.cfg.Hotkey + "：按一次开始，再按一次结束并粘贴 · " + c.cfg.CancelHotkey + " 取消"},
		},
	}
}

func showIf(when func() bool, node core.Node) core.Node {
	return core.Show{When: when, Then: func(*core.Scope) core.Node { return node }}
}

func (c *Controller) button(label, testID string, onPress func()) core.Node {
	return base.Button{
		Label:   label,
		TestID:  testID,
		OnPress: func(core.PressEvent) { onPress() },
		Class:   "px-3 py-1.5 rounded-md bg-neutral-200 active:bg-neutral-300 dark:bg-neutral-700 dark:active:bg-neutral-600",
		Children: []core.Node{
			core.Text{Class: "text-sm text-neutral-900 dark:text-white", Content: label},
		},
	}
}

func phaseLabel(phase string) string {
	switch phase {
	case phaseRecording:
		return "录音中"
	case phaseProcessing:
		return "识别中"
	default:
		return "空闲"
	}
}

// Toggle starts recording when idle and stops it when recording; hotkey and buttons call it on the app goroutine.
func (c *Controller) Toggle() {
	switch c.phase.Get() {
	case phaseIdle:
		c.startRecording()
	case phaseRecording:
		c.stopRecording()
	}
}

func (c *Controller) startRecording() {
	c.sessionID++
	id := c.sessionID
	c.startedAt = time.Now()
	c.processingAt = time.Time{}
	c.stopCh = make(chan struct{})
	stopCh := c.stopCh
	c.frontPID = 0
	if desktop.CanReadFrontmostApp(c.app) {
		c.frontPID = desktop.FrontmostApp(c.app).PID
	}
	c.cancelCh = make(chan struct{})
	cancelCh := c.cancelCh
	ctx, cancel := context.WithCancel(context.Background())
	c.activeCancel = cancel
	c.beginCancelHotkey()
	c.phase.Set(phaseRecording)
	c.status.Set("正在录音…再按一次快捷键结束")
	c.partial.Set("")
	c.warn.Set("")
	c.showCapsule()
	go func() {
		defer cancel()
		c.runSession(id, stopCh, cancelCh, ctx)
	}()
}

func (c *Controller) beginCancelHotkey() {
	if c.cfg.CancelHotkey == "" || c.cancelScope != nil {
		return
	}
	sc := c.app.Child()
	sc.Run(func() {
		desktop.RegisterHotKey(sc, c.cfg.CancelHotkey, c.Cancel)
	})
	c.cancelScope = sc
}

func (c *Controller) endCancelHotkey() {
	sc := c.cancelScope
	c.cancelScope = nil
	if sc != nil {
		c.post(func() { sc.Dispose() })
	}
}

// Cancel aborts an active recording or processing without pasting anything.
func (c *Controller) Cancel() {
	if c.phase.Get() == phaseIdle {
		return
	}
	c.sessionID++
	if c.cancelCh != nil {
		select {
		case <-c.cancelCh:
		default:
			close(c.cancelCh)
		}
		c.cancelCh = nil
	}
	if c.activeCancel != nil {
		c.activeCancel()
		c.activeCancel = nil
	}
	c.stopCh = nil
	c.endCancelHotkey()
	c.phase.Set(phaseIdle)
	c.status.Set("就绪")
	c.partial.Set("")
	c.warn.Set("已取消")
	c.hideCapsule()
}

func (c *Controller) stopRecording() {
	if c.phase.Get() != phaseRecording {
		return
	}
	c.processingAt = time.Now()
	c.phase.Set(phaseProcessing)
	c.status.Set("正在识别…")
	if c.stopCh != nil {
		close(c.stopCh)
		c.stopCh = nil
	}
}

func (c *Controller) showCapsule() {
	if c.capsule == nil {
		return
	}
	if c.tray != nil {
		if bounds, ok := c.tray.ClickBounds(); ok {
			_ = c.capsule.ShowAt(bounds, core.PlaceBottom, core.AlignEnd)
			return
		}
	}
	c.capsule.Show()
}

func (c *Controller) hideCapsule() {
	if c.capsule != nil {
		c.capsule.Hide()
	}
}

func (c *Controller) runSession(id int64, stopCh, cancelCh <-chan struct{}, ctx context.Context) {
	if err := c.authorize(); err != nil {
		c.fail(id, "麦克风不可用："+micErrorText(err))
		return
	}
	dir := filepath.Join(config.Dir(), "recordings")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		c.fail(id, "无法创建录音目录："+err.Error())
		return
	}
	wavPath := filepath.Join(dir, fmt.Sprintf("echo-%s.wav", time.Now().Format("20060102-150405.000")))
	writer, err := wav.Create(wavPath)
	if err != nil {
		c.fail(id, "无法创建录音文件："+err.Error())
		return
	}
	discardRecording := func() {
		_ = writer.Close()
		_ = os.Remove(wavPath)
	}

	type openResult struct {
		live liveSession
		err  error
	}
	liveCh := make(chan openResult, 1)
	snap := c.dictStore.Snapshot()
	prompt := dict.RecognitionHint(snap, snap.ActiveGroupID)
	go func() {
		s, err := c.openLive(ctx, omni.StreamOptions{
			Language: c.cfg.ASR.Language,
			Prompt:   prompt,
		})
		liveCh <- openResult{live: s, err: err}
	}()

	var (
		wavMu    sync.Mutex
		liveMu   sync.Mutex
		live     liveSession
		pending  [][]byte
		lastLoud atomic.Int64
		frames   atomic.Int64
	)
	lastLoud.Store(time.Now().UnixNano())

	stream, err := c.capture(omni.SampleRate, func(samples []int16) {
		if len(samples) == 0 {
			return
		}
		pcm := make([]byte, len(samples)*2)
		var peak float64
		for i, s := range samples {
			binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s))
			v := float64(s) / 32768
			if v < 0 {
				v = -v
			}
			if v > peak {
				peak = v
			}
		}
		frames.Add(int64(len(samples)))
		if peak > 0.05 {
			lastLoud.Store(time.Now().UnixNano())
		}
		wavMu.Lock()
		_ = writer.WritePCM(pcm)
		wavMu.Unlock()
		liveMu.Lock()
		if live != nil {
			_ = live.Send(pcm)
		} else {
			pending = append(pending, pcm)
			if len(pending) > 1500 {
				pending = pending[len(pending)-1500:]
			}
		}
		liveMu.Unlock()
	})
	if err != nil {
		discardRecording()
		go func() {
			res := <-liveCh
			if res.live != nil {
				res.live.Close()
			}
		}()
		c.fail(id, "录音启动失败："+micErrorText(err))
		return
	}

	stopCapture := func() {
		stream.Stop()
	}
	select {
	case <-cancelCh:
		stopCapture()
		discardRecording()
		go func() {
			res := <-liveCh
			if res.live != nil {
				res.live.Close()
			}
		}()
		return
	case res := <-liveCh:
		if res.err != nil {
			stopCapture()
			discardRecording()
			c.fail(id, "本地识别不可用："+liveErrorText(res.err))
			return
		}
		liveMu.Lock()
		live = res.live
		for _, p := range pending {
			_ = live.Send(p)
		}
		pending = nil
		liveMu.Unlock()
		go func(s liveSession) {
			for text := range s.Events() {
				c.post(func() {
					if c.sessionID == id {
						c.partial.Set(text)
					}
				})
			}
		}(res.live)
	case <-stopCh:
		stopCapture()
		discardRecording()
		go func() {
			res := <-liveCh
			if res.live != nil {
				res.live.Close()
			}
		}()
		c.failMsg(id, "已取消")
		return
	}

	done := make(chan struct{})
	go func() {
		limit := time.Duration(c.cfg.SilenceAutoStopSeconds) * time.Second
		if limit <= 0 {
			return
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-stopCh:
				return
			case <-ticker.C:
				if time.Since(time.Unix(0, lastLoud.Load())) >= limit {
					stream.Stop()
					return
				}
			}
		}
	}()

	select {
	case <-stopCh:
		stream.Stop()
	case <-stream.Ended():
	case <-cancelCh:
		stream.Stop()
		close(done)
		wavMu.Lock()
		_ = writer.Close()
		wavMu.Unlock()
		discardRecording()
		liveMu.Lock()
		s := live
		liveMu.Unlock()
		if s != nil {
			s.Close()
		}
		return
	}
	stream.Stop()
	close(done)

	wavMu.Lock()
	closeErr := writer.Close()
	wavMu.Unlock()
	durationMs := frames.Load() * 1000 / omni.SampleRate

	liveMu.Lock()
	session := live
	liveMu.Unlock()
	if session == nil {
		discardRecording()
		c.failMsg(id, "已取消")
		return
	}
	if closeErr != nil || durationMs < 300 {
		session.Close()
		discardRecording()
		c.failMsg(id, "录音太短，已取消")
		return
	}

	c.post(func() {
		if c.sessionID != id {
			return
		}
		c.phase.Set(phaseProcessing)
		c.status.Set("正在整理…")
	})

	proc := pipeline.Processor{
		Polisher: c.polisher,
		Paster:   c.pasteFn,
		Finalize: func(text string) string {
			snap := c.dictStore.Snapshot()
			return dict.Replace(text, snap, snap.ActiveGroupID)
		},
		LLMEnabled:       c.cfg.LLM.Enabled,
		HasLLMKey:        c.cfg.ResolvedLLMKey(nil) != "",
		MinCharsToPolish: c.cfg.LLM.MinCharsToPolish,
		RestoreDelay:     time.Duration(c.cfg.PasteRestoreDelayMs) * time.Millisecond,
	}
	res, err := proc.Process(ctx, func(ctx context.Context) (string, error) {
		return session.Finish(ctx)
	}, c.frontPID)
	session.Close()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			_ = os.Remove(wavPath)
			return
		}
		msg := liveErrorText(err)
		_ = history.Append(c.historyPath, history.Entry{
			WAV: wavPath, DurationMs: durationMs, Status: history.StatusFailed, Error: msg,
		})
		c.post(c.bumpHistory)
		c.fail(id, msg)
		return
	}
	if strings.TrimSpace(res.Raw) == "" {
		_ = history.Append(c.historyPath, history.Entry{
			WAV: wavPath, DurationMs: durationMs, Status: history.StatusFailed, Error: "未识别到语音",
		})
		c.post(c.bumpHistory)
		c.failMsg(id, "未识别到语音")
		return
	}
	_ = history.Append(c.historyPath, history.Entry{
		Raw: res.Raw, Final: res.Final, WAV: wavPath,
		DurationMs: durationMs, Polished: res.Polished, Warning: res.Warning,
	})
	c.post(c.bumpHistory)
	c.noteHits(res.Final)
	c.post(func() {
		if c.sessionID != id {
			return
		}
		c.last.Set(res.Final)
		c.partial.Set(res.Raw)
		warning := res.Warning
		if res.Outcome == paste.CopiedNeedsAccessibility {
			msg := "未授予辅助功能权限：结果已复制到剪贴板（⌘V 可粘贴）。点「辅助功能权限」加入系统设置后即可自动粘贴"
			if warning != "" {
				msg = msg + "；" + warning
			}
			warning = msg
		}
		c.warn.Set(warning)
		c.status.Set(outcomeText(res.Outcome))
		c.phase.Set(phaseIdle)
		c.activeCancel = nil
		c.endCancelHotkey()
		c.hideCapsule()
	})
}

func (c *Controller) post(fn func()) { c.app.Post(fn) }

func (c *Controller) retryEntry(ctx context.Context, id string) (history.Entry, error) {
	e, ok := history.Find(c.historyPath, id)
	if !ok {
		return history.Entry{}, errors.New("记录不存在")
	}
	if e.WAV == "" {
		return history.Entry{}, errors.New("这条记录没有保留录音")
	}
	pcm, err := wav.ReadPCM(e.WAV)
	if err != nil {
		return history.Entry{}, err
	}
	if c.retryRecog == nil {
		return history.Entry{}, errors.New("本地识别不可用")
	}
	snap := c.dictStore.Snapshot()
	raw, err := c.retryRecog(ctx, pcm, omni.StreamOptions{
		Language: c.cfg.ASR.Language,
		Prompt:   dict.RecognitionHint(snap, snap.ActiveGroupID),
	})
	if err != nil {
		return history.Entry{}, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return history.Entry{}, errors.New("未识别到语音")
	}
	proc := pipeline.Processor{
		Polisher: c.polisher,
		Finalize: func(text string) string {
			snap := c.dictStore.Snapshot()
			return dict.Replace(text, snap, snap.ActiveGroupID)
		},
		LLMEnabled:       c.cfg.LLM.Enabled,
		HasLLMKey:        c.cfg.ResolvedLLMKey(nil) != "",
		MinCharsToPolish: c.cfg.LLM.MinCharsToPolish,
	}
	res, err := proc.FinishText(ctx, raw)
	if err != nil {
		return history.Entry{}, err
	}
	updated, err := history.Update(c.historyPath, id, func(e *history.Entry) error {
		e.Raw = res.Raw
		e.Final = res.Final
		e.Polished = res.Polished
		e.Warning = res.Warning
		e.Status = history.StatusDone
		e.Error = ""
		return nil
	})
	if err == nil {
		c.noteHits(updated.Final)
	}
	return updated, err
}

func (c *Controller) noteHits(text string) {
	if c.dictStore == nil || strings.TrimSpace(text) == "" {
		return
	}
	go func() {
		_, _ = c.dictStore.Update(func(f *dict.File) error {
			touched := dict.MarkHits(f, f.ActiveGroupID, text, time.Now())
			if len(touched) == 0 {
				return dictstore.ErrNoChange
			}
			return nil
		})
	}()
}

func (c *Controller) fail(id int64, msg string) {
	c.post(func() {
		if c.sessionID != id {
			return
		}
		c.finishError(msg)
	})
}

func (c *Controller) failMsg(id int64, msg string) {
	c.post(func() {
		if c.sessionID != id {
			return
		}
		c.finishError(msg)
	})
}

func (c *Controller) finishError(msg string) {
	c.phase.Set(phaseIdle)
	c.status.Set("就绪")
	c.warn.Set(msg)
	c.partial.Set("")
	c.activeCancel = nil
	c.endCancelHotkey()
	c.hideCapsule()
}

func (c *Controller) copyLast() {
	text := c.last.Get()
	if text == "" {
		return
	}
	go func() {
		if c.copyFn != nil {
			_ = c.copyFn(text)
		}
	}()
	c.status.Set("已复制上次结果")
}

func (c *Controller) openConfig() {
	go func() { _ = exec.Command("open", "-t", c.cfgPath).Run() }()
}

func (c *Controller) guideAccessibility() {
	desktop.GuidePermission(c.app, core.PermissionAccessibility, desktop.GuideOptions{}, func(s core.PermissionStatus) {
		c.post(func() {
			if s.Allowed() {
				c.warn.Set("")
			} else {
				c.warn.Set("辅助功能权限未授予：识别结果只会复制到剪贴板")
			}
		})
	})
}

func outcomeText(o paste.Outcome) string {
	switch o {
	case paste.Pasted:
		return "已粘贴到前台应用"
	case paste.CopiedNeedsAccessibility:
		return "已复制到剪贴板（授予辅助功能权限后可自动粘贴）"
	case paste.CopiedTargetChanged:
		return "已复制到剪贴板（前台应用已切换）"
	default:
		return "完成"
	}
}

func micErrorText(err error) string {
	switch {
	case errors.Is(err, microphone.ErrDenied):
		return "麦克风权限被拒绝，请在系统设置中允许 EchoGo 使用麦克风"
	case errors.Is(err, microphone.ErrNoUsageDescription):
		return "应用缺少 NSMicrophoneUsageDescription 声明"
	case errors.Is(err, microphone.ErrBusy):
		return "有别的录音正在进行"
	case errors.Is(err, microphone.ErrUnavailable), errors.Is(err, microphone.ErrNoDevice):
		return "未检测到麦克风输入设备（Mac mini 无内置麦克风）：请连接 USB 麦克风或带麦耳机，并在 系统设置 → 声音 → 输入 中选择"
	default:
		return strings.TrimSpace(err.Error())
	}
}

func liveErrorText(err error) string {
	var e *omni.Error
	if errors.As(err, &e) {
		return e.Error()
	}
	var se *omni.StartError
	if errors.As(err, &se) {
		return se.Error()
	}
	if errors.Is(err, omni.ErrRuntimeMissing) || errors.Is(err, omni.ErrModelMissing) {
		return err.Error()
	}
	return strings.TrimSpace(err.Error())
}
