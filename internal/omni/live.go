package omni

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"echogo/internal/dsp"
	"echogo/internal/vad"
)

const (
	SampleRate = 16000
	// liveResultTimeout bounds waiting for transcription.completed after transcription.done.
	liveResultTimeout = 20 * time.Second
	connectTimeout    = 15 * time.Second
	maxQueuedChunks   = 256
)

var loopback = &http.Client{Transport: &http.Transport{
	Proxy:               nil,
	MaxIdleConnsPerHost: 4,
	IdleConnTimeout:     30 * time.Second,
}}

type StreamOptions struct {
	Language string
	// Prompt is the recognition context bias (personal vocabulary), one term per line.
	Prompt string
}

type Stream struct {
	ep        endpoint
	conn      *websocket.Conn
	ctx       context.Context
	cancel    context.CancelFunc
	sessionID string
	language  string
	prompt    string
	release   func()
	closeOnce sync.Once

	writeMu sync.Mutex
	out     chan []byte

	mu        sync.Mutex
	audio     []byte
	preview   bool
	finished  bool
	closed    bool
	events    chan string
	completed chan string
	readDone  chan struct{}
	readErr   error
	asm       assembler
}

// Open starts a realtime streaming session on the model server.
func (r *Runtime) Open(ctx context.Context, opts StreamOptions) (*Stream, error) {
	ep, release, err := r.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	s, err := dialStream(ctx, ep, opts)
	if err != nil {
		release()
		return nil, err
	}
	s.release = release
	return s, nil
}

func dialStream(ctx context.Context, ep endpoint, opts StreamOptions) (*Stream, error) {
	dctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	u := url.URL{
		Scheme:   "ws",
		Host:     ep.host + ":" + strconv.Itoa(ep.port),
		Path:     "/v1/realtime",
		RawQuery: url.Values{"intent": {"transcription"}, "model": {ep.model}}.Encode(),
	}
	conn, _, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{HTTPClient: loopback})
	if err != nil {
		return nil, &Error{Msg: "连接本地语音识别服务失败", Err: err}
	}
	conn.SetReadLimit(1 << 20)

	session := map[string]any{"input_audio_format": "pcm16", "turn_detection": nil}
	if lang := normalizeLang(opts.Language); lang != "" {
		session["language"] = lang
	}
	if strings.TrimSpace(opts.Prompt) != "" {
		session["final_prompt"] = opts.Prompt
	}
	if err := writeJSON(dctx, conn, map[string]any{"type": "session.update", "session": session}); err != nil {
		conn.CloseNow()
		return nil, &Error{Msg: "初始化本地识别会话失败", Err: err}
	}
	sessionID := ""
	for {
		ev, err := readEvent(dctx, conn)
		if err != nil {
			conn.CloseNow()
			return nil, &Error{Msg: "初始化本地识别会话失败", Err: err}
		}
		if ev.Type == "transcription_session.updated" {
			sessionID = ev.SessionID
			break
		}
		if ev.Type == "error" {
			conn.CloseNow()
			return nil, &Error{Msg: "本地识别服务拒绝了会话：" + ev.code()}
		}
	}

	sctx, scancel := context.WithCancel(context.Background())
	s := &Stream{
		ep: ep, conn: conn, ctx: sctx, cancel: scancel, sessionID: sessionID,
		language: normalizeLang(opts.Language), prompt: opts.Prompt,
		audio: make([]byte, 0, 64<<10),
		out:   make(chan []byte, maxQueuedChunks), preview: true,
		events: make(chan string, 32), completed: make(chan string, 1), readDone: make(chan struct{}),
	}
	go s.writeLoop()
	go s.readLoop()
	return s, nil
}

func normalizeLang(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if i := strings.IndexAny(c, "-_"); i > 0 {
		c = c[:i]
	}
	switch c {
	case "zh", "en", "yue", "ar", "de", "fr", "es", "pt", "id", "it", "ko", "ru", "th", "vi",
		"ja", "tr", "hi", "ms", "nl", "sv", "da", "fi", "pl", "cs", "tl", "fa", "el", "hu", "mk", "ro":
		return c
	default:
		return ""
	}
}

type realtimeEvent struct {
	Type      string `json:"type"`
	Index     int    `json:"event_index"`
	Segment   int    `json:"segment_id"`
	Text      string `json:"text"`
	Final     bool   `json:"is_final"`
	SessionID string `json:"session_id"`
	Error     *struct {
		Type string `json:"type"`
		Code string `json:"code"`
	} `json:"error"`
}

