package deepseek

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	DeepSeekChatURL     = "https://chat.deepseek.com"
	DefaultCDPPort      = 9222
	DefaultLoginTimeout = 180 * time.Second
	chromePathEnv       = "NOTE_AI_CHROME_PATH"
	websocketGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	userTokenExpression = `(function(){try{var raw=localStorage.getItem("userToken");` +
		`if(!raw){return "";}var parsed=JSON.parse(raw);` +
		`if(parsed&&typeof parsed==="object"&&typeof parsed.value==="string"){return parsed.value;}` +
		`if(typeof raw==="string"&&raw.trim().length>0){return raw;}return "";}catch(e){return "";}})()`
)

type ChromeLaunchError struct {
	Message string
}

func (e *ChromeLaunchError) Error() string { return e.Message }

func chromeError(format string, args ...any) error {
	return &ChromeLaunchError{Message: fmt.Sprintf(format, args...)}
}

func findChromeExecutable() (string, error) {
	if override := strings.TrimSpace(os.Getenv(chromePathEnv)); override != "" {
		if _, err := os.Stat(override); err == nil {
			return override, nil
		}
	}

	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	case "windows":
		home, _ := os.UserHomeDir()
		candidates = []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			filepath.Join(home, "AppData", "Local", "Google", "Chrome", "Application", "chrome.exe"),
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
			filepath.Join(home, "AppData", "Local", "Chromium", "Application", "chrome.exe"),
		}
	default:
		candidates = []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
			"/usr/bin/microsoft-edge",
		}
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	for _, name := range []string{"google-chrome", "chromium", "chrome", "msedge"} {
		if located, err := exec.LookPath(name); err == nil {
			return located, nil
		}
	}
	return "", chromeError("未找到 Chrome/Chromium。可安装浏览器，或设置环境变量 NOTE_AI_CHROME_PATH 指向可执行文件。")
}

type chromeProcess struct {
	cmd *exec.Cmd
}

// debugPortScanLimit 是端口被占用时向后顺延的最大尝试次数。
const debugPortScanLimit = 20

// resolveDebugPort 从 base 开始查找未被占用的端口，避免复用一个属于其它进程的
// 调试端口导致后续 CDP 探测连到没有登录态的浏览器上。
func resolveDebugPort(base int) (int, error) {
	if base <= 0 {
		base = DefaultCDPPort
	}
	for offset := 0; offset < debugPortScanLimit; offset++ {
		candidate := base + offset
		if isPortAvailable(candidate) {
			return candidate, nil
		}
	}
	return 0, chromeError("调试端口 %d 起连续 %d 个端口均被占用，无法启动浏览器登录。", base, debugPortScanLimit)
}

