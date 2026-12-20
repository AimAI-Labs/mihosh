package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/host"
)

var runServiceLogCmdFn = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// ReadLogs never waits for a core operation; startup failures remain readable.
func (s *CoreService) ReadLogs(offset uint64) (output string, start uint64, running bool) {
	running = s.logging.Load()
	output, start = s.logs.ReadSince(offset)
	return output, start, running
}

func (s *CoreService) UsesProcessLogs() bool { return s.processLogs.Load() }

// FetchServiceLogs reads recent background service logs without using sudo.
// On Linux managed mode it reads journalctl --user; on Linux external mode it reads journalctl -u;
// on macOS managed mode it tails the managed service log file directly.
func FetchServiceLogs(ctx context.Context, managed bool, unit string, lines int) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if lines <= 0 {
		lines = 200
	}
	if lines > 1000 {
		lines = 1000
	}
	switch runtime.GOOS {
	case "darwin":
		if !managed {
			return "", errors.New("external service logs are only supported on Linux systemd")
		}
		root, err := config.GetConfigDir()
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(host.DarwinServiceLogPath(root))
		if err != nil {
			return "", err
		}
		return tailLines(string(data), lines), nil
	case "linux":
		args := []string{}
		if managed {
			root, err := config.GetConfigDir()
			if err != nil {
				return "", err
			}
			args = append(args, "--user", "-u", host.ServiceName(root)+".service")
		} else {
			u := strings.TrimSpace(unit)
			if u == "" {
				u = "mihomo.service"
			} else if !strings.Contains(u, ".") {
				u += ".service"
			}
			args = append(args, "-u", u)
		}
		args = append(args, "-n", strconv.Itoa(lines), "--no-pager")
		out, err := runServiceLogCmdFn(ctx, "journalctl", args...)
		return strings.TrimRight(string(out), "\n"), err
	default:
		return "", errors.New("service logs are not supported on this operating system")
	}
}

func tailLines(content string, n int) string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	parts := strings.Split(strings.TrimRight(normalized, "\n"), "\n")
	if len(parts) > n {
		parts = parts[len(parts)-n:]
	}
	return strings.Join(parts, "\n")
}
