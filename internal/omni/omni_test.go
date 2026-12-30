package omni

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"echogo/internal/testaudio"
)

func speechPCM(seconds int) []byte {
	return testaudio.SpeechPCM(seconds, 9000)
}

func endpointOf(t *testing.T, srv *httptest.Server) endpoint {
	t.Helper()
	addr := srv.Listener.Addr().(*net.TCPAddr)
	return endpoint{host: "127.0.0.1", port: addr.Port, model: "fake-model"}
}

func TestStreamPartialAndLiveResult(t *testing.T) {
	var (
		mu          sync.Mutex
		session     map[string]any
		appendBytes int
		gotDone     bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/realtime" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("model") != "fake-model" || r.URL.Query().Get("intent") != "transcription" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := context.Background()
		_, first, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var upd struct {
			Type    string         `json:"type"`
			Session map[string]any `json:"session"`
		}
		if json.Unmarshal(first, &upd) != nil || upd.Type != "session.update" {
			t.Errorf("first message = %s", first)
			return
		}
		mu.Lock()
		session = upd.Session
		mu.Unlock()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription_session.updated","session_id":"sess-1"}`))

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var msg struct {
				Type  string `json:"type"`
				Audio string `json:"audio"`
			}
			_ = json.Unmarshal(data, &msg)
			switch msg.Type {
			case "input_audio_buffer.append":
				raw, _ := base64.StdEncoding.DecodeString(msg.Audio)
				mu.Lock()
				appendBytes += len(raw)
				n := appendBytes
				mu.Unlock()
				if n == 3200 {
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription.segment","event_index":1,"segment_id":0,"text":"今天","is_final":false}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription.segment","event_index":2,"segment_id":0,"text":"今天天气","is_final":true}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription.segment","event_index":3,"segment_id":1,"text":"不错","is_final":true}`))
				}
			case "transcription.done":
				mu.Lock()
				gotDone = true
				mu.Unlock()
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription.completed","text":"今天天气不错"}`))
			}
		}
	}))
	defer srv.Close()

	ep := endpointOf(t, srv)
	s, err := dialStream(context.Background(), ep, StreamOptions{Language: "zh-Hans", Prompt: "SwiftPM\nKubernetes"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	speech := speechPCM(1)
	if err := s.Send(speech[:400]); err != nil {
		t.Fatal(err)
	}
	// 16-bit PCM: 3200 bytes takes 8 chunks of 400 bytes.
	for i := 1; i < 8; i++ {
		if err := s.Send(speech[i*400 : (i+1)*400]); err != nil {
			t.Fatal(err)
		}
	}
	waitPartial(t, s.Events(), "今天天气不错")

	text, err := s.Finish(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if text != "今天天气不错" {
		t.Errorf("text = %q", text)
	}
	mu.Lock()
	defer mu.Unlock()
	if !gotDone {
		t.Error("transcription.done not received")
	}
	if session["language"] != "zh" {
		t.Errorf("language = %v", session["language"])
	}
	if session["final_prompt"] != "SwiftPM\nKubernetes" {
		t.Errorf("final_prompt = %v", session["final_prompt"])
	}
	if session["input_audio_format"] != "pcm16" {
		t.Errorf("session = %v", session)
	}
}

func waitPartial(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("partial %q never arrived", want)
		}
	}
}