func isPortAvailable(port int) bool {
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

func launchChrome(port int, userDataDir string, headless bool, openURL string) (*chromeProcess, error) {
	executable, err := findChromeExecutable()
	if err != nil {
		return nil, err
	}
	profileDir := userDataDir
	if profileDir == "" {
		dir, err := os.MkdirTemp("", "note-ai-deepseek-")
		if err != nil {
			return nil, chromeError("无法创建浏览器临时目录: %v", err)
		}
		profileDir = dir
	}
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return nil, chromeError("无法创建浏览器配置目录: %v", err)
	}

	args := []string{
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--disable-blink-features=AutomationControlled",
		"--disable-infobars",
		"--disable-extensions",
		"--disable-background-networking",
	}
	if headless {
		args = append(args, "--headless=new")
	}
	args = append(args, openURL)

	cmd := exec.Command(executable, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	detachProcess(cmd)
	if err := cmd.Start(); err != nil {
		return nil, chromeError("无法启动浏览器: %v", err)
	}
	return &chromeProcess{cmd: cmd}, nil
}

func (p *chromeProcess) terminate() {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	if err := p.cmd.Process.Kill(); err != nil {
		return
	}
	_, _ = p.cmd.Process.Wait()
}

type cdpTarget struct {
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func waitForDebugger(port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	lastError := ""
	for time.Now().Before(deadline) {
		payload, err := httpGetJSON(fmt.Sprintf("http://127.0.0.1:%d/json/version", port), 2*time.Second)
		if err == nil {
			_ = payload
			return nil
		}
		lastError = err.Error()
		time.Sleep(300 * time.Millisecond)
	}
	return chromeError("浏览器调试端口未就绪: %s", lastError)
}

func listTargets(port int) ([]cdpTarget, error) {
	payload, err := httpGetRaw(fmt.Sprintf("http://127.0.0.1:%d/json/list", port), 5*time.Second)
	if err != nil {
		return nil, err
	}
	var targets []cdpTarget
	if err := json.Unmarshal(payload, &targets); err != nil {
		return nil, err
	}
	return targets, nil
}

func findDeepSeekTarget(port int, timeout time.Duration) (cdpTarget, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		targets, err := listTargets(port)
		if err == nil {
			for _, target := range targets {
				if target.Type != "page" {
					continue
				}
				if strings.Contains(target.URL, "deepseek.com") {
					return target, nil
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return cdpTarget{}, chromeError("未在浏览器中找到 DeepSeek 页面，请确认登录窗口已打开 chat.deepseek.com 后重试。")
}

type wsFrame struct {
	fin     bool
	opcode  byte
	payload []byte
}

func encodeClientFrame(payload []byte, opcode byte) []byte {
	header := []byte{0x80 | opcode}
	length := len(payload)
	switch {
	case length < 126:
		header = append(header, 0x80|byte(length))
	case length < 65536:
		header = append(header, 0x80|126, 0, 0)
		binary.BigEndian.PutUint16(header[len(header)-2:], uint16(length))
	default:
		header = append(header, 0x80|127, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint64(header[len(header)-8:], uint64(length))
	}
	mask := make([]byte, 4)
	_, _ = rand.Read(mask)
	header = append(header, mask...)
	masked := make([]byte, length)
	for index, value := range payload {
		masked[index] = value ^ mask[index%4]
	}
	return append(header, masked...)
}

func decodeServerFrame(buffer []byte) (*wsFrame, int, error) {
	if len(buffer) < 2 {
		return nil, 0, nil
	}
	fin := buffer[0]&0x80 != 0
	opcode := buffer[0] & 0x0F
	masked := buffer[1]&0x80 != 0
	length := int(buffer[1] & 0x7F)
	offset := 2
	switch length {
	case 126:
		if len(buffer) < 4 {
			return nil, 0, nil
		}
		length = int(binary.BigEndian.Uint16(buffer[2:4]))
		offset = 4
	case 127:
		if len(buffer) < 10 {
			return nil, 0, nil
		}
		length = int(binary.BigEndian.Uint64(buffer[2:10]))
		offset = 10
	}
	var maskKey []byte
	if masked {
		if len(buffer) < offset+4 {
			return nil, 0, nil
		}
		maskKey = buffer[offset : offset+4]
		offset += 4
	}
	if len(buffer) < offset+length {
		return nil, 0, nil
	}
	payload := make([]byte, length)
	copy(payload, buffer[offset:offset+length])
	if masked {
		for index := range payload {
			payload[index] ^= maskKey[index%4]
		}
	}
	return &wsFrame{fin: fin, opcode: opcode, payload: payload}, offset + length, nil
}

type cdpWebSocket struct {
	conn   net.Conn
	reader *bufio.Reader
	buffer []byte
	nextID int64
}

func dialCDP(websocketURL string, timeout time.Duration) (*cdpWebSocket, error) {
	parsed, err := url.Parse(websocketURL)
	if err != nil {
		return nil, chromeError("无效的调试地址: %v", err)
	}
	host := parsed.Hostname()
	if host == "" {
		host = "127.0.0.1"
	}
	port := parsed.Port()
	if port == "" {
		port = "80"
	}
	path := parsed.Path
	if path == "" {
		path = "/"
	}
	if parsed.RawQuery != "" {
		path += "?" + parsed.RawQuery
	}

	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), timeout)
	if err != nil {
		return nil, chromeError("无法连接浏览器调试端口: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))

	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	key := base64.StdEncoding.EncodeToString(keyBytes)
	request := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s:%s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
			"Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path, host, port, key,
	)
	if _, err := conn.Write([]byte(request)); err != nil {
		conn.Close()
		return nil, chromeError("WebSocket 握手失败：%v", err)
	}

	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, chromeError("WebSocket 握手失败：连接被关闭")
	}
	if !strings.Contains(statusLine, "101") {
		conn.Close()
		return nil, chromeError("WebSocket 握手失败: %s", strings.TrimSpace(statusLine))
	}
	var headers []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, chromeError("WebSocket 握手失败：响应头不完整")
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		headers = append(headers, line)
	}

	digest := sha1.Sum([]byte(key + websocketGUID))
	expected := base64.StdEncoding.EncodeToString(digest[:])
	verified := false
	for _, line := range headers {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(parts[0]), "Sec-WebSocket-Accept") {
			if strings.TrimSpace(parts[1]) == expected {
				verified = true
			}
		}
	}
	if !verified {
		conn.Close()
		return nil, chromeError("WebSocket 握手校验失败")
	}

	_ = conn.SetDeadline(time.Time{})
	return &cdpWebSocket{conn: conn, reader: reader}, nil
}

func (c *cdpWebSocket) send(payload []byte, opcode byte) error {
	_, err := c.conn.Write(encodeClientFrame(payload, opcode))
	return err
}

func (c *cdpWebSocket) recvFrame(deadline time.Time) (*wsFrame, error) {
	for {
		if frame, consumed, err := decodeServerFrame(c.buffer); err != nil {
			return nil, err
		} else if frame != nil {
			c.buffer = c.buffer[consumed:]
			switch frame.opcode {
			case 0x9:
				if err := c.send(frame.payload, 0xA); err != nil {
					return nil, chromeError("CDP 连接已断开")
				}
				continue
			case 0x8:
				return nil, chromeError("CDP 连接已被浏览器关闭")
			case 0x1, 0x2:
				return frame, nil
			default:
				continue
			}
		}

		if time.Now().After(deadline) {
			return nil, chromeError("等待浏览器响应超时")
		}
		_ = c.conn.SetReadDeadline(deadline)
		chunk := make([]byte, 65536)
		read, err := c.reader.Read(chunk)
		if err != nil {
			return nil, chromeError("CDP 连接已断开")
		}
		c.buffer = append(c.buffer, chunk[:read]...)
	}
}

func (c *cdpWebSocket) request(method string, params map[string]any, timeout time.Duration) (map[string]any, error) {
	c.nextID++
	requestID := c.nextID
	message := map[string]any{"id": requestID, "method": method}
	if params == nil {
		params = map[string]any{}
	}
	message["params"] = params
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, err
	}
	if err := c.send(payload, 0x1); err != nil {
		return nil, chromeError("CDP 发送失败: %v", err)
	}

	deadline := time.Now().Add(timeout)
	for {
		frame, err := c.recvFrame(deadline)
		if err != nil {
			return nil, err
		}
		var decoded map[string]any
		if err := json.Unmarshal(frame.payload, &decoded); err != nil {
			continue
		}
		id, ok := asInt(decoded["id"])
		if !ok || id != requestID {
			continue
		}
		if messageErr, ok := decoded["error"]; ok {
			return nil, chromeError("CDP 调用失败: %v", messageErr)
		}
		result, _ := decoded["result"].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}
		return result, nil
	}
}

