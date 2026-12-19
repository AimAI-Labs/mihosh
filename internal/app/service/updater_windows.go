//go:build windows

package service

import (
	"context"
	"fmt"
	"os"
)

func canElevateInstall(_ context.Context, _ bool) error {
	return fmt.Errorf("automatic elevated install is unavailable on Windows: %w", os.ErrPermission)
}

func installElevatedExecutable(_ context.Context, _, _ string, _ os.FileMode, _ binaryApplyOptions) error {
	return fmt.Errorf("automatic elevated install is unavailable on Windows: %w", os.ErrPermission)
}
