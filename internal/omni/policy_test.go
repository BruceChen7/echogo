package omni

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSplitChunksLongAudio(t *testing.T) {
	pcm := speechPCM(70)
	chunks := splitChunks(pcm)
	if len(chunks) < 2 {
		t.Fatalf("chunks = %d, want split", len(chunks))
	}
	total := 0
	for _, c := range chunks {
		total += len(c)
		if len(c) > (chunkSeconds+chunkSearchSec)*SampleRate*2 {
			t.Errorf("chunk too long: %d bytes", len(c))
		}
	}
	if total != len(pcm) {
		t.Errorf("chunk bytes total %d, want %d", total, len(pcm))
	}
}

func TestFinalTimeoutFor(t *testing.T) {
	short := finalTimeoutFor(make([]byte, SampleRate*2*6))
	if short != 66*time.Second {
		t.Errorf("6s timeout = %v, want 66s", short)
	}
	long := finalTimeoutFor(make([]byte, SampleRate*2*120))
	if long != 180*time.Second {
		t.Errorf("120s timeout = %v, want 180s", long)
	}
}

func TestTranscribePCMSkipsSilence(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer srv.Close()
	got, err := transcribePCM(context.Background(), endpointOf(t, srv), make([]byte, SampleRate*4), "zh", "微信")
	if err != nil || got != "" || calls.Load() != 0 {
		t.Fatalf("silence: got=%q err=%v calls=%d", got, err, calls.Load())
	}
}

func TestTranscribePCMChunksLongAudio(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseMultipartForm(8 << 20)
		n := calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"type\":\"transcript.text.done\",\"text\":%q}\n\n", fmt.Sprintf("第%d段", n))
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	got, err := transcribePCM(context.Background(), endpointOf(t, srv), speechPCM(70), "zh", "")
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() < 2 || !strings.Contains(got, "第1段") || !strings.Contains(got, "第2段") {
		t.Errorf("calls=%d text=%q", calls.Load(), got)
	}
}
