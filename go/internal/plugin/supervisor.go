package plugin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	socketFileName = "runtime.sock"
	// macOS 的 sockaddr_un.sun_path 为 104 字节且含结尾 NUL，可用长度只有 103，
	// 超限时 bind 会直接返回 invalid argument。
	maxUnixSocketPathLen = 103
)

const (
	healthTimeout    = 10 * time.Second
	healthPollPeriod = 200 * time.Millisecond
	shutdownGrace    = 5 * time.Second
	restartBackoff   = time.Second
	maxRestartDelay  = 30 * time.Second
	maxRestartFails  = 5
	logTailBytes     = 400
)

var (
	ErrPluginDisabled = errors.New("plugin is disabled")
	ErrPluginNotReady = errors.New("plugin runtime is not ready")
	ErrLicenseInvalid = errors.New("plugin license is invalid")
)

// Sidecar 描述一个正在运行的插件侧车进程。
type Sidecar struct {
	ID         string
	Token      string
	Transport  string
	BaseURL    string
	SocketPath string
	cmd        *exec.Cmd
	logBuf     *logRing
}

// Log 返回最近的启动输出，便于把启动失败原因反馈到前端。
func (r *Sidecar) Log() string {
	if r.logBuf == nil {
		return ""
	}
	return r.logBuf.String()
}

type logRing struct {
	mu      sync.Mutex
	content string
}

func (l *logRing) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.content += string(p)
	if len(l.content) > logTailBytes*4 {
		l.content = l.content[len(l.content)-logTailBytes*4:]
	}
	return len(p), nil
}

func (l *logRing) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.content) <= logTailBytes {
		return l.content
	}
	return l.content[len(l.content)-logTailBytes:]
}

// Supervisor 负责插件的进程生命周期：启动、健康检查、崩溃重启、停用回收。
type Supervisor struct {
	registry    *Registry
	hostVersion string
	bridgeURL   string
	bridgeSock  string
	// dataDir 是宿主数据根目录，用于给插件进程划出沙箱边界。
	dataDir string

	mu       sync.Mutex
	runtimes map[string]*Sidecar
	closing  map[string]chan struct{}
	failures map[string]int
	stopped  bool
}

func NewSupervisor(registry *Registry, hostVersion string) *Supervisor {
	return &Supervisor{
		registry:    registry,
		hostVersion: hostVersion,
		runtimes:    map[string]*Sidecar{},
		closing:     map[string]chan struct{}{},
		failures:    map[string]int{},
	}
}

// SetDataDir 设置宿主数据根目录，插件进程的沙箱据此屏蔽用户数据。
func (s *Supervisor) SetDataDir(dataDir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dataDir = dataDir
}

// SetBridge 设置宿主能力网关的访问方式，插件启动时注入到环境变量。
func (s *Supervisor) SetBridge(baseURL, socketPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bridgeURL = baseURL
	s.bridgeSock = socketPath
}

