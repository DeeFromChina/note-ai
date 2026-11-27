//go:build windows

package deepseek

import (
	"os/exec"
	"syscall"
	"unsafe"
)

const createNewProcessGroup = 0x00000200

func detachProcess(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNewProcessGroup
	cmd.SysProcAttr.HideWindow = true
}

var _ = unsafe.Pointer(nil)