func (e realtimeEvent) code() string {
	if e.Error != nil && e.Error.Code != "" {
		return e.Error.Code
	}
	return "error"
}

func writeJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	b, _ := json.Marshal(v)
	return conn.Write(ctx, websocket.MessageText, b)
}

func readEvent(ctx context.Context, conn *websocket.Conn) (realtimeEvent, error) {
	for {
		typ, b, err := conn.Read(ctx)
		if err != nil {
			return realtimeEvent{}, err
		}
		var ev realtimeEvent
		if typ == websocket.MessageText && json.Unmarshal(b, &ev) == nil && ev.Type != "" {
			return ev, nil
		}
	}
}

const audioAppendPrefix = `{"type":"input_audio_buffer.append","audio":"`
const audioAppendSuffix = `"}`

func (s *Stream) writeLoop() {
	var frame []byte
	for {
		select {
		case chunk := <-s.out:
			s.mu.Lock()
			if !s.preview {
				s.mu.Unlock()
				continue
			}
			encLen := base64.StdEncoding.EncodedLen(len(chunk))
			need := len(audioAppendPrefix) + encLen + len(audioAppendSuffix)
			if cap(frame) < need {
				frame = make([]byte, need)
			} else {
				frame = frame[:need]
			}
			copy(frame, audioAppendPrefix)
			base64.StdEncoding.Encode(frame[len(audioAppendPrefix):len(audioAppendPrefix)+encLen], chunk)
			copy(frame[len(audioAppendPrefix)+encLen:], audioAppendSuffix)
			s.mu.Unlock()
			ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
			s.writeMu.Lock()
			err := s.conn.Write(ctx, websocket.MessageText, frame)
			s.writeMu.Unlock()
			cancel()
			if err != nil {
				s.stopPreview()
			}
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *Stream) stopPreview() {
	s.mu.Lock()
	s.preview = false
	s.mu.Unlock()
}

func (s *Stream) readLoop() {
	defer close(s.readDone)
	for {
		ev, err := readEvent(s.ctx, s.conn)
		if err != nil {
			s.mu.Lock()
			if s.readErr == nil && !s.closed {
				s.readErr = err
			}
			s.mu.Unlock()
			return
		}
		switch ev.Type {
		case "transcription.completed":
			select {
			case s.completed <- ev.Text:
			default:
			}
			return
		case "transcription.segment":
			s.mu.Lock()
			text, ok := s.asm.apply(ev.Index, ev.Segment, ev.Text, ev.Final)
			s.mu.Unlock()
			if ok {
				select {
				case s.events <- text:
				default:
					// drop the oldest partial so the newest text still lands
					select {
					case <-s.events:
					default:
					}
					select {
					case s.events <- text:
					default:
					}
				}
			}
		case "error":
			s.stopPreview()
			s.conn.CloseNow()
			s.mu.Lock()
			if s.readErr == nil {
				s.readErr = &Error{Msg: "本地识别服务报错：" + ev.code()}
			}
			s.mu.Unlock()
			return
		}
	}
}

// Events delivers live partial transcripts as segments arrive.
func (s *Stream) Events() <-chan string { return s.events }

// Send queues a PCM16 mono chunk at 16 kHz for preview and keeps it for the Final.
func (s *Stream) Send(pcm []byte) error {
	if len(pcm) == 0 {
		return nil
	}
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}
	s.mu.Lock()
	if s.finished || s.closed {
		s.mu.Unlock()
		return errors.New("omni: stream already finished")
	}
	start := len(s.audio)
	s.audio = append(s.audio, pcm...)
	chunk := s.audio[start:]
	preview := s.preview
	s.mu.Unlock()
	if preview {
		select {
		case s.out <- chunk:
		default:
			s.stopPreview()
		}
	}
	return nil
}

// Finish ends the stream and returns the authoritative offline transcript,
// falling back to the live session's result only when the Final request fails.
func (s *Stream) Finish(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return "", errors.New("omni: stream already finished")
	}
	s.finished = true
	preview := s.preview && s.readErr == nil
	s.preview = false
	audio := s.audio
	s.audio = nil
	s.mu.Unlock()

	text, err := s.finalHTTP(ctx, audio)
	if err == nil {
		s.Close()
		return text, nil
	}
	if preview && ctx.Err() == nil {
		if live, ok := s.finishLive(ctx); ok {
			s.Close()
			return live, nil
		}
	}
	s.Close()
	return text, err
}

