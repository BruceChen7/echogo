package tinyasr

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"echogo/internal/dsp"
	"echogo/internal/vad"
)

const (
	DirEnv            = "ECHOGO_TINYASR_DIR"
	HelperEnv         = "ECHOGO_TINYASR_HELPER"
	modelFile         = "zh.tzf"
	vadFile           = "silero_vad.onnx"
	zhDownloadBytes   = int64(37248441)
	vadDownloadBytes  = int64(1936861)
	downloadTotalSize = zhDownloadBytes + vadDownloadBytes
)

var downloadBaseURL = "https://raw.githubusercontent.com/dkaraush/tinyasr/39021c5372df3d311c9968583c60331e03ab097b/models"

var (
	ErrHelperMissing = errors.New("找不到 TinyASR 组件：请运行 make tinyasr")
	ErrModelsMissing = errors.New("TinyASR 中文模型尚未下载")
)

type Options struct {
	Language string
	Prompt   string
}

func BaseDir() string {
	if dir := strings.TrimSpace(os.Getenv(DirEnv)); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".echogo", "tinyasr")
	}
	return filepath.Join(home, "Library", "Application Support", "EchoGo", "tinyasr")
}

func ModelsDir() string { return filepath.Join(BaseDir(), "models") }
func ModelPath() string { return filepath.Join(ModelsDir(), modelFile) }
func VadPath() string   { return filepath.Join(ModelsDir(), vadFile) }

func ModelsReady() bool { return isFile(ModelPath()) && isFile(VadPath()) }

func LocateHelper() (string, error) {
	if path := strings.TrimSpace(os.Getenv(HelperEnv)); path != "" {
		if isFile(path) {
			return path, nil
		}
		return "", fmt.Errorf("%w（%s 不存在）", ErrHelperMissing, path)
	}
	path := filepath.Join(BaseDir(), "bin", "tinyasr-helper")
	if isFile(path) {
		return path, nil
	}
	return "", fmt.Errorf("%w（%s 不存在）", ErrHelperMissing, path)
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func EnsureModels(ctx context.Context, progress func(done, total int64)) error {
	if ModelsReady() {
		if progress != nil {
			progress(downloadTotalSize, downloadTotalSize)
		}
		return nil
	}
	if err := os.MkdirAll(ModelsDir(), 0o700); err != nil {
		return err
	}
	if progress == nil {
		progress = func(int64, int64) {}
	}
	files := []struct {
		dest string
		url  string
		size int64
	}{
		{ModelPath(), downloadBaseURL + "/zh.tzf.gz", zhDownloadBytes},
		{VadPath(), downloadBaseURL + "/silero_vad.onnx.gz", vadDownloadBytes},
	}
	done := int64(0)
	for _, f := range files {
		if isFile(f.dest) {
			done += f.size
			progress(done, downloadTotalSize)
			continue
		}
		base := done
		err := downloadGzip(ctx, f.url, f.dest, f.size, func(n int64) {
			progress(min(base+n, downloadTotalSize), downloadTotalSize)
		})
		if err != nil {
			return err
		}
		done += f.size
		progress(min(done, downloadTotalSize), downloadTotalSize)
	}
	return nil
}

func downloadGzip(ctx context.Context, url, dest string, expected int64, onBytes func(int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载 TinyASR 模型失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 TinyASR 模型失败：HTTP %d", resp.StatusCode)
	}
	cr := &countingReader{r: resp.Body, expected: expected, onRead: onBytes}
	gz, err := gzip.NewReader(cr)
	if err != nil {
		return fmt.Errorf("解压 TinyASR 模型失败：%w", err)
	}
	defer gz.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".tinyasr-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, gz); err != nil {
		return fmt.Errorf("下载 TinyASR 模型失败：%w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	cleanup = false
	return nil
}

type countingReader struct {
	r        io.Reader
	expected int64
	read     int64
	onRead   func(int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.read += int64(n)
		if c.onRead != nil {
			c.onRead(min(c.read, c.expected))
		}
	}
	return n, err
}

type word struct {
	Text string `json:"text"`
	Join bool   `json:"join"`
}

type event struct {
	Type  string `json:"type"`
	Words []word `json:"words"`
	Open  []word `json:"open"`
	Tail  []word `json:"tail"`
}

type Stream struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	events   chan string
	done     chan struct{}
	fileMode bool

	writeMu     sync.Mutex
	mu          sync.Mutex
	bytes       int64
	committed   []word
	partial     []word
	fileWords   []word
	lastPreview string
	final       string
	err         error
	finished    bool
	stderr      tailBuffer

	closeOnce  sync.Once
	finishOnce sync.Once
	finishText string
	finishErr  error
}

func Open(ctx context.Context, opts Options) (*Stream, error) {
	return start(ctx, opts, false)
}

func TranscribePCM(ctx context.Context, pcm []byte, opts Options) (string, error) {
	prepared := dsp.ProcessFile(pcm, dsp.DefaultRate, vad.Defaults())
	if !prepared.Analysis.Speech {
		return "", nil
	}
	pcm = prepared.PCM
	s, err := start(ctx, opts, true)
	if err != nil {
		return "", err
	}
	defer s.Close()
	if len(pcm) > 0 {
		if err := s.Send(pcm); err != nil {
			return "", err
		}
	}
	return s.Finish(ctx)
}

func start(ctx context.Context, opts Options, fileMode bool) (*Stream, error) {
	helper, err := LocateHelper()
	if err != nil {
		return nil, err
	}
	if !ModelsReady() {
		return nil, ErrModelsMissing
	}
	lang := strings.TrimSpace(opts.Language)
	if lang == "" {
		lang = "zh"
	}
	args := []string{
		"--model", ModelPath(),
		"--vad", VadPath(),
		"--lang", lang,
		"--beam", "4",
		"--threads", "4",
	}
	if prompt := strings.TrimSpace(opts.Prompt); prompt != "" {
		args = append(args, "--context", prompt)
	}
	if fileMode {
		args = append(args, "--file")
	}
	cmd := exec.CommandContext(ctx, helper, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	s := &Stream{
		cmd:      cmd,
		stdin:    stdin,
		events:   make(chan string, 32),
		done:     make(chan struct{}),
		fileMode: fileMode,
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("TinyASR 启动失败：%w", err)
	}
	var pipes sync.WaitGroup
	pipes.Add(1)
	go func() {
		defer pipes.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			if line := strings.TrimSpace(sc.Text()); line != "" {
				s.stderr.add(line)
			}
		}
	}()
	go func() {
		defer close(s.events)
		defer close(s.done)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			s.consume(sc.Bytes())
		}
		pipes.Wait()
		waitErr := cmd.Wait()
		s.mu.Lock()
		if waitErr != nil {
			msg := s.stderr.String()
			if msg != "" {
				s.err = fmt.Errorf("TinyASR 识别失败：%s", msg)
			} else {
				s.err = fmt.Errorf("TinyASR 识别失败：%w", waitErr)
			}
		}
		if s.err == nil {
			s.final = s.finalTextLocked()
		}
		s.mu.Unlock()
	}()
	return s, nil
}

