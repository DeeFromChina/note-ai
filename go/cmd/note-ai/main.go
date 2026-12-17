package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"noteai/internal/config"
	"noteai/internal/dataformat"
	"noteai/internal/deepseek"
	"noteai/internal/migrate"
	"noteai/internal/store"
	"noteai/internal/version"
	"noteai/internal/web"
)

const (
	portScanAttempts  = 20
	daemonStartWindow = 10 * time.Second
)

func main() {
	host := flag.String("host", "127.0.0.1", "listen host")
	port := flag.Int("port", 8000, "listen port (0 picks a free port)")
	openBrowser := flag.Bool("open", true, "open the browser after start")
	dataDir := flag.String("data", "", "override data directory")
	daemon := flag.Bool("daemon", false, "run as the background service spawned by the app launcher")
	dev := flag.Bool("dev", false, "serve front-end assets from disk so edits take effect on refresh")
	flag.Parse()

	if *dev {
		webRoot, err := resolveWebDir()
		if err != nil {
			log.Fatalf("dev mode: %v", err)
		}
		web.SetDevRoot(webRoot)
		fmt.Printf("dev mode: serving front-end assets from %s\n", webRoot)
	}

	projectRoot, bundled := resolveRootDir()
	if bundled {
		loadBundleEnv()
	}

	settings := config.FromEnv(projectRoot)
	if *dataDir != "" {
		abs, err := filepath.Abs(*dataDir)
		if err != nil {
			log.Fatalf("resolve data dir: %v", err)
		}
		settings.DataDir = abs
	} else if bundled && !filepath.IsAbs(os.Getenv("NOTE_AI_DATA_DIR")) {
		settings.DataDir = defaultDataDir()
	}

	if bundled || *daemon {
		redirectLog(settings.DataDir)
	}

	// 并发双击图标时会有多个启动器同时拉起服务，用文件锁保证只有一个真正常驻，
	// 否则后到的进程会因端口被占而顺延，最终出现两个实例。
	if *daemon {
		release, ok := acquireDaemonLock(settings.DataDir)
		if !ok {
			log.Println("another note-ai instance is starting, exiting")
			return
		}
		defer release()
	}

	// macOS 代理模式（LSUIElement）下双击图标，LaunchServices 只会给已运行进程发 reopen 事件，
	// 纯 Go 进程没有 NSApplication 事件循环，收不到该事件，表现为「点了没反应」。
	// 因此 .app 主入口只做启动器：探测已有服务 → 拉后台服务 → 打开浏览器 → 立即退出。
	// 进程退出后下一次点击就是一次全新的启动，不再依赖 reopen 事件。
	if bundled && runtime.GOOS == "darwin" && !*daemon {
		runLauncher(*host, *port, settings.DataDir)
		return
	}

	// 非 .app 场景（命令行直接运行）保留原有复用逻辑，避免开发时重复起进程。
	if *openBrowser && !*daemon {
		if existing, ok := findRunningInstance(*host, *port); ok {
			message := fmt.Sprintf("note-ai already running at %s, opening browser", existing)
			fmt.Println(message)
			if bundled {
				log.Println(message)
			}
			openInBrowser(existing)
			return
		}
	}

	if err := ensureDataFormat(settings.DataDir); err != nil {
		log.Fatalf("%v", err)
	}

	// 旧版单用户 owner("local") 数据迁移到当前账号 owner，幂等，升级后历史会话/主题无感可见。
	if err := migrateLegacyOwner(settings.DataDir); err != nil {
		log.Fatalf("迁移旧版 owner 数据失败: %v", err)
	}

	server, err := web.NewServer(settings)
	if err != nil {
		log.Fatalf("init server: %v", err)
	}

	listener, actualPort, err := listen(*host, *port)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}

	url := fmt.Sprintf("http://%s:%d", *host, actualPort)
	server.SetPluginHostURL(url)
	httpServer := &http.Server{Handler: server.Handler()}

	go func() {
		message := fmt.Sprintf("note-ai v%s listening on %s (data: %s)", version.Current(), url, settings.DataDir)
		fmt.Println(message)
		if bundled {
			log.Println(message)
		}
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	}()

	server.StartPlugins(server.DefaultOwner())

	// 启动后后台补测 identity 为空的账号身份，失败静默，下次启动再试。
	go server.BackfillIdentities()

	if *openBrowser && !*daemon {
		go openInBrowser(url)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
	server.ShutdownPlugins()
	fmt.Println("note-ai stopped")
}

