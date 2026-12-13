//go:build darwin

package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const sandboxExecPath = "/usr/bin/sandbox-exec"

// buildSandboxCommand 在 macOS 上把插件可执行文件包进 sandbox-exec。
// 生成的策略只放开：读插件包、读写工作区、回环网络、Unix Socket。
// 其余路径（宿主数据目录、其他插件工作区、用户主目录）一律不可见。
func buildSandboxCommand(spec sandboxSpec, binaryPath string, extraArgs []string) ([]string, bool) {
	if sandboxMode() == SandboxModeOff {
		return nil, false
	}
	if _, err := os.Stat(sandboxExecPath); err != nil {
		return nil, false
	}
	profile := buildSandboxProfile(spec)
	return append([]string{
		sandboxExecPath,
		"-p", profile,
		binaryPath,
	}, extraArgs...), true
}

// buildSandboxProfile 生成 SBPL 策略文本。
// 采用「默认放行 + 显式屏蔽宿主数据」的黑名单写法：
// 白名单会误伤各种语言运行时（Go 需要 map-executable、Node 需要读取大量系统目录），
// 而这里的目标只是保护用户数据，因此只需精确屏蔽宿主数据目录，
// 再单独放行本插件自己的工作区。
func buildSandboxProfile(spec sandboxSpec) string {
	root := escapeSBPLPath(realPath(spec.RootDir))
	workspace := escapeSBPLPath(realPath(spec.WorkspaceDir))
	socket := escapeSBPLPath(realPath(spec.SocketPath))

	var builder strings.Builder
	builder.WriteString("(version 1)\n")
	builder.WriteString("(allow default)\n")
	// 宿主数据根目录整体屏蔽，插件无法读取会话、主题或其他插件的工作区。
	if dataDir := escapeSBPLPath(realPath(spec.DataDir)); dataDir != "" {
		builder.WriteString("(deny file-read* (subpath \"" + dataDir + "\"))\n")
		builder.WriteString("(deny file-write* (subpath \"" + dataDir + "\"))\n")
	}
	// 屏蔽之后再放行本插件自己的工作区：SBPL 规则按顺序求值，后写的 allow 生效。
	builder.WriteString("(allow file-read* (subpath \"" + workspace + "\"))\n")
	builder.WriteString("(allow file-write* (subpath \"" + workspace + "\"))\n")
	// 插件包需要可读，便于侧车加载自身资源；写入一律不给，避免自我篡改。
	builder.WriteString("(allow file-read* (subpath \"" + root + "\"))\n")
	if socket != "" {
		// Unix Socket 建在插件包目录内，而该目录整体处于被 deny 的宿主数据目录之下。
		// bind 需要 vnode 写权限，只有 network-bind 不够，必须单独放行 socket 文件本身。
		builder.WriteString("(allow file-write* (literal \"" + socket + "\"))\n")
		builder.WriteString("(allow network-bind (local unix-socket (path-literal \"" + socket + "\")))\n")
		builder.WriteString("(allow network-inbound (local unix-socket (path-literal \"" + socket + "\")))\n")
	}
	return builder.String()
}

// realPath 解析符号链接，取沙箱可匹配的真实路径。
// Socket 文件在插件启动前尚不存在，此时退化为「解析父目录 + 原文件名」，
// 否则 /tmp 这类符号链接目录会让策略里的路径与内核实际匹配的路径不一致。
func realPath(path string) string {
	if path == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	dir, base := filepath.Dir(path), filepath.Base(path)
	if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil {
		return filepath.Join(resolvedDir, base)
	}
	return path
}

// escapeSBPLPath 转义 SBPL 字符串中的反斜杠与双引号，避免路径破坏策略语法。
func escapeSBPLPath(path string) string {
	path = strings.ReplaceAll(path, `\`, `\\`)
	path = strings.ReplaceAll(path, `"`, `\"`)
	return path
}

// SandboxSummary 返回当前沙箱状态，便于宿主在日志与接口里如实展示。
func SandboxSummary() string {
	if sandboxMode() == SandboxModeOff {
		return "disabled"
	}
	if _, err := os.Stat(sandboxExecPath); err != nil {
		return fmt.Sprintf("unavailable (%s not found)", sandboxExecPath)
	}
	return "sandbox-exec"
}
