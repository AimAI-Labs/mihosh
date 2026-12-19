package preferences

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
)

var activeStatusRe = regexp.MustCompile(`Active: (.*? (?:.*?\)))`)

func FetchSysStatusCmd(generation uint64) tea.Cmd {
	return func() tea.Msg {
		args := []string{"status", "mihomo", "--no-pager", "-n", "0"}
		if cfg, err := service.Load(); err == nil {
			if cfg.Core.Mode != "managed" && cfg.Core.ExternalController != "" {
				return messages.SysStatusResultMsg{Generation: generation}
			}
			if cfg.Core.Mode == "managed" {
				if cfg.Core.Runtime != "service" {
					return messages.SysStatusResultMsg{Generation: generation}
				}
				if root, err := service.GetConfigDir(); err == nil {
					args = []string{"--user", "status", service.ServiceName(root), "--no-pager", "-n", "0"}
				}
			}
		}
		out, err := systemctlStatus("0", args...)
		return messages.SysStatusResultMsg{
			Generation: generation,
			Output:     out,
			Err:        err,
		}
	}
}

func FetchManagedSysStatusCmd() tea.Cmd {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return nil
	}
	return func() tea.Msg {
		cfg, err := service.Load()
		if err != nil || cfg.Core.Mode != "managed" {
			return nil
		}
		root, err := service.GetConfigDir()
		if err != nil {
			return nil
		}
		if runtime.GOOS == "darwin" {
			unit := service.ManagedServiceUnit(root)
			label := service.DarwinServiceLabel(root)
			target := fmt.Sprintf("gui/%d/%s", os.Getuid(), label)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, "launchctl", "print", target).CombinedOutput()
			return messages.CoreServiceLogMsg{Unit: unit, Output: string(out), Err: err}
		}
		unit := service.ServiceName(root) + ".service"
		out, err := systemctlStatus("1", "--user", "status", unit, "--no-pager", "--full", "--lines=10")
		return messages.CoreServiceLogMsg{Unit: unit, Output: out, Err: err}
	}
}

func systemctlStatus(colors string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", args...)
	cmd.Env = append(os.Environ(), "SYSTEMD_COLORS="+colors, "SYSTEMD_URLIFY=0")
	// Inactive units often return exit status 3 together with useful output.
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// SystemStatusText formats the output shown in the Core status card.
func SystemStatusText(msg messages.SysStatusResultMsg) string {
	if msg.Output != "" {
		return parseSystemctlStatusCompact(msg.Output)
	}
	if msg.Err != nil {
		return msg.Err.Error()
	}
	return ""
}

func parseSystemctlStatusCompact(output string) string {
	if output == "" {
		return ""
	}

	loaded := "unknown"
	serviceName := "mihomo"
	active := "unknown"
	pid := "unknown"
	mem := "unknown"
	cpu := "unknown"

	lines := strings.Split(output, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if fields := strings.Fields(strings.TrimPrefix(line, "● ")); len(fields) > 0 && strings.HasSuffix(fields[0], ".service") {
			serviceName = strings.TrimSuffix(fields[0], ".service")
		}
		if strings.HasPrefix(line, "Loaded:") {
			parts := strings.SplitN(line, " ", 3)
			if len(parts) >= 2 {
				loaded = parts[1]
			}
		} else if strings.HasPrefix(line, "Active:") {
			if matches := activeStatusRe.FindStringSubmatch(line); len(matches) > 1 {
				active = matches[1]
			} else {
				parts := strings.SplitN(line, " ", 3)
				if len(parts) >= 2 {
					active = parts[1]
				}
			}
		} else if strings.HasPrefix(line, "Main PID:") {
			parts := strings.Fields(line)
			if len(parts) >= 3 {
				pid = parts[2]
			}
		} else if strings.HasPrefix(line, "Memory:") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				mem = parts[1]
			}
		} else if strings.HasPrefix(line, "CPU:") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				cpu = parts[1]
			}
		}
	}

	return "Service: " + serviceName + " (" + loaded + ") | PID: " + pid + "\nState: " + active + " | Mem: " + mem + " | CPU: " + cpu
}