func ensureDataFormat(dataDir string) error {
	marker, ok := dataformat.Read(dataDir)
	if ok && marker.Schema >= dataformat.CurrentSchema {
		return nil
	}

	// schema 1（v0.2.0 及更早）或未写标记但存在旧会话文件时，自动迁移；失败回退到手动提示。
	if (ok && marker.Schema <= dataformat.LegacySchema) || (!ok && dataformat.HasLegacySessions(dataDir)) {
		return migrateAutomatically(dataDir)
	}

	if ok {
		return fmt.Errorf(
			"数据目录 %s 的格式版本为 %s，低于当前程序支持的 schema %d，请使用对应的迁移工具处理后启动。",
			dataDir, dataformat.Describe(marker.Schema), dataformat.CurrentSchema,
		)
	}

	if err := dataformat.Write(dataDir, dataformat.Marker{
		Schema:    dataformat.CurrentSchema,
		WrittenBy: "note-ai " + version.Current(),
	}); err != nil {
		return fmt.Errorf("初始化数据格式标记失败: %w", err)
	}
	return nil
}

// migrateAutomatically 在主程序启动阶段自动完成 schema 1 → 2 迁移。
// 迁移工具采用「先转换校验、全部通过后归档、失败不删原始文件」的流程，无静默损坏风险；
// 失败时返回手动迁移指引，原始数据保持不动。
func migrateAutomatically(dataDir string) error {
	result, err := migrate.Run(dataDir, migrate.Options{})
	if err != nil {
		return fmt.Errorf(
			"自动迁移旧版数据失败：%v\n"+
				"原始文件保持未改动，请关闭程序后手动执行：%s %s -data %q",
			err, dataformat.LegacyToolName, dataformat.LegacyToolVersion, dataDir,
		)
	}
	log.Printf("已自动迁移旧版数据：%d 个会话、%d 个主题文档", result.SessionsMigrated, result.TopicsMigrated)
	return nil
}

// migrateLegacyOwner 计算当前 owner（identity 优先，其次 fingerprint）并迁移旧版 local 数据。
// 与 migrate 工具的 resolveOwner 规则一致，保持升级后数据归属口径统一。
// 随后对每个已探测到 identity 的账号，把旧指纹目录的数据归并到身份目录，
// 避免账号身份从 fingerprint 升级为 identity 后历史会话因归属目录变化而"消失"。
func migrateLegacyOwner(dataDir string) error {
	credentials := deepseek.NewCredentialStore(dataDir)
	owner := credentials.ActiveIdentity()
	if owner == "" {
		owner = credentials.ActiveKey()
	}
	if err := store.MigrateLegacyOwner(dataDir, owner); err != nil {
		return err
	}
	for fingerprint, identity := range credentials.AccountIdentities() {
		if identity == "" || identity == fingerprint {
			continue
		}
		if err := store.MigrateOwnerAlias(dataDir, fingerprint, identity); err != nil {
			return err
		}
	}
	return nil
}

func redirectLog(dataDir string) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(filepath.Join(dataDir, "note-ai.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(file)
}

func resolveRootDir() (string, bool) {
	if root, ok := bundleRoot(); ok {
		return root, true
	}
	workDir, err := os.Getwd()
	if err != nil {
		return ".", false
	}
	return workDir, false
}

// resolveWebDir 定位包含 index.html 与 assets/ 的前端目录，供 -dev 调试模式使用。
// 从任意子目录启动（如 go/）时，向上查找直到命中，避免必须记住工作目录。
func resolveWebDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "internal", "web")
		if isWebDir(candidate) {
			return candidate, nil
		}
		if isWebDir(dir) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("未找到 index.html 所在目录，请在项目根目录或 go/ 下启动")
		}
		dir = parent
	}
}

func isWebDir(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		return false
	}
	if info, err := os.Stat(filepath.Join(dir, "assets")); err != nil || !info.IsDir() {
		return false
	}
	return true
}

func loadBundleEnv() {
	for _, path := range bundleEnvPaths() {
		if _, err := os.Stat(path); err == nil {
			config.LoadDotEnv(path)
			return
		}
	}
}

