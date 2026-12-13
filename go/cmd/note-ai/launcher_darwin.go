package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// runLauncher 是 .app 的主入口语义：本身不常驻，只负责把服务拉起来再退出。
// 这样每次双击图标都是「全新的一次启动」，不必依赖 macOS 的 reopen 事件。
func runLauncher(host string, port int, dataDir string) {
	if err := ensureDataFormat(dataDir); err != nil {
		showAlert("Note AI 无法启动", err.Error())
		return
	}

	if existing, ok := findRunningInstance(host, port); ok {
		log.Println("note-ai already running, opening browser:", existing)
		openInBrowser(existing)
		return
	}

	url, err := spawnDaemon(host, port, dataDir)
	if err != nil {
		showAlert("Note AI 启动失败", err.Error())
		return
	}
	openInBrowser(url)
}

// spawnDaemon 以脱离会话的方式拉起后台服务，并等待它真正开始监听。
// 返回的 url 是服务实际使用的地址（端口可能顺延）。
func spawnDaemon(host string, port int, dataDir string) (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位可执行文件失败: %w", err)
	}

	cmd := exec.Command(executable,
		"-host", host,
		"-port", strconv.Itoa(port),
		"-data", dataDir,
		"-open=false",
		"-daemon=true",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动后台服务失败: %w", err)
	}

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	timer := time.NewTimer(daemonStartWindow)
	defer timer.Stop()
	for {
		if url, ok := findRunningInstance(host, port); ok {
			return url, nil
		}
		select {
		case err := <-exited:
			if err != nil {
				return "", fmt.Errorf("后台服务启动后立即退出（%v），请查看日志：%s", err, daemonLogPath(dataDir))
			}
			return "", fmt.Errorf("后台服务启动后立即退出，请查看日志：%s", daemonLogPath(dataDir))
		case <-timer.C:
			return "", fmt.Errorf("后台服务在 %s 内没有开始监听，请查看日志：%s", daemonStartWindow, daemonLogPath(dataDir))
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func daemonLogPath(dataDir string) string {
	return filepath.Join(dataDir, "note-ai.log")
}

// acquireDaemonLock 保证同一个数据目录下只有一个常驻服务。
// 双击图标可能并发拉起多个启动器，没有锁时后到的服务会顺延到下一个端口，变成两个实例。
func acquireDaemonLock(dataDir string) (func(), bool) {
	noop := func() {}
	path := filepath.Join(dataDir, "note-ai.lock")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return noop, true
	}
	deadline := time.Now().Add(daemonStartWindow)
	for {
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return func() {
				_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
				_ = file.Close()
			}, true
		}
		if time.Now().After(deadline) {
			_ = file.Close()
			return noop, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func showAlert(title, message string) {
	const script = `on run argv
  display alert (item 1 of argv) message (item 2 of argv)
end run`
	_ = exec.Command("osascript", "-e", script, title, message).Run()
}