// Start 启动指定插件。已运行时直接复用。
func (s *Supervisor) Start(ctx context.Context, id, owner string) (*Sidecar, error) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, ErrPluginDisabled
	}
	if existing, ok := s.runtimes[id]; ok {
		s.mu.Unlock()
		return existing, nil
	}
	closing, ok := s.closing[id]
	if ok {
		s.mu.Unlock()
		select {
		case <-closing:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return s.Start(ctx, id, owner)
	}
	s.mu.Unlock()

	installed, err := s.registry.Get(id)
	if err != nil {
		return nil, err
	}
	if !installed.State.Enabled {
		return nil, ErrPluginDisabled
	}
	if err := installed.Manifest.CheckHostVersion(s.hostVersion); err != nil {
		s.registry.MarkError(id, err.Error())
		return nil, err
	}
	if installed.Manifest.Activation.Required && !installed.State.License.Active() {
		return nil, ErrLicenseInvalid
	}

	entry := installed.Manifest.BinaryEntry(runtime.GOOS, runtime.GOARCH)
	binaryPath := filepath.Join(installed.RootDir, filepath.FromSlash(entry))
	if _, err := os.Stat(binaryPath); err != nil {
		s.registry.MarkError(id, "binary missing: "+entry)
		return nil, fmt.Errorf("%w: %s", ErrPluginNotReady, entry)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(binaryPath, 0o755)
	}

	token, err := randomToken()
	if err != nil {
		return nil, err
	}

	transport := installed.Manifest.Runtime.Transport
	socketPath := ""
	listenAddr := ""
	if transport == TransportUnix && runtime.GOOS != "windows" {
		socketPath = unixSocketPath(installed.RootDir, installed.Manifest.ID)
		_ = os.Remove(socketPath)
	} else {
		transport = TransportTCP
		listenAddr, err = freeListenAddr()
		if err != nil {
			return nil, err
		}
	}

	// 注入的 owner 以安装态为准：插件的工作区与数据归属安装它的用户，
	// 不能用调用方的 owner 覆盖，否则多用户场景下会串数据。
	if installed.State.Owner != "" {
		owner = installed.State.Owner
	}

	env := []string{
		"NOTE_AI_PLUGIN_ID=" + installed.Manifest.ID,
		"NOTE_AI_PLUGIN_TOKEN=" + token,
		"NOTE_AI_PLUGIN_DATA_DIR=" + installed.DataDir(),
		"NOTE_AI_PLUGIN_WORKSPACE=" + installed.WorkspaceDir,
		"NOTE_AI_PLUGIN_ROOT=" + installed.RootDir,
		"NOTE_AI_PLUGIN_SOCKET=" + socketPath,
		"NOTE_AI_PLUGIN_LISTEN=" + listenAddr,
		"NOTE_AI_OWNER=" + owner,
		"NOTE_AI_HOST_URL=" + s.bridgeURL,
		"NOTE_AI_HOST_SOCKET=" + s.bridgeSock,
		"NOTE_AI_HOST_VERSION=" + s.hostVersion,
	}

	logBuf := &logRing{}
	argv := []string{binaryPath}
	// macOS 上用 sandbox-exec 把插件进程限制在工作区内；
	// 其他平台没有等价的系统级手段，退回仅靠网关鉴权与路径校验。
	s.mu.Lock()
	dataDir := s.dataDir
	s.mu.Unlock()
	if spec, ok := buildSandboxCommand(sandboxSpec{
		PluginID:     installed.Manifest.ID,
		RootDir:      installed.RootDir,
		WorkspaceDir: installed.WorkspaceDir,
		DataDir:      dataDir,
		SocketPath:   socketPath,
	}, binaryPath, nil); ok {
		argv = spec
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = installed.RootDir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = logBuf
	cmd.Stderr = logBuf
	cmd.SysProcAttr = processGroupAttr()
	if err := cmd.Start(); err != nil {
		s.registry.MarkError(id, "start failed: "+err.Error())
		return nil, fmt.Errorf("start plugin process: %w", err)
	}

	rt := &Sidecar{
		ID:         installed.Manifest.ID,
		Token:      token,
		Transport:  transport,
		SocketPath: socketPath,
		cmd:        cmd,
		logBuf:     logBuf,
	}
	if socketPath != "" {
		rt.BaseURL = "http://unix"
	} else {
		rt.BaseURL = "http://" + listenAddr
	}

	if err := s.waitHealthy(rt, installed.Manifest.Runtime.HealthPath); err != nil {
		s.terminate(rt)
		s.registry.MarkError(id, err.Error())
		return nil, err
	}
	// 启动成功后清除历史失败记录，避免旧错误长期挂在插件卡片上误导用户。
	if installed.State.LastError != "" {
		s.registry.MarkError(id, "")
	}

	s.mu.Lock()
	s.runtimes[id] = rt
	s.failures[id] = 0
	s.mu.Unlock()

	go s.watch(rt, owner)
	return rt, nil
}

func (s *Supervisor) waitHealthy(rt *Sidecar, healthPath string) error {
	if healthPath == "" {
		healthPath = "/healthz"
	}
	deadline := time.Now().Add(healthTimeout)
	client := rt.HTTPClient(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-s.processExitSignal(rt):
			return fmt.Errorf("plugin exited during startup: %s", rt.Log())
		default:
		}
		request, err := http.NewRequest(http.MethodGet, rt.url(healthPath), nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err == nil {
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(healthPollPeriod)
	}
	return fmt.Errorf("plugin did not become healthy in %s: %s", healthTimeout, rt.Log())
}

// processExitSignal 返回一个在进程退出后关闭的通道；这里用轮询实现，
// 避免为每个插件额外开 goroutine 阻塞 Wait。
func (s *Supervisor) processExitSignal(rt *Sidecar) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if rt.cmd.Process == nil {
			return
		}
		for {
			if !processAlive(rt.cmd.Process) {
				return
			}
			time.Sleep(healthPollPeriod)
		}
	}()
	return done
}