func bundleEnvPaths() []string {
	executable, err := os.Executable()
	if err != nil {
		return nil
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return nil
	}
	dir := filepath.Dir(executable)
	paths := []string{filepath.Join(dir, ".env")}
	if runtime.GOOS == "darwin" && strings.HasSuffix(dir, ".app/Contents/MacOS") {
		paths = append(paths, filepath.Join(filepath.Dir(dir), "Resources", ".env"))
	}
	return paths
}

func bundleRoot() (string, bool) {
	executable, err := os.Executable()
	if err != nil {
		return "", false
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return "", false
	}
	dir := filepath.Dir(executable)
	if runtime.GOOS == "darwin" && strings.HasSuffix(dir, ".app/Contents/MacOS") {
		return filepath.Dir(filepath.Dir(filepath.Dir(dir))), true
	}
	if runtime.GOOS == "windows" {
		return dir, true
	}
	return "", false
}

func defaultDataDir() string {
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("LOCALAPPDATA"); appData != "" {
			return filepath.Join(appData, "note-ai", "data")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "data"
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "note-ai", "data")
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "note-ai", "data")
	}
	return filepath.Join(home, ".local", "share", "note-ai", "data")
}

func listen(host string, port int) (net.Listener, int, error) {
	if port > 0 {
		last := port + portScanAttempts
		if last > 65535 {
			last = 65535
		}
		for candidate := port; candidate <= last; candidate++ {
			addr := net.JoinHostPort(host, strconv.Itoa(candidate))
			listener, err := net.Listen("tcp", addr)
			if err == nil {
				if candidate != port {
					fmt.Printf("port %d unavailable, using %d instead\n", port, candidate)
				}
				return listener, candidate, nil
			}
			if !isPortInUse(err) {
				return nil, 0, err
			}
			fmt.Printf("port %d unavailable (%v), trying next\n", candidate, err)
		}
		fmt.Printf("no free port in [%d, %d], falling back to a random free port\n", port, last)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return nil, 0, err
	}
	actual := listener.Addr().(*net.TCPAddr).Port
	return listener, actual, nil
}

func isPortInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}

// 默认浏览器解析脚本：只用 AppKit 查询 URL 的默认打开程序，不脚本化浏览器，
// 因此不会触发「自动化」权限弹窗。
const defaultBrowserScript = `ObjC.import("AppKit");
function run(argv) {
  var url = $.NSURL.URLWithString(argv[0]);
  var app = $.NSWorkspace.sharedWorkspace.URLForApplicationToOpenURL(url);
  return app ? ObjC.unwrap(app.path) : "";
}`

func defaultBrowserApp(url string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", defaultBrowserScript, url).Output()
	if err != nil {
		return ""
	}
	path := strings.TrimSpace(string(out))
	if !strings.HasPrefix(path, "/") {
		return ""
	}
	return path
}

func openInBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		// 单纯的 open <url> 只在浏览器里新建标签页，不会把浏览器窗口提到前台；
		// 用 -a 指定默认浏览器才能真正激活窗口，用户才能立刻看到页面。
		if browser := defaultBrowserApp(url); browser != "" {
			cmd = exec.Command("open", "-a", browser, url)
		} else {
			cmd = exec.Command("open", url)
		}
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Run(); err != nil {
		fmt.Printf("open browser failed (%v), visit %s manually\n", err, url)
	}
}

// 双击 .app 图标时，若已有实例在跑，LaunchServices 仍可能拉起第二个进程。
// 这里先探测健康接口，命中则直接复用已有实例并把浏览器调回前台，避免新进程因端口占用静默退出。
func findRunningInstance(host string, port int) (string, bool) {
	if port <= 0 {
		return "", false
	}
	client := &http.Client{Timeout: 800 * time.Millisecond}
	last := port + portScanAttempts
	if last > 65535 {
		last = 65535
	}
	for candidate := port; candidate <= last; candidate++ {
		url := fmt.Sprintf("http://%s:%d", host, candidate)
		resp, err := client.Get(url + "/api/health")
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		var payload struct {
			App string `json:"app"`
		}
		if err := json.Unmarshal(body, &payload); err != nil || payload.App != "note-ai" {
			continue
		}
		return url, true
	}
	return "", false
}