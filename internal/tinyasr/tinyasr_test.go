package tinyasr

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"echogo/internal/testaudio"
)

func setupFake(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(DirEnv, dir)
	t.Setenv(HelperEnv, "")
	if err := os.MkdirAll(ModelsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ModelPath(), []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(VadPath(), []byte("vad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(dir, "bin", "tinyasr-helper")
	if err := os.WriteFile(helperPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestStreamEventsAndFinish(t *testing.T) {
	setupFake(t, `#!/bin/sh
head -c 4 >/dev/null
printf '%s\n' '[{"type":"partial","open":[{"text":"你"}]}]'
cat >/dev/null
printf '%s\n' '[{"type":"commit","words":[{"text":"你"},{"text":"好","join":true}]}]'
`)
	s, err := Open(context.Background(), Options{Language: "zh", Prompt: "SwiftPM"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Send(make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-s.Events():
		if !strings.Contains(got, "你") {
			t.Fatalf("preview = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for preview")
	}
	text, err := s.Finish(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if text != "你好" {
		t.Errorf("final = %q, want 你好", text)
	}
}

func TestTranscribePCMFileMode(t *testing.T) {
	setupFake(t, `#!/bin/sh
cat >/dev/null
printf '%s\n' '[{"text":"hello"},{"text":"world"}]'
printf '%s\n' '[{"text":"中文"}]'
`)
	got, err := TranscribePCM(context.Background(), testaudio.SpeechPCM(1, 9000), Options{Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello world 中文" {
		t.Errorf("transcribe = %q", got)
	}
}

func TestTranscribePCMSkipsSilence(t *testing.T) {
	setupFake(t, "#!/bin/sh\nexit 1\n")
	got, err := TranscribePCM(context.Background(), make([]byte, 3200), Options{Language: "zh"})
	if err != nil || got != "" {
		t.Fatalf("silence = %q, %v", got, err)
	}
}

func TestLocateHelperMissing(t *testing.T) {
	t.Setenv(DirEnv, t.TempDir())
	t.Setenv(HelperEnv, "")
	_, err := LocateHelper()
	if !errors.Is(err, ErrHelperMissing) {
		t.Fatalf("err = %v, want ErrHelperMissing", err)
	}
}

func TestEnsureModelsDownloadsAndDecompresses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(DirEnv, dir)
	var hits atomic.Int32
	gz := func(s string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		return b.Bytes()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/zh.tzf.gz":
			_, _ = w.Write(gz("zh-model"))
		case "/silero_vad.onnx.gz":
			_, _ = w.Write(gz("vad-model"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldBase := downloadBaseURL
	downloadBaseURL = srv.URL
	defer func() { downloadBaseURL = oldBase }()

	var lastDone, lastTotal int64
	if err := EnsureModels(context.Background(), func(done, total int64) {
		lastDone, lastTotal = done, total
	}); err != nil {
		t.Fatal(err)
	}
	if !ModelsReady() {
		t.Fatal("models should be ready")
	}
	zh, err := os.ReadFile(ModelPath())
	if err != nil || string(zh) != "zh-model" {
		t.Errorf("zh model = %q err=%v", zh, err)
	}
	vad, err := os.ReadFile(VadPath())
	if err != nil || string(vad) != "vad-model" {
		t.Errorf("vad model = %q err=%v", vad, err)
	}
	if lastDone != lastTotal || lastTotal != downloadTotalSize {
		t.Errorf("progress = %d/%d", lastDone, lastTotal)
	}
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2", hits.Load())
	}
	if err := EnsureModels(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Errorf("cached EnsureModels hit network: %d", hits.Load())
	}
}
