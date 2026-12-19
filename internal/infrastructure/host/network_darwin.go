//go:build darwin

package host

import (
	"os/exec"
	"syscall"
)

func NewNetwork() Network { return &DarwinNetwork{Run: Run} }

func configureGuard(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func ConfigureTUNProcess(*exec.Cmd) {}
