package web

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// maxUpdateBytes 是更新包下载的体积上限，与插件包上限一致。
// macOS 安装包（含资源）约几十 MB，256 MB 已留足余量。
const maxUpdateBytes = 256 << 20

// updateDownloadClient 独立于版本检查客户端，下载大文件需要更长的超时。
var updateDownloadClient = &http.Client{Timeout: 10 * time.Minute}

// handleUpdateInstall 下载并安装 macOS 更新包：下载 NoteAI-macos-<arch>.zip，
// 解压出 Note AI.app，生成替换脚本（等待进程退出 → 替换 → 重启），随后优雅退出。
func (s *Server) handleUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if runtime.GOOS != "darwin" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "自动更新仅支持 macOS"})
		return
	}
	status := s.currentUpdateStatus()
	if status.Outdated {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "当前版本过旧，请手动下载安装", "outdated": true})
		return
	}
	if !status.HasUpdate || status.AssetURL == "" {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "没有可用的更新包"})
		return
	}
	target, ok := currentAppBundle()
	if !ok {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "无法定位当前应用，请手动下载安装"})
		return
	}

	newApp, cleanup, err := downloadUpdateApp(status.AssetURL)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	defer cleanup()

	if err := scheduleAppSwap(newApp, target, os.Getpid()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"status": "installing", "latest": status.Latest})
	go shutdownAfter(time.Second)
}

// downloadUpdateApp 下载安装包并解压，返回解压出的 .app 路径。
// cleanup 负责删除临时目录，调用方必须在安装结束后执行。
func downloadUpdateApp(assetURL string) (appPath string, cleanup func(), err error) {
	response, err := updateDownloadClient.Get(assetURL)
	if err != nil {
		return "", nil, fmt.Errorf("下载失败：%w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("下载失败：HTTP %d", response.StatusCode)
	}

	stageDir, err := os.MkdirTemp("", "note-ai-update-*")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(stageDir) }

	archivePath := filepath.Join(stageDir, "update.zip")
	file, err := os.Create(archivePath)
	if err != nil {
		cleanup()
		return "", nil, err
	}
	written, err := io.Copy(file, io.LimitReader(response.Body, maxUpdateBytes+1))
	closeErr := file.Close()
	if err != nil {
		cleanup()
		return "", nil, err
	}
	if closeErr != nil {
		cleanup()
		return "", nil, closeErr
	}
	if written > maxUpdateBytes {
		cleanup()
		return "", nil, fmt.Errorf("安装包超过 %d 字节", maxUpdateBytes)
	}

	appPath, err = extractAppBundle(archivePath, stageDir)
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return appPath, cleanup, nil
}

// extractAppBundle 解压安装包，返回其中的 .app 目录路径。
// 带路径穿越防护，且跳过 macOS 打包产生的 __MACOSX 元数据目录。
func extractAppBundle(archivePath, dest string) (string, error) {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", err
	}
	defer reader.Close()

	appName := ""
	for _, entry := range reader.File {
		name := strings.TrimPrefix(entry.Name, "./")
		if name == "" {
			continue
		}
		root := strings.SplitN(name, "/", 2)[0]
		if strings.HasSuffix(root, ".app") {
			appName = root
			break
		}
	}
	if appName == "" {
		return "", errors.New("安装包中未找到应用")
	}

	cleanDest := filepath.Clean(dest)
	for _, entry := range reader.File {
		name := strings.TrimPrefix(entry.Name, "./")
		if name == "" || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		target := filepath.Join(cleanDest, name)
		rel, err := filepath.Rel(cleanDest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "", fmt.Errorf("安装包包含非法路径：%s", name)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		if err := copyZipEntry(target, entry); err != nil {
			return "", err
		}
	}
	return filepath.Join(cleanDest, appName), nil
}

func copyZipEntry(target string, entry *zip.File) error {
	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, entry.Mode())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, source); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// currentAppBundle 定位当前运行的 .app 完整路径（如 /Applications/Note AI.app）。
// 仅当以 .app 形式运行（可执行文件位于 .app/Contents/MacOS 下）时返回有效结果。
func currentAppBundle() (string, bool) {
	executable, err := os.Executable()
	if err != nil {
		return "", false
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return "", false
	}
	dir := filepath.Dir(executable)
	if !strings.HasSuffix(dir, ".app/Contents/MacOS") {
		return "", false
	}
	return filepath.Dir(filepath.Dir(dir)), true
}

// scheduleAppSwap 写一个独立 shell 脚本并启动：等待旧进程退出 → 替换 .app → 重启。
// 脚本通过 argv 传参，避免路径内特殊字符注入 shell；脚本与主进程相互独立，
// 主进程退出后脚本仍会继续执行替换与重启。
func scheduleAppSwap(newApp, target string, pid int) error {
	stageDir, err := os.MkdirTemp("", "note-ai-swap-*")
	if err != nil {
		return err
	}
	script := filepath.Join(stageDir, "swap.sh")
	content := `#!/bin/bash
set -e
pid="$1"
new_app="$2"
target="$3"
while kill -0 "$pid" 2>/dev/null; do sleep 0.5; done
rm -rf "$target"
mv "$new_app" "$target"
open "$target"
`
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", script, strconv.Itoa(pid), newApp, target)
	if err := cmd.Start(); err != nil {
		return err
	}
	// 脚本独立运行，主进程退出后由 launchd 接管；Wait 回收僵尸避免残留。
	go func() { _ = cmd.Wait() }()
	return nil
}

// shutdownAfter 延迟触发进程退出。先返回安装响应再退出，
// 确保替换脚本已启动、前端已收到「即将重启」的结果。
func shutdownAfter(delay time.Duration) {
	time.Sleep(delay)
	if process, err := os.FindProcess(os.Getpid()); err == nil {
		_ = process.Signal(os.Interrupt)
	}
}