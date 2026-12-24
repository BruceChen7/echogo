// Package omni supervises Voxt's bundled Qwen3-ASR MLX server and speaks
// its realtime streaming and file transcription protocols.
package omni

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	AppSupportDir   = "EchoGo"
	ModelRepo       = "mlx-community/Qwen3-ASR-1.7B-8bit"
	ModelRevision   = "a8379a2e2f9e313c9292cdf1af4055ab56d50d55"
	defaultIdle     = 10 * time.Minute
	defaultStart    = 180 * time.Second
	defaultStall    = 15 * time.Second
	shutdownGrace   = 5 * time.Second
	terminateGrace  = 3 * time.Second
	runtimeEnvKey   = "VOXTNEW_OMNI_RUNTIME"
	serverBinaryEnv = "ECHOGO_OMNI_SERVER"
)

var (
	ErrRuntimeMissing = errors.New("找不到本地识别运行时：请运行 make runtime 安装到 ~/Library/Application Support/EchoGo/runtime/bin（或配置 asr.serverPath）")
	ErrModelMissing   = errors.New("找不到 Qwen3-ASR 本地模型：请在 Voxt 里下载 Qwen3-ASR 1.7B (8bit)，或配置 asr.modelDir")
)

type Config struct {
	RuntimeDir   string
	ServerPath   string
	ModelDir     string
	ModelsRoot   string
	Language     string
	StartTimeout time.Duration
	IdleTimeout  time.Duration
	Log          func(level, msg string)
}

type endpoint struct {
	host  string
	port  int
	model string
}

func (e endpoint) base() string { return fmt.Sprintf("http://%s:%d", e.host, e.port) }

type Runtime struct {
	cfg     Config
	startMu sync.Mutex
	mu      sync.Mutex
	p       *process
	leases  int
	idle    *time.Timer
	closed  bool
}

func NewRuntime(cfg Config) *Runtime {
	if cfg.StartTimeout <= 0 {
		cfg.StartTimeout = defaultStart
	}
	if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = defaultIdle
	}
	if cfg.Log == nil {
		cfg.Log = func(string, string) {}
	}
	return &Runtime{cfg: cfg}
}

// LocateServer finds the qwen3_asr_server binary: explicit config, env, runtimeDir, or the default app-support runtime.
func LocateServer(cfg Config) (string, error) {
	if p := strings.TrimSpace(cfg.ServerPath); p != "" {
		if isFile(p) {
			return p, nil
		}
		return "", fmt.Errorf("%w（asr.serverPath=%s 不存在）", ErrRuntimeMissing, p)
	}
	if p := strings.TrimSpace(os.Getenv(serverBinaryEnv)); p != "" && isFile(p) {
		return p, nil
	}
	if dir := strings.TrimSpace(os.Getenv(runtimeEnvKey)); dir != "" {
		if isFile(dir) {
			return dir, nil
		}
		if p := filepath.Join(dir, "bin", "qwen3_asr_server"); isFile(p) {
			return p, nil
		}
	}
	dir := strings.TrimSpace(cfg.RuntimeDir)
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", ErrRuntimeMissing
		}
		dir = filepath.Join(home, "Library", "Application Support", AppSupportDir, "runtime")
	}
	p := filepath.Join(dir, "bin", "qwen3_asr_server")
	if isFile(p) {
		return p, nil
	}
	// A runtime directory pointed at directly.
	if p := filepath.Join(dir, "qwen3_asr_server"); isFile(p) {
		return p, nil
	}
	return "", ErrRuntimeMissing
}

