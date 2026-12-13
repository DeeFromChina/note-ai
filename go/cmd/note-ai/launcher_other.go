//go:build !darwin

package main

// 启动器语义只在 macOS .app 中启用，其他平台由 main 直接常驻运行，
// 这里保留同名符号以满足跨平台编译。
func runLauncher(host string, port int, dataDir string) {}

func acquireDaemonLock(dataDir string) (func(), bool) {
	return func() {}, true
}
