package omni

import (
	"bytes"
	"context"
	"errors"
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

func TestSplitChunksBoundaries(t *testing.T) {
	cases := []struct {
		seconds int
		want    int
	}{
		{30, 1},
		{60, 1},
		{65, 1},
		{66, 2},
		{121, 3},
	}
	for _, c := range cases {
		chunks := splitChunks(speechPCM(c.seconds))
		if len(chunks) != c.want {
			t.Errorf("%ds chunks = %d, want %d", c.seconds, len(chunks), c.want)
		}
		if c.seconds <= 65 {
			if got := len(chunks[0]) / 2; got != SampleRate*c.seconds {
				t.Errorf("%ds chunk samples = %d, want %d", c.seconds, got, SampleRate*c.seconds)
			}
		}
	}
	short := splitChunks(speechPCM(1)[:SampleRate])
	if len(short) != 1 || len(short[0])/2 != SampleRate*minChunkSeconds {
		t.Errorf("short chunk not padded to minChunkSeconds: %d", len(short))
	}
}

func TestQuietestCutLandsInSilence(t *testing.T) {
	pcm := speechPCM(70)
	from, to := SampleRate*55, SampleRate*65
	cut := quietestCut(pcm, from, to, SampleRate/10)
	if (cut-1)%SampleRate < SampleRate*4/5 {
		t.Errorf("cut at sample %d (phase %d) is inside speech", cut, (cut-1)%SampleRate)
	}
	if after := splitChunks(pcm); len(after) < 2 {
		t.Errorf("70s audio not split")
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

func TestTranscribePCMDoesNotMutateInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"transcript.text.done\",\"text\":\"ok\"}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	in := speechPCM(1)
	original := append([]byte(nil), in...)
	if _, err := transcribePCM(context.Background(), endpointOf(t, srv), in, "zh", ""); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(in, original) {
		t.Error("transcribePCM mutated caller PCM")
	}
}

func TestTranscribePCMTotalBudget(t *testing.T) {
	old := finalBudgetFor
	defer func() { finalBudgetFor = old }()
	finalBudgetFor = func([]byte) time.Duration { return 160 * time.Millisecond }
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(100 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"transcript.text.done\",\"text\":\"ok\"}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	_, err := transcribePCM(context.Background(), endpointOf(t, srv), speechPCM(70), "zh", "")
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline", err)
	}
	if calls.Load() < 2 {
		t.Errorf("calls = %d, want multiple chunks attempted", calls.Load())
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
