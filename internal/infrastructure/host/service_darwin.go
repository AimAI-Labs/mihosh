//go:build darwin

package host

import (
	"context"
	"os"
	"path/filepath"
)

func NewServices(root string) Services {
	dir := ""
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		dir = filepath.Join(home, "Library", "LaunchAgents")
	}
	return &LaunchdService{
		Root:            root,
		LaunchAgentsDir: dir,
		UID:             os.Getuid(),
		Run:             Run,
	}
}

func RunService(ctx context.Context, _ string, run func(context.Context, func()) error) error {
	return run(ctx, func() {})
}