// LocateModel finds the Qwen3-ASR model snapshot directory.
func LocateModel(cfg Config) (string, error) {
	if d := strings.TrimSpace(cfg.ModelDir); d != "" {
		if isDir(d) {
			return d, nil
		}
		return "", fmt.Errorf("%w（asr.modelDir=%s 不存在）", ErrModelMissing, d)
	}
	var roots []string
	if cfg.ModelsRoot != "" {
		roots = []string{cfg.ModelsRoot}
	} else if home, err := os.UserHomeDir(); err == nil {
		roots = []string{
			filepath.Join(home, "Library", "Application Support", AppSupportDir, "models"),
			filepath.Join(home, "Library", "Application Support", "SGLang Omni", "models"),
		}
	}
	for _, root := range roots {
		base := filepath.Join(root, "models--"+strings.ReplaceAll(ModelRepo, "/", "--"), "snapshots")
		pinned := filepath.Join(base, ModelRevision)
		if isDir(pinned) {
			return pinned, nil
		}
		if entries, err := os.ReadDir(base); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					return filepath.Join(base, e.Name()), nil
				}
			}
		}
	}
	return "", ErrModelMissing
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

type readyEvent struct {
	Event  string `json:"event"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Model  string `json:"model_name"`
	PID    int    `json:"server_pid"`
	Reason string `json:"reason"`
}

type process struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	ep      endpoint
	exited  chan struct{}
	exitErr error
	tail    *tailBuf

	halting atomic.Bool
	once    sync.Once
}

type tailBuf struct {
	mu    sync.Mutex
	lines []string
}

func (t *tailBuf) add(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, line)
	if len(t.lines) > 6 {
		t.lines = t.lines[len(t.lines)-6:]
	}
}

func (t *tailBuf) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.lines) == 0 {
		return "(无输出)"
	}
	return strings.Join(t.lines, " | ")
}

func serverEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "DYLD_") || strings.HasPrefix(kv, "__XPC_DYLD_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func (r *Runtime) spawn() (*process, error) {
	bin, err := LocateServer(r.cfg)
	if err != nil {
		return nil, err
	}
	dir, err := LocateModel(r.cfg)
	if err != nil {
		return nil, err
	}
	args := []string{
		"--supervised", "--host", "127.0.0.1", "--port", "0",
		"--model-directory", dir,
		"--startup-timeout-s", fmt.Sprintf("%.0f", r.cfg.StartTimeout.Seconds()),
		"--model-kind", "qwen3_asr",
		"--first-decode-ms", "100",
		"--decode-interval-ms", "1000",
		"--max-segment-seconds", "30",
		"--cache-limit-mb", "512",
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = serverEnv(os.Environ())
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
	if err := cmd.Start(); err != nil {
		return nil, &StartError{Msg: "本地识别服务启动失败", Err: err}
	}
	p := &process{cmd: cmd, stdin: stdin, exited: make(chan struct{}), tail: &tailBuf{}}
	ready := make(chan readyEvent, 1)
	var pipes sync.WaitGroup
	pipes.Add(2)
	go func() {
		defer pipes.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		first := true
		for sc.Scan() {
			if !first {
				continue
			}
			var ev readyEvent
			if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Event == "" {
				continue
			}
			first = false
			ready <- ev
		}
		close(ready)
	}()
	go func() {
		defer pipes.Done()
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if line := strings.TrimSpace(sc.Text()); line != "" {
				p.tail.add(line)
				r.cfg.Log("warning", "omni: "+line)
			}
		}
	}()
	go func() {
		pipes.Wait()
		p.exitErr = cmd.Wait()
		close(p.exited)
	}()

	timer := time.NewTimer(r.cfg.StartTimeout)
	defer timer.Stop()
	select {
	case ev, ok := <-ready:
		switch {
		case !ok:
			<-p.exited
			return nil, &StartError{Msg: "本地识别服务未就绪就退出了：" + p.tail.String(), Err: p.exitErr}
		case ev.Event == "ready" && ev.Port > 0:
			host := ev.Host
			if host == "" {
				host = "127.0.0.1"
			}
			p.ep = endpoint{host: host, port: ev.Port, model: ev.Model}
			r.cfg.Log("info", fmt.Sprintf("omni ready on %s:%d (%s)", host, ev.Port, ev.Model))
			return p, nil
		case ev.Event == "failed":
			p.kill()
			return nil, &StartError{Msg: "本地识别服务启动失败：" + ev.Reason}
		default:
			p.kill()
			return nil, &StartError{Msg: "本地识别服务返回了意外事件：" + ev.Event}
		}
	case <-timer.C:
		p.kill()
		return nil, &StartError{Msg: fmt.Sprintf("本地识别服务 %s 内未就绪", r.cfg.StartTimeout)}
	}
}

type StartError struct {
	Msg string
	Err error
}

func (e *StartError) Error() string {
	if e.Err != nil && e.Msg == "" {
		return e.Err.Error()
	}
	return e.Msg
}
func (e *StartError) Unwrap() error { return e.Err }

func (p *process) alive() bool {
	select {
	case <-p.exited:
		return false
	default:
		return true
	}
}

func (p *process) wait(d time.Duration) bool {
	select {
	case <-p.exited:
		return true
	case <-time.After(d):
		return false
	}
}

func (p *process) stop() {
	p.halting.Store(true)
	p.once.Do(func() {
		_, _ = io.WriteString(p.stdin, "{\"command\": \"shutdown\"}\n")
		_ = p.stdin.Close()
	})
	if p.wait(shutdownGrace) {
		return
	}
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Signal(os.Interrupt)
	}
	if p.wait(terminateGrace) {
		return
	}
	p.kill()
	<-p.exited
}

func (p *process) kill() {
	p.halting.Store(true)
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

// Acquire returns the ready server's endpoint and a release func; the first lease starts the server.
func (r *Runtime) Acquire(ctx context.Context) (endpoint, func(), error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return endpoint{}, nil, errors.New("omni: runtime closed")
	}
	if r.idle != nil {
		r.idle.Stop()
		r.idle = nil
	}
	r.mu.Unlock()

	// Serialize starts, then count the lease under the lock.
	r.startMu.Lock()
	r.mu.Lock()
	if r.p != nil && r.p.alive() {
		r.leases++
		ep := r.p.ep
		r.mu.Unlock()
		r.startMu.Unlock()
		return ep, r.releaseFn(), nil
	}
	old := r.p
	r.p = nil
	r.mu.Unlock()
	if old != nil {
		old.stop()
	}
	select {
	case <-ctx.Done():
		r.startMu.Unlock()
		return endpoint{}, nil, ctx.Err()
	default:
	}
	p, err := r.spawn()
	if err != nil {
		r.startMu.Unlock()
		return endpoint{}, nil, err
	}
	r.mu.Lock()
	r.p = p
	r.leases++
	ep := p.ep
	r.mu.Unlock()
	r.startMu.Unlock()
	return ep, r.releaseFn(), nil
}

func (r *Runtime) releaseFn() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			r.leases = max(r.leases-1, 0)
			if r.leases == 0 && !r.closed {
				r.armIdleLocked()
			}
			r.mu.Unlock()
		})
	}
}

func (r *Runtime) armIdleLocked() {
	if r.idle != nil {
		r.idle.Stop()
	}
	if r.cfg.IdleTimeout < 0 {
		return
	}
	r.idle = time.AfterFunc(r.cfg.IdleTimeout, func() {
		r.mu.Lock()
		if r.leases > 0 {
			r.mu.Unlock()
			return
		}
		p := r.p
		r.p = nil
		r.idle = nil
		r.mu.Unlock()
		if p != nil {
			r.cfg.Log("info", "omni: idle timeout, stopping server")
			p.stop()
		}
	})
}

// ProcessExited reports whether the current server process died unexpectedly (so the next Acquire restarts it).
func (r *Runtime) ProcessExited() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.p != nil && !r.p.alive()
}

func (r *Runtime) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	if r.idle != nil {
		r.idle.Stop()
		r.idle = nil
	}
	p := r.p
	r.p = nil
	r.mu.Unlock()
	if p != nil {
		p.stop()
	}
}