func TestStreamFallsBackToFileTranscription(t *testing.T) {
	var (
		mu        sync.Mutex
		gotPrompt string
		gotLang   string
		gotFile   int
	)
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/v1/realtime", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := context.Background()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription_session.updated","session_id":"s"}`))
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if strings.Contains(string(data), "transcription.done") {
				conn.CloseNow()
				return
			}
		}
	})
	mux.HandleFunc("/v1/audio/transcriptions", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Errorf("multipart: %v", err)
			return
		}
		mu.Lock()
		gotPrompt = r.FormValue("prompt")
		gotLang = r.FormValue("language")
		if f, _, err := r.FormFile("file"); err == nil {
			b, _ := io.ReadAll(f)
			gotFile = len(b)
			f.Close()
		}
		mu.Unlock()
		if r.FormValue("model") != "fake-model" || r.FormValue("audio_layout") != "voxt_swift" {
			t.Errorf("form = model %q layout %q", r.FormValue("model"), r.FormValue("audio_layout"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": heartbeat\n\n")
		fmt.Fprint(w, `data: {"type":"transcript.text.done","text":"回退识别结果"}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})

	ep := endpointOf(t, srv)
	s, err := dialStream(context.Background(), ep, StreamOptions{Language: "en", Prompt: "VoxtNew"})
	if err != nil {
		t.Fatal(err)
	}
	input := speechPCM(1)
	if err := s.Send(input); err != nil {
		t.Fatal(err)
	}
	// Give the writer a moment so preview is live, then break the socket path at Finish.
	time.Sleep(50 * time.Millisecond)
	text, err := s.Finish(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if text != "回退识别结果" {
		t.Errorf("text = %q", text)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotPrompt != "VoxtNew" || gotLang != "en" || gotFile != 44+len(input) {
		t.Errorf("final request: prompt=%q lang=%q file=%d", gotPrompt, gotLang, gotFile)
	}
}

func TestStreamSendAfterFinishFails(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/v1/realtime", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := context.Background()
		_, _, _ = conn.Read(ctx)
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription_session.updated","session_id":"s"}`))
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if strings.Contains(string(data), "transcription.done") {
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription.completed","text":""}`))
			}
		}
	})
	s, err := dialStream(context.Background(), endpointOf(t, srv), StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	text, err := s.Finish(context.Background())
	if err != nil || text != "" {
		t.Fatalf("finish = %q, %v", text, err)
	}
	if err := s.Send([]byte{1, 2}); err == nil {
		t.Error("Send after Finish should fail")
	}
}

func TestAssemblerAndJoinParts(t *testing.T) {
	var a assembler
	if got, ok := a.apply(1, 0, "你", false); !ok || got != "你" {
		t.Fatalf("first provisional = %q %v", got, ok)
	}
	if got, ok := a.apply(2, 0, "你好", true); !ok || got != "你好" {
		t.Fatalf("final = %q %v", got, ok)
	}
	if _, ok := a.apply(2, 0, "重复", true); ok {
		t.Error("replayed event should be ignored")
	}
	if got, ok := a.apply(3, 1, "hello", false); !ok || got != "你好hello" {
		t.Fatalf("provisional across scripts = %q", got)
	}
	if got, ok := a.apply(4, 1, "hello world", true); !ok || got != "你好hello world" {
		t.Fatalf("latin prosodic join = %q", got)
	}
	if got := joinParts([]string{"今天", "天气", "不错"}); got != "今天天气不错" {
		t.Errorf("CJK join = %q", got)
	}
	if got := joinParts([]string{"hello", "world"}); got != "hello world" {
		t.Errorf("latin join = %q", got)
	}
}

func TestRuntimeSpawnsAndStopsFakeServer(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' '{\"event\":\"ready\",\"host\":\"127.0.0.1\",\"port\":9999,\"model_name\":\"fake\",\"server_pid\":1}'\nwhile read line; do case \"$line\" in *shutdown*) exit 0;; esac; done\n"
	bin := filepath.Join(dir, "qwen3_asr_server")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(dir, "model")
	if err := os.Mkdir(model, 0o755); err != nil {
		t.Fatal(err)
	}
	rt := NewRuntime(Config{ServerPath: bin, ModelDir: model, StartTimeout: 5 * time.Second, IdleTimeout: -1})
	defer rt.Close()
	ep, release, err := rt.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ep.port != 9999 || ep.model != "fake" {
		t.Errorf("ep = %+v", ep)
	}
	rt.mu.Lock()
	proc := rt.p
	rt.mu.Unlock()
	if proc == nil || !proc.alive() {
		t.Fatal("process should be alive")
	}
	release()
	rt.Close()
	if !proc.wait(2 * time.Second) {
		t.Error("process should be stopped after Close")
	}
}

func TestRuntimeStartFailureDetails(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "server")
	script := "#!/bin/sh\nprintf '%s\\n' '{\"event\":\"failed\",\"reason\":\"bad model\"}'\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(dir, "model")
	_ = os.Mkdir(model, 0o755)
	rt := NewRuntime(Config{ServerPath: bin, ModelDir: model, StartTimeout: 3 * time.Second})
	_, release, err := rt.Acquire(context.Background())
	if err == nil {
		release()
		t.Fatal("want start error")
	}
	if !strings.Contains(err.Error(), "bad model") {
		t.Errorf("err = %v", err)
	}
}

