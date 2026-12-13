//go:build windows

package plugin

import "syscall"

func processGroupAttr() *syscall.SysProcAttr {
	return nil
}
