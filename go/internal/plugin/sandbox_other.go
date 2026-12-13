//go:build !darwin

package plugin

// buildSandboxCommand 在非 macOS 平台不套系统沙箱。
// Windows 与 Linux 没有与 sandbox-exec 等价的轻量手段，
// 插件边界此时由宿主网关鉴权与工作区路径校验保证。
func buildSandboxCommand(sandboxSpec, string, []string) ([]string, bool) {
	return nil, false
}

// SandboxSummary 返回当前沙箱状态。
func SandboxSummary() string {
	if sandboxMode() == SandboxModeOff {
		return "disabled"
	}
	return "unsupported"
}