func (s *Stream) finishLive(ctx context.Context) (string, bool) {
	done, _ := json.Marshal(map[string]string{"type": "transcription.done"})
	s.writeMu.Lock()
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err := s.conn.Write(wctx, websocket.MessageText, done)
	cancel()
	s.writeMu.Unlock()
	if err != nil {
		return "", false
	}
	timer := time.NewTimer(liveResultTimeout)
	defer timer.Stop()
	select {
	case text := <-s.completed:
		return text, true
	case <-s.readDone:
		select {
		case text := <-s.completed:
			return text, true
		default:
			return "", false
		}
	case <-timer.C:
		return "", false
	case <-ctx.Done():
		return "", false
	}
}

func (s *Stream) finalHTTP(ctx context.Context, pcm []byte) (string, error) {
	return transcribeOwnedPCM(ctx, s.ep, pcm, s.language, s.prompt)
}

func (r *Runtime) Transcribe(ctx context.Context, pcm []byte, opts StreamOptions) (string, error) {
	ep, release, err := r.Acquire(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	return transcribePCM(ctx, ep, pcm, normalizeLang(opts.Language), opts.Prompt)
}

func transcribePCM(ctx context.Context, ep endpoint, pcm []byte, language, prompt string) (string, error) {
	n := len(pcm) / 2 * 2
	owned := append([]byte(nil), pcm[:n]...)
	return transcribeOwnedPCM(ctx, ep, owned, language, prompt)
}

var finalBudgetFor = finalTimeoutFor

func transcribeOwnedPCM(ctx context.Context, ep endpoint, pcm []byte, language, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, finalBudgetFor(pcm))
	defer cancel()
	prepared := dsp.ProcessFileInPlace(pcm, SampleRate, vad.Defaults())
	if !prepared.Analysis.Speech {
		return "", nil
	}
	terms := promptTerms(prompt)
	var parts []string
	offset := 0
	for _, chunk := range splitChunks(prepared.PCM) {
		samples := len(chunk) / 2
		if !speechInRange(prepared.Analysis.Segments, offset, offset+samples) {
			offset += samples
			continue
		}
		text, err := transcribePCMOnce(ctx, ep, chunk, language, prompt)
		if err != nil {
			return "", err
		}
		if len(terms) > 0 {
			text = trimEcho(ctx, ep, chunk, language, terms, text)
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		parts = append(parts, text)
		offset += samples
	}
	return joinParts(parts), nil
}

func speechInRange(segments []vad.Segment, from, to int) bool {
	for _, s := range segments {
		if s.Start < to && s.End > from {
			return true
		}
	}
	return false
}

func transcribePCMOnce(ctx context.Context, ep endpoint, pcm []byte, language, prompt string) (string, error) {
	if len(pcm) == 0 {
		return "", nil
	}
	fctx, cancel := context.WithTimeout(ctx, finalTimeoutFor(pcm))
	defer cancel()
	seconds := float64(len(pcm)/2) / SampleRate
	maxTokens := int(math.Ceil(seconds*28)) + 64
	maxTokens = min(max(maxTokens, 256), 8192)

	var body bytes.Buffer
	body.Grow(len(pcm) + len(prompt) + len(language) + 1024)
	w := multipart.NewWriter(&body)
	field := func(k, v string) { _ = w.WriteField(k, v) }
	field("model", ep.model)
	field("stream", "true")
	field("response_format", "json")
	if language != "" {
		field("language", language)
	}
	if strings.TrimSpace(prompt) != "" {
		field("prompt", prompt)
	}
	field("max_new_tokens", strconv.Itoa(maxTokens))
	field("stop_at_end_of_text", "true")
	field("stop_on_token_loop", "true")
	field("include_generation_metadata", "true")
	field("audio_layout", "voxt_swift")
	fw, _ := w.CreateFormFile("file", "audio.wav")
	header := wavHeader(uint32(len(pcm)))
	_, _ = fw.Write(header[:])
	_, _ = fw.Write(pcm)
	_ = w.Close()

	req, err := http.NewRequestWithContext(fctx, http.MethodPost, ep.base()+"/v1/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := loopback.Do(req)
	if err != nil {
		return "", &Error{Msg: "本地识别请求失败", Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return "", &Error{Msg: fmt.Sprintf("本地识别服务返回 HTTP %d：%s", resp.StatusCode, snippets(raw))}
	}
	rd := bufio.NewReaderSize(resp.Body, 64<<10)
	text := ""
	got := false
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				if got {
					return text, nil
				}
				return "", &Error{Msg: "本地识别在返回结果前结束了"}
			}
			return "", &Error{Msg: "本地识别响应中断", Err: err}
		}
		payload, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data:")
		if !ok {
			continue
		}
		payload = strings.TrimSpace(payload)
		if payload == "[DONE]" {
			if got {
				return text, nil
			}
			return "", &Error{Msg: "本地识别在返回结果前结束了"}
		}
		var ev struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Err  *struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(payload), &ev) != nil || ev.Type == "" {
			continue
		}
		switch ev.Type {
		case "transcript.text.done":
			text, got = ev.Text, true
		case "error":
			code := "error"
			if ev.Err != nil && ev.Err.Code != "" {
				code = ev.Err.Code
			}
			return "", &Error{Msg: "本地识别服务报错：" + code}
		}
	}
}
func snippets(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func (s *Stream) Close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		s.cancel()
		_ = s.conn.Close(websocket.StatusNormalClosure, "")
		if s.release != nil {
			s.release()
		}
	})
}

