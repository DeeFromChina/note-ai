package plugin

import (
	"os"
	"strings"
)

// SandboxMode 控制插件进程是否套上操作系统级文件系统沙箱。
const (
	// SandboxModeAuto 在支持沙箱的平台（当前为 macOS）上默认启用。
	SandboxModeAuto = "auto"
	// SandboxModeOff 关闭沙箱，仅用于排障；此时插件的工作区边界只靠网关约束。
	SandboxModeOff = "off"
)

// sandboxSpec 描述一次沙箱约束的边界。插件进程默认放行常规系统访问
// （与普通程序一致，保证任意语言实现的侧车都能正常启动），
// 但宿主数据目录被显式屏蔽，只保留插件自己的工作区：
//   - 读写 WorkspaceDir；
//   - 只读自己的插件包（RootDir）；
//   - 宿主会话、主题、其他插件工作区一律拒绝。
type sandboxSpec struct {
	PluginID     string
	RootDir      string
	WorkspaceDir string
	// DataDir 是宿主数据根目录。沙箱屏蔽其下除本插件工作区之外的一切内容。
	DataDir    string
	SocketPath string
}

// sandboxMode 解析环境变量 NOTE_AI_PLUGIN_SANDBOX。
// 未设置或设置为 auto 时按平台默认值处理；off 时完全关闭。
func sandboxMode() string {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("NOTE_AI_PLUGIN_SANDBOX")))
	switch raw {
	case "", SandboxModeAuto:
		return SandboxModeAuto
	case SandboxModeOff, "0", "false", "no":
		return SandboxModeOff
	}
	return SandboxModeAuto
}