func TestLocateServerAndModel(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "qwen3_asr_server")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	if got, err := LocateServer(Config{ServerPath: bin}); err != nil || got != bin {
		t.Errorf("LocateServer explicit = %q, %v", got, err)
	}
	if _, err := LocateServer(Config{ServerPath: filepath.Join(dir, "missing"), RuntimeDir: filepath.Join(dir, "noruntime")}); !errors.Is(err, ErrRuntimeMissing) {
		t.Errorf("missing server err = %v", err)
	}
	rtDir := filepath.Join(dir, "runtime")
	if err := os.MkdirAll(filepath.Join(rtDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	rtBin := filepath.Join(rtDir, "bin", "qwen3_asr_server")
	if err := os.WriteFile(rtBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := LocateServer(Config{RuntimeDir: rtDir}); err != nil || got != rtBin {
		t.Errorf("LocateServer runtimeDir = %q, %v", got, err)
	}

	root := dir
	snap := filepath.Join(root, "models--mlx-community--Qwen3-ASR-1.7B-8bit", "snapshots", ModelRevision)
	_ = os.MkdirAll(snap, 0o755)
	t.Setenv("HOME", dir)
	if got, err := LocateModel(Config{ModelsRoot: root}); err != nil || got != snap {
		t.Errorf("LocateModel = %q, %v", got, err)
	}
	if _, err := LocateModel(Config{ModelsRoot: filepath.Join(dir, "empty")}); !errors.Is(err, ErrModelMissing) {
		t.Errorf("missing model err = %v", err)
	}
}

func TestStreamPrefersOfflineFinalAndFallsBackToLive(t *testing.T) {
	run := func(t *testing.T, httpStatus int, offline string) (text string, done bool) {
		t.Helper()
		var mu sync.Mutex
		mux := http.NewServeMux()
		srv := httptest.NewServer(mux)
		defer srv.Close()
		mux.HandleFunc("/v1/realtime", func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			ctx := context.Background()
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription_session.updated","session_id":"s"}`))
			for {
				_, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				if strings.Contains(string(data), "transcription.done") {
					mu.Lock()
					done = true
					mu.Unlock()
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription.completed","text":"实时结果"}`))
				}
			}
		})
		mux.HandleFunc("/v1/audio/transcriptions", func(w http.ResponseWriter, r *http.Request) {
			if httpStatus != http.StatusOK {
				w.WriteHeader(httpStatus)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"type\":\"transcript.text.done\",\"text\":%q}\n\n", offline)
			fmt.Fprint(w, "data: [DONE]\n\n")
		})
		s, err := dialStream(context.Background(), endpointOf(t, srv), StreamOptions{Language: "zh"})
		if err != nil {
			t.Fatal(err)
		}
		audio := speechPCM(1)
		for off := 0; off < len(audio); off += 3200 {
			if err := s.Send(audio[off:min(off+3200, len(audio))]); err != nil {
				t.Fatal(err)
			}
		}
		text, err = s.Finish(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		return text, done
	}
	if text, done := run(t, http.StatusOK, "离线结果"); text != "离线结果" || done {
		t.Errorf("offline final: text=%q liveDone=%v", text, done)
	}
	if text, done := run(t, http.StatusInternalServerError, ""); text != "实时结果" || !done {
		t.Errorf("live fallback: text=%q liveDone=%v", text, done)
	}
}

func TestStreamSendWhileFinishDoesNotRace(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/v1/realtime", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := context.Background()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"transcription_session.updated","session_id":"s"}`))
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("/v1/audio/transcriptions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"transcript.text.done\",\"text\":\"完成\"}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	s, err := dialStream(context.Background(), endpointOf(t, srv), StreamOptions{Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	audio := speechPCM(1)
	for off := 0; off < len(audio); off += 3200 {
		if err := s.Send(audio[off:min(off+3200, len(audio))]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Finish(context.Background())
	if err != nil || got != "完成" {
		t.Fatalf("finish = %q, %v", got, err)
	}
}

func TestEchoTail(t *testing.T) {
	terms := []string{"Voxt", "Omni", "SGLang"}
	cases := []struct {
		text    string
		wantCut bool
		found   int
		certain bool
	}{
		{"今天聊到很晚。Voxt，Omni，SGLang。", true, 3, true},
		{"Voxt、Omni", true, 2, true},
		{"今天聊到很晚。Omni，Voxt。", true, 2, false},
		{"我们用 Omni。", false, 0, false},
		{"我说三个词：Voxt，Omni，SGLang。", false, 0, false},
		{"今天聊到很晚。Omni。", true, 1, false},
		{"普通的一句话。", false, 0, false},
	}
	for _, c := range cases {
		cut, found, certain := echoTail(c.text, terms, false)
		if (cut >= 0) != c.wantCut || len(found) != c.found || (c.wantCut && certain != c.certain) {
			t.Errorf("echoTail(%q) = cut %d found %v certain %v", c.text, cut, found, certain)
		}
	}
}

func TestTranscribePCMEchoGuard(t *testing.T) {
	serve := func(t *testing.T, handle func(prompt string) (string, int)) (*httptest.Server, *atomic.Int32, *[]string) {
		t.Helper()
		var calls atomic.Int32
		var prompts []string
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/audio/transcriptions" {
				http.NotFound(w, r)
				return
			}
			_ = r.ParseMultipartForm(8 << 20)
			prompt := r.FormValue("prompt")
			calls.Add(1)
			mu.Lock()
			prompts = append(prompts, prompt)
			mu.Unlock()
			text, status := handle(prompt)
			if status != http.StatusOK {
				w.WriteHeader(status)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"type\":\"transcript.text.done\",\"text\":%q}\n\n", text)
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		t.Cleanup(srv.Close)
		return srv, &calls, &prompts
	}
	ctx := context.Background()
	terms := "Voxt\nOmni\nSGLang"

	t.Run("drops echoed tail after speech", func(t *testing.T) {
		srv, calls, prompts := serve(t, func(prompt string) (string, int) {
			if prompt == "" {
				return "我们今天讨论模型。", http.StatusOK
			}
			return "我们今天讨论模型。Voxt，Omni，SGLang。", http.StatusOK
		})
		got, err := transcribePCM(ctx, endpointOf(t, srv), speechPCM(1), "zh", terms)
		if err != nil {
			t.Fatal(err)
		}
		if got != "我们今天讨论模型。" {
			t.Errorf("text = %q", got)
		}
		if calls.Load() != 2 || len(*prompts) != 2 || (*prompts)[1] != "" {
			t.Errorf("calls=%d prompts=%q", calls.Load(), *prompts)
		}
	})

	t.Run("drops certain echo when plain fails", func(t *testing.T) {
		srv, _, _ := serve(t, func(prompt string) (string, int) {
			if prompt == "" {
				return "", http.StatusInternalServerError
			}
			return "嗯。Voxt，Omni，SGLang。", http.StatusOK
		})
		got, err := transcribePCM(ctx, endpointOf(t, srv), speechPCM(1), "zh", terms)
		if err != nil {
			t.Fatal(err)
		}
		if got != "嗯。" {
			t.Errorf("text = %q", got)
		}
	})

	t.Run("keeps real terms and does not re-request", func(t *testing.T) {
		srv, calls, _ := serve(t, func(prompt string) (string, int) {
			return "我们用 Omni。", http.StatusOK
		})
		got, err := transcribePCM(ctx, endpointOf(t, srv), speechPCM(1), "zh", terms)
		if err != nil {
			t.Fatal(err)
		}
		if got != "我们用 Omni。" || calls.Load() != 1 {
			t.Errorf("text=%q calls=%d", got, calls.Load())
		}
	})
}

func TestNormalizeLang(t *testing.T) {
	cases := map[string]string{"zh-Hans": "zh", "EN_us": "en", "yue": "yue", "klingon": "", "": ""}
	for in, want := range cases {
		if got := normalizeLang(in); got != want {
			t.Errorf("normalizeLang(%q) = %q, want %q", in, got, want)
		}
	}
}
