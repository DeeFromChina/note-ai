package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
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
	"noteai/internal/version"
	"noteai/internal/web"
)

const portScanAttempts = 20

func main() {
	host := flag.String("host", "127.0.0.1", "listen host")
	port := flag.Int("port", 8000, "listen port (0 picks a free port)")
	openBrowser := flag.Bool("open", true, "open the browser after start")
	dataDir := flag.String("data", "", "override data directory")
	flag.Parse()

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

	if bundled {
		redirectLog(settings.DataDir)
	}

	if err := ensureDataFormat(settings.DataDir); err != nil {
		log.Fatalf("%v", err)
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

	if *openBrowser {
		go openInBrowser(url)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
	fmt.Println("note-ai stopped")
}

func ensureDataFormat(dataDir string) error {
	marker, ok := dataformat.Read(dataDir)
	if ok && marker.Schema >= dataformat.CurrentSchema {
		return nil
	}

	if dataformat.HasLegacySessions(dataDir) {
		return fmt.Errorf(
			"检测到 %s 的旧版会话数据（sessions 目录下的 .json 文件），当前版本已切换到新存储格式，需要先完成一次性迁移。\n"+
				"请关闭本程序后执行：%s %s -data %q\n"+
				"迁移会先转换并逐条校验，全部通过后才会归档原始文件；确认无误后可再执行 %s -purge 清理归档。",
			dataformat.Describe(marker.Schema),
			dataformat.ToolFor(marker.Schema), dataformat.LegacyToolVersion,
			dataDir,
			dataformat.ToolFor(marker.Schema),
		)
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

func openInBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		fmt.Printf("open browser failed (%v), visit %s manually\n", err, url)
	}
}