func (c *cdpWebSocket) evaluate(expression string) (any, error) {
	result, err := c.request("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	inner, _ := result["result"].(map[string]any)
	if inner == nil {
		return nil, nil
	}
	return inner["value"], nil
}

func (c *cdpWebSocket) cookies() ([]map[string]any, error) {
	_, _ = c.request("Network.enable", map[string]any{}, 20*time.Second)
	result, err := c.request("Network.getAllCookies", map[string]any{}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	raw, _ := result["cookies"].([]any)
	cookies := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if entry, ok := item.(map[string]any); ok {
			cookies = append(cookies, entry)
		}
	}
	return cookies, nil
}

func (c *cdpWebSocket) close() {
	_ = c.send(nil, 0x8)
	_ = c.conn.Close()
}

func parseUserToken(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	var decoded any
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		return text
	}
	if mapping, ok := decoded.(map[string]any); ok {
		if value, ok := mapping["value"].(string); ok {
			return value
		}
		return ""
	}
	return text
}

func buildCookieHeader(cookies []map[string]any, domain string) string {
	var pairs []string
	seen := map[string]bool{}
	for _, cookie := range cookies {
		name := asText(cookie["name"])
		value, _ := cookie["value"].(string)
		cookieDomain := strings.TrimPrefix(asText(cookie["domain"]), ".")
		if name == "" || seen[name] {
			continue
		}
		if !strings.Contains(cookieDomain, domain) {
			continue
		}
		seen[name] = true
		pairs = append(pairs, name+"="+value)
	}
	return strings.Join(pairs, "; ")
}

