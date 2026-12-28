package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/config"
	"echogo/internal/tinyasr"
)

func setupTinyDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(tinyasr.DirEnv, dir)
	t.Setenv(tinyasr.HelperEnv, "")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "tinyasr-helper"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeTinyModelsFiles() error {
	if err := os.MkdirAll(tinyasr.ModelsDir(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(tinyasr.ModelPath(), []byte("zh"), 0o600); err != nil {
		return err
	}
	return os.WriteFile(tinyasr.VadPath(), []byte("vad"), 0o600)
}

func writeTinyModels(t *testing.T) {
	t.Helper()
	if err := writeTinyModelsFiles(); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsViewEngineSelection(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.ASR.Provider = config.ASRProviderOmni
	cfg.ASR.ServerPath = filepath.Join(dir, "missing-server")
	cfg.ASR.ModelDir = filepath.Join(dir, "missing-model")
	setupTinyDir(t)
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.settingsView(cx)
	}, nsgotest.Size(settingsWidth, settingsHeight), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	for _, id := range []string{"settings-engine-qwen", "settings-engine-tiny", "settings-cancel", "settings-apply"} {
		if !app.Exists("id:" + id) {
			t.Fatalf("missing id:%s", id)
		}
	}
	if app.Exists("id:settings-warning") {
		t.Fatal("warning should not show when Qwen is selected")
	}
	if got := app.Find("id:settings-engine-status-tiny").Text; got != "首次切换需下载 38 MB" {
		t.Errorf("tiny status = %q", got)
	}
	if got := app.Find("id:settings-apply-label").Text; got != "完成" {
		t.Errorf("apply label = %q, want 完成", got)
	}
	if got := app.Find("id:settings-footmeta").Text; !strings.Contains(got, "不上传录音") {
		t.Errorf("footmeta = %q", got)
	}

	app.Press("id:settings-engine-tiny")
	app.WaitFor("id:settings-warning", 2*time.Second)
	if got := app.Find("id:settings-warning-title").Text; !strings.Contains(got, "中英混输时准确率会明显下降") {
		t.Errorf("warning = %q", got)
	}
	if got := app.Find("id:settings-apply-label").Text; got != "下载并切换" {
		t.Errorf("apply label = %q, want 下载并切换", got)
	}
	if got := app.Find("id:settings-cancel-label").Text; got != "保持 Qwen3-ASR" {
		t.Errorf("cancel label = %q", got)
	}
	if got := app.Find("id:settings-footmeta").Text; !strings.Contains(got, "首次使用需下载") {
		t.Errorf("footmeta = %q", got)
	}

	app.Press("id:settings-cancel")
	app.WaitUntil(2*time.Second, func() bool { return !app.Exists("id:settings-warning") })
	if got := app.Find("id:settings-apply-label").Text; got != "完成" {
		t.Errorf("apply after cancel = %q", got)
	}
	if got := ctl.settingsUI.Get().Selected; got != config.ASRProviderOmni {
		t.Errorf("selected = %q", got)
	}
}

func TestSettingsApplyTinyWithDownloadProgress(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.ASR.Provider = config.ASRProviderOmni
	cfg.ASR.ServerPath = filepath.Join(dir, "missing-server")
	cfg.ASR.ModelDir = filepath.Join(dir, "missing-model")
	setupTinyDir(t)
	progressCh := make(chan float64, 1)
	release := make(chan struct{})
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.ensureTinyModels = func(ctx context.Context, progress func(float64)) error {
			progress(<-progressCh)
			<-release
			return writeTinyModelsFiles()
		}
		return ctl.settingsView(cx)
	}, nsgotest.Size(settingsWidth, settingsHeight), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	app.Press("id:settings-engine-tiny")
	app.WaitFor("id:settings-warning", 2*time.Second)
	app.Press("id:settings-apply")
	progressCh <- 0.35
	app.WaitUntil(2*time.Second, func() bool {
		return strings.Contains(app.Find("id:settings-footmeta").Text, "35%")
	})
	if got := app.Find("id:settings-apply-label").Text; got != "下载中 35%" {
		t.Errorf("apply label during download = %q", got)
	}
	close(release)
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.currentASRProvider() == config.ASRProviderTinyASR && strings.Contains(app.Find("id:settings-notice").Text, "已切换到 TinyASR")
	})
	if got := app.Find("id:settings-apply-label").Text; got != "完成" {
		t.Errorf("apply after download = %q", got)
	}
	if got := app.Find("id:settings-engine-status-tiny").Text; got != "已就绪" {
		t.Errorf("tiny status after download = %q", got)
	}
	saved, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.ASR.Provider != config.ASRProviderTinyASR {
		t.Errorf("saved provider = %q", saved.ASR.Provider)
	}

	app.Press("id:settings-engine-qwen")
	app.Press("id:settings-apply")
	app.WaitUntil(2*time.Second, func() bool {
		return ctl.currentASRProvider() == config.ASRProviderOmni && strings.Contains(app.Find("id:settings-notice").Text, "已切换到 Qwen3-ASR")
	})
	saved, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.ASR.Provider != config.ASRProviderOmni {
		t.Errorf("saved provider back = %q", saved.ASR.Provider)
	}
}

func TestSettingsDownloadsMissingTinyModelsWhenAlreadySelected(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.ASR.Provider = config.ASRProviderTinyASR
	setupTinyDir(t)
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		ctl.ensureTinyModels = func(ctx context.Context, progress func(float64)) error {
			return writeTinyModelsFiles()
		}
		return ctl.settingsView(cx)
	}, nsgotest.Size(settingsWidth, settingsHeight))

	if got := app.Find("id:settings-apply-label").Text; got != "下载模型" {
		t.Fatalf("apply label = %q, want 下载模型", got)
	}
	app.Press("id:settings-apply")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:settings-notice") && strings.Contains(app.Find("id:settings-apply-label").Text, "完成")
	})
	if ctl.currentASRProvider() != config.ASRProviderTinyASR {
		t.Errorf("provider = %q", ctl.currentASRProvider())
	}
}

func TestSettingsApplyTinyWithoutHelperShowsError(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.ASR.Provider = config.ASRProviderOmni
	cfg.ASR.ServerPath = filepath.Join(dir, "missing-server")
	cfg.ASR.ModelDir = filepath.Join(dir, "missing-model")
	t.Setenv(tinyasr.DirEnv, t.TempDir())
	t.Setenv(tinyasr.HelperEnv, "")
	var ctl *Controller
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.settingsView(cx)
	}, nsgotest.Size(settingsWidth, settingsHeight))

	app.Press("id:settings-engine-tiny")
	app.WaitFor("id:settings-warning", 2*time.Second)
	if got := app.Find("id:settings-engine-status-tiny").Text; got != "缺少 TinyASR 组件" {
		t.Errorf("tiny status = %q", got)
	}
	if got := app.Find("id:settings-footmeta").Text; !strings.Contains(got, "make tinyasr") {
		t.Errorf("footmeta = %q", got)
	}
	app.Press("id:settings-apply")
	app.WaitFor("id:settings-notice", 2*time.Second)
	if got := app.Find("id:settings-notice").Text; !strings.Contains(got, "make tinyasr") {
		t.Errorf("notice = %q", got)
	}
	if saved, err := config.Load(); err != nil || saved.ASR.Provider != config.ASRProviderOmni {
		t.Errorf("provider should stay omni: %q err=%v", saved.ASR.Provider, err)
	}
}