func (s *Supervisor) watch(rt *Sidecar, owner string) {
	err := rt.cmd.Wait()

	s.mu.Lock()
	if current, ok := s.runtimes[rt.ID]; !ok || current != rt {
		s.mu.Unlock()
		return
	}
	delete(s.runtimes, rt.ID)
	if s.stopped {
		s.mu.Unlock()
		return
	}
	failures := s.failures[rt.ID] + 1
	s.failures[rt.ID] = failures
	if failures >= maxRestartFails {
		s.mu.Unlock()
		message := "plugin crashed repeatedly"
		if err != nil {
			message = "plugin crashed repeatedly: " + err.Error()
		}
		s.registry.MarkError(rt.ID, message)
		if updated, updateErr := s.registry.SetEnabled(rt.ID, false); updateErr == nil {
			_ = updated
		}
		return
	}
	s.mu.Unlock()

	delay := restartBackoff
	for i := 1; i < failures; i++ {
		delay *= 2
		if delay >= maxRestartDelay {
			delay = maxRestartDelay
			break
		}
	}
	time.Sleep(delay)

	if _, err := s.Start(context.Background(), rt.ID, owner); err != nil {
		s.registry.MarkError(rt.ID, "restart failed: "+err.Error())
	}
}

// Stop 停止插件进程，等待其退出并清理 Socket。
func (s *Supervisor) Stop(id string) {
	s.mu.Lock()
	rt, ok := s.runtimes[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	delete(s.runtimes, id)
	done := make(chan struct{})
	s.closing[id] = done
	s.mu.Unlock()

	s.terminate(rt)

	s.mu.Lock()
	delete(s.closing, id)
	s.mu.Unlock()
	close(done)
}

func (s *Supervisor) terminate(rt *Sidecar) {
	if rt.cmd == nil || rt.cmd.Process == nil {
		return
	}
	_ = rt.cmd.Process.Signal(syscall.SIGTERM)
	deadline := time.Now().Add(shutdownGrace)
	for time.Now().Before(deadline) {
		if !processAlive(rt.cmd.Process) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if processAlive(rt.cmd.Process) {
		_ = rt.cmd.Process.Kill()
	}
	if rt.SocketPath != "" {
		_ = os.Remove(rt.SocketPath)
	}
}

func (s *Supervisor) Shutdown() {
	s.mu.Lock()
	s.stopped = true
	ids := make([]string, 0, len(s.runtimes))
	for id := range s.runtimes {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.Stop(id)
	}
}

// Get 返回正在运行的插件运行时。
func (s *Supervisor) Get(id string) (*Sidecar, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rt, ok := s.runtimes[id]
	return rt, ok
}

func (s *Supervisor) Running() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.runtimes))
	for id := range s.runtimes {
		out = append(out, id)
	}
	return out
}

// HTTPClient 返回一个能访问插件侧车的 HTTP 客户端。
// Unix Socket 模式下通过自定义 DialContext 转发。
func (r *Sidecar) HTTPClient(timeout time.Duration) *http.Client {
	client := &http.Client{Timeout: timeout}
	if r.SocketPath != "" {
		client.Transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, "unix", r.SocketPath)
			},
			MaxIdleConns:    8,
			IdleConnTimeout: 60 * time.Second,
		}
	}
	return client
}

func (r *Sidecar) url(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return r.BaseURL + path
}

// Call 代理一次请求到插件，自动注入鉴权头与用户上下文。
func (r *Sidecar) Call(ctx context.Context, method, path string, owner string, body io.Reader, contentType string, timeout time.Duration) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, r.url(path), body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	request.Header.Set("X-Plugin-Token", r.Token)
	request.Header.Set("X-Plugin-Id", r.ID)
	if owner != "" {
		request.Header.Set("X-Note-AI-Owner", owner)
	}
	return r.HTTPClient(timeout).Do(request)
}

func randomToken() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// unixSocketPath 返回侧车监听的 Unix Socket 路径。
// sun_path 长度上限很短（macOS 103 字节），而数据目录可能很深，
// 因此按「插件目录 → 目录内哈希短名 → 系统临时目录」三级回落。
func unixSocketPath(rootDir, pluginID string) string {
	sum := sha256.Sum256([]byte(pluginID))
	short := hex.EncodeToString(sum[:8])
	candidates := []string{
		filepath.Join(rootDir, socketFileName),
		filepath.Join(rootDir, "rt-"+short+".sock"),
		filepath.Join(os.TempDir(), "note-ai-"+short+".sock"),
	}
	for _, candidate := range candidates {
		if len(candidate) <= maxUnixSocketPathLen {
			return candidate
		}
	}
	// 极端情况下临时目录路径也可能超长，退回绝对最短的可用路径。
	return filepath.Join("/tmp", short+".sock")
}

func freeListenAddr() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		return "", err
	}
	return addr, nil
}

func processAlive(process *os.Process) bool {
	if process == nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return process.Signal(syscall.Signal(0)) == nil
}

func decodeJSON(raw io.Reader, target any) error {
	decoder := json.NewDecoder(raw)
	return decoder.Decode(target)
}
