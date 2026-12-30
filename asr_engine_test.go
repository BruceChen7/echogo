package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"echogo/internal/config"
	"echogo/internal/omni"
	"echogo/internal/testaudio"
)

func TestControllerDispatchesTinyASRProvider(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.ASR.Provider = config.ASRProviderTinyASR
	tinyDir := setupTinyDir(t)
	helperPath := filepath.Join(tinyDir, "bin", "tinyasr-helper")
	script := `#!/bin/sh
case " $* " in
  *" --file "*) cat >/dev/null; printf '%s\n' '[{"text":"tiny-file"}]' ;;
  *) cat >/dev/null; printf '%s\n' '[{"type":"commit","words":[{"text":"tiny-live"}]}]' ;;
esac
`
	if err := os.WriteFile(helperPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTinyModels(t)
	var ctl *Controller
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ctl = newController(cx, cfg)
		return ctl.panelView(cx)
	})
	if got := ctl.readinessFor(config.ASRProviderTinyASR); got != "" {
		t.Fatalf("tiny readiness = %q", got)
	}
	if got := ctl.currentASRProvider(); got != config.ASRProviderTinyASR {
		t.Fatalf("provider = %q", got)
	}
	live, err := ctl.openLive(context.Background(), omni.StreamOptions{Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	text, err := live.Finish(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if text != "tiny-live" {
		t.Errorf("live text = %q", text)
	}
	fileText, err := ctl.defaultTranscribe(context.Background(), testaudio.SpeechPCM(1, 9000), omni.StreamOptions{Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	if fileText != "tiny-file" {
		t.Errorf("file text = %q", fileText)
	}
}
