package omni

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRealLiveSession runs against the installed Voxt runtime and model.
// Enable with ECHOGO_REAL_WAV=/path/to/16k-mono.wav.
func TestRealLiveSession(t *testing.T) {
	wavPath := os.Getenv("ECHOGO_REAL_WAV")
	if wavPath == "" {
		t.Skip("set ECHOGO_REAL_WAV to run against the real Qwen3-ASR runtime")
	}
	data, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) <= 44 {
		t.Fatal("wav too short")
	}
	pcm := data[44:]

	rt := NewRuntime(Config{})
	defer rt.Close()
	start := time.Now()
	s, err := rt.Open(context.Background(), StreamOptions{Language: "zh", Prompt: "SwiftPM\nKubernetes"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	t.Logf("session ready in %v", time.Since(start).Round(time.Millisecond))

	partials := make(chan string, 64)
	go func() {
		for text := range s.Events() {
			select {
			case partials <- text:
			default:
			}
		}
	}()

	chunk := 3200 // 100 ms
	sentLive := false
	for off := 0; off < len(pcm); off += chunk {
		end := min(off+chunk, len(pcm))
		if err := s.Send(pcm[off:end]); err != nil {
			t.Fatalf("send: %v", err)
		}
		if !sentLive && off >= 10*chunk {
			sentLive = true
			select {
			case got := <-partials:
				t.Logf("partial after ~%v: %q", time.Duration(off/3200)*100*time.Millisecond, got)
			case <-time.After(3 * time.Second):
				t.Error("no partial arrived in the first second of audio")
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	start = time.Now()
	text, err := s.Finish(context.Background())
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	t.Logf("final (%v): %q", time.Since(start).Round(time.Millisecond), text)
	if strings.TrimSpace(text) == "" {
		t.Fatal("empty transcript")
	}
	if !strings.Contains(text, "今天") {
		t.Errorf("unexpected transcript %q", text)
	}

	// The whole-file Final with the same prompt (Voxt's context-bias path).
	text2, err := s.finalHTTP(context.Background(), pcm)
	if err != nil {
		t.Fatalf("finalHTTP: %v", err)
	}
	t.Logf("finalHTTP with prompt: %q", text2)
}
