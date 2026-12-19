//go:build !windows

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

func canElevateInstall(ctx context.Context, allowInteractive bool) error {
	if os.Geteuid() == 0 {
		return nil
	}
	if _, err := exec.LookPath("sudo"); err != nil {
		return fmt.Errorf("sudo not found; run with elevated privileges or rerun install.sh: %w", os.ErrPermission)
	}
	if !allowInteractive {
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(checkCtx, "sudo", "-n", "true")
		cmd.Stdin = nil
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("non-interactive mode requires passwordless sudo, an interactive terminal, or running sudo mihosh update: %w", os.ErrPermission)
		}
	}
	return nil
}

func installElevatedExecutable(ctx context.Context, stagedPath, target string, perm os.FileMode, opts binaryApplyOptions) error {
	modeStr := fmt.Sprintf("%04o", perm)
	nonInteractiveCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	cmd := exec.CommandContext(nonInteractiveCtx, "sudo", "-n", "install", "-m", modeStr, "--", stagedPath, target)
	cmd.Stdin = nil
	err := cmd.Run()
	cancel()
	if err == nil {
		return nil
	}
	if !opts.AllowInteractiveSudo {
		return fmt.Errorf("elevated install failed without interactive sudo: %w", errors.Join(os.ErrPermission, err))
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	_, _ = fmt.Fprintln(stderr, i18n.Tf("cli.update.sudo_prompt", target))
	interactive := exec.CommandContext(ctx, "sudo", "install", "-m", modeStr, "--", stagedPath, target)
	interactive.Stdin = stdin
	interactive.Stdout = stderr
	interactive.Stderr = stderr
	if runErr := interactive.Run(); runErr != nil {
		return fmt.Errorf("sudo install failed: %w", runErr)
	}
	return nil
}