// assembler rebuilds the live transcript from segment events: a segment's latest
// hypothesis replaces the previous one, finals are kept, replayed events ignored.
type assembler struct {
	lastIndex   int
	finals      map[int]string
	provSegment int
	provText    string
	hasProv     bool
}

func (a *assembler) apply(index, segment int, text string, final bool) (string, bool) {
	if index > 0 {
		if index <= a.lastIndex {
			return "", false
		}
		a.lastIndex = index
	}
	if a.finals == nil {
		a.finals = map[int]string{}
	}
	if final {
		a.finals[segment] = text
		if a.hasProv && a.provSegment == segment {
			a.hasProv, a.provText = false, ""
		}
	} else if _, done := a.finals[segment]; !done {
		a.provSegment, a.provText, a.hasProv = segment, text, true
	} else {
		return "", false
	}
	return a.text(), true
}

func (a *assembler) text() string {
	ids := make([]int, 0, len(a.finals))
	for id := range a.finals {
		ids = append(ids, id)
	}
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
	parts := make([]string, 0, len(ids)+1)
	for _, id := range ids {
		parts = append(parts, a.finals[id])
	}
	if a.hasProv {
		parts = append(parts, a.provText)
	}
	return joinParts(parts)
}

var unspacedRanges = [][2]rune{
	{0x0E00, 0x0EFF}, {0x1000, 0x109F}, {0x1780, 0x17FF}, {0x2E80, 0x303F},
	{0x3040, 0x30FF}, {0x3400, 0x9FFF}, {0xF900, 0xFAFF}, {0xFF00, 0xFFEF},
	{0x20000, 0x2FA1F},
}

func spaced(r rune) bool {
	if r == utf8.RuneError || strings.ContainsRune(" \t\n\r\v\f\u00a0\u3000", r) {
		return false
	}
	for _, u := range unspacedRanges {
		if r >= u[0] && r <= u[1] {
			return false
		}
	}
	return true
}

func joinParts(parts []string) string {
	var b strings.Builder
	var last rune
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if b.Len() > 0 {
			first, _ := utf8.DecodeRuneInString(p)
			if spaced(last) && spaced(first) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(p)
		last, _ = utf8.DecodeLastRuneInString(p)
	}
	return b.String()
}

func wavHeader(dataBytes uint32) [44]byte {
	var h [44]byte
	copy(h[0:4], "RIFF")
	binary.LittleEndian.PutUint32(h[4:8], 36+dataBytes)
	copy(h[8:12], "WAVE")
	copy(h[12:16], "fmt ")
	binary.LittleEndian.PutUint32(h[16:20], 16)
	binary.LittleEndian.PutUint16(h[20:22], 1)
	binary.LittleEndian.PutUint16(h[22:24], 1)
	binary.LittleEndian.PutUint32(h[24:28], SampleRate)
	binary.LittleEndian.PutUint32(h[28:32], SampleRate*2)
	binary.LittleEndian.PutUint16(h[32:34], 2)
	binary.LittleEndian.PutUint16(h[34:36], 16)
	copy(h[36:40], "data")
	binary.LittleEndian.PutUint32(h[40:44], dataBytes)
	return h
}