func (s *Stream) consume(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		s.mu.Lock()
		if s.err == nil {
			s.err = fmt.Errorf("TinyASR 输出解析失败：%w", err)
		}
		s.mu.Unlock()
		return
	}
	if len(raw) == 0 {
		return
	}
	var head map[string]json.RawMessage
	if json.Unmarshal(raw[0], &head) == nil {
		if _, ok := head["type"]; ok {
			var evs []event
			if err := json.Unmarshal(line, &evs); err != nil {
				return
			}
			s.mu.Lock()
			for _, ev := range evs {
				switch ev.Type {
				case "commit":
					s.committed = append(s.committed, ev.Words...)
				case "replace":
					s.committed = append([]word(nil), ev.Words...)
				case "partial":
					s.partial = append(append([]word(nil), ev.Open...), ev.Tail...)
				}
			}
			s.lastPreview = joinWords(append(append([]word(nil), s.committed...), s.partial...))
			s.emitPreviewLocked(s.lastPreview)
			s.mu.Unlock()
			return
		}
	}
	var words []word
	if err := json.Unmarshal(line, &words); err != nil {
		return
	}
	s.mu.Lock()
	s.fileWords = append(s.fileWords, words...)
	s.lastPreview = joinWords(s.fileWords)
	s.emitPreviewLocked(s.lastPreview)
	s.mu.Unlock()
}

func (s *Stream) emitPreviewLocked(text string) {
	select {
	case s.events <- text:
	default:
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

func joinWords(words []word) string {
	var b strings.Builder
	for i, w := range words {
		if i > 0 && !w.Join {
			b.WriteByte(' ')
		}
		b.WriteString(w.Text)
	}
	return b.String()
}

func (s *Stream) finalTextLocked() string {
	if s.fileMode {
		return strings.TrimSpace(joinWords(s.fileWords))
	}
	if text := strings.TrimSpace(joinWords(s.committed)); text != "" {
		return text
	}
	return strings.TrimSpace(s.lastPreview)
}

func (s *Stream) Events() <-chan string { return s.events }

func (s *Stream) Send(pcm []byte) error {
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}
	if len(pcm) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	finished := s.finished
	s.mu.Unlock()
	if finished {
		return errors.New("tinyasr: stream already finished")
	}
	sent := len(pcm)
	for len(pcm) > 0 {
		n, err := s.stdin.Write(pcm)
		if err != nil {
			return err
		}
		pcm = pcm[n:]
	}
	s.mu.Lock()
	s.bytes += int64(sent)
	s.mu.Unlock()
	return nil
}

func (s *Stream) Finish(ctx context.Context) (string, error) {
	s.finishOnce.Do(func() {
		s.mu.Lock()
		s.finished = true
		limit := 60*time.Second + time.Duration(s.bytes/2)*time.Second/dsp.DefaultRate
		s.mu.Unlock()
		fctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		_ = s.stdin.Close()
		timedOut := false
		select {
		case <-s.done:
		case <-fctx.Done():
			timedOut = true
			if s.cmd.Process != nil {
				_ = s.cmd.Process.Kill()
			}
			<-s.done
		}
		if timedOut {
			s.finishErr = fctx.Err()
			if s.finishErr == nil {
				s.finishErr = context.DeadlineExceeded
			}
			return
		}
		s.mu.Lock()
		text := s.finalTextLocked()
		err := s.err
		s.mu.Unlock()
		if text == "" && err == nil {
			err = errors.New("TinyASR 返回为空")
		}
		s.finishText, s.finishErr = text, err
	})
	return s.finishText, s.finishErr
}

func (s *Stream) Close() {
	s.closeOnce.Do(func() {
		select {
		case <-s.done:
			return
		default:
		}
		_ = s.stdin.Close()
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		<-s.done
	})
}

type tailBuffer struct {
	mu    sync.Mutex
	lines []string
}

func (b *tailBuffer) add(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = append(b.lines, line)
	if len(b.lines) > 6 {
		b.lines = b.lines[len(b.lines)-6:]
	}
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Join(b.lines, " | ")
}