type BrowserLoginResult struct {
	Credentials Credentials
	ProfileDir  string
	Port        int
}

func ExtractCredentialsFromBrowser(port int, timeout time.Duration, userDataDir string, headless bool, pollInterval time.Duration, onPortResolved ...func(int)) (*BrowserLoginResult, error) {
	if port <= 0 {
		port = DefaultCDPPort
	}
	if timeout <= 0 {
		timeout = DefaultLoginTimeout
	}
	if pollInterval <= 0 {
		pollInterval = 1500 * time.Millisecond
	}

	resolvedPort, err := resolveDebugPort(port)
	if err != nil {
		return nil, err
	}
	for _, notify := range onPortResolved {
		if notify != nil {
			notify(resolvedPort)
		}
	}

	process, err := launchChrome(resolvedPort, userDataDir, headless, DeepSeekChatURL)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !headless {
			process.terminate()
		}
	}()

	if err := waitForDebugger(resolvedPort, 20*time.Second); err != nil {
		return nil, err
	}
	target, err := findDeepSeekTarget(resolvedPort, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if target.WebSocketDebuggerURL == "" {
		return nil, chromeError("浏览器页面未暴露调试地址，请重试。")
	}

	wsTimeout := pollInterval * 2
	if wsTimeout < 10*time.Second {
		wsTimeout = 10 * time.Second
	}
	socket, err := dialCDP(target.WebSocketDebuggerURL, wsTimeout)
	if err != nil {
		return nil, err
	}
	defer socket.close()

	deadline := time.Now().Add(timeout)
	token := ""
	userAgent := ""
	for time.Now().Before(deadline) {
		rawToken, err := socket.evaluate(userTokenExpression)
		if err == nil {
			token = parseUserToken(asText(rawToken))
		}
		if token != "" {
			if value, err := socket.evaluate("navigator.userAgent"); err == nil {
				userAgent = asText(value)
			}
			break
		}
		time.Sleep(pollInterval)
	}
	if token == "" {
		return nil, chromeError("等待登录超时，未在浏览器中检测到 DeepSeek 登录状态。")
	}

	cookies, err := socket.cookies()
	if err != nil {
		return nil, err
	}
	cookieHeader := buildCookieHeader(cookies, "deepseek.com")
	if cookieHeader == "" {
		return nil, chromeError("未能读取 DeepSeek Cookie，请确认已登录 chat.deepseek.com。")
	}

	return &BrowserLoginResult{
		Credentials: Credentials{
			Cookie:    cookieHeader,
			Bearer:    token,
			UserAgent: userAgent,
		},
		ProfileDir: userDataDir,
		Port:       resolvedPort,
	}, nil
}
