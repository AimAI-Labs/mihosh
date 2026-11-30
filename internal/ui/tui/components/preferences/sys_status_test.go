package preferences

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/host"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/stretchr/testify/require"
)

func TestParseSystemctlStatusCompact(t *testing.T) {
	input := `● mihomo.service - mihomo Daemon, Another Clash Kernel.
     Loaded: loaded (/etc/systemd/system/mihomo.service; enabled; preset: enabled)
     Active: active (running) since Sun 2026-06-28 13:22:20 CST; 54min ago
    Process: 1022073 ExecStartPre=/usr/bin/sleep 1s (code=exited, status=0/SUCCESS)
   Main PID: 1022080 (mihomo)
      Tasks: 11 (limit: 4291)
     Memory: 30.3M (peak: 31.7M)
        CPU: 12.589s
     CGroup: /system.slice/mihomo.service
             └─1022080 /home/ubuntu/Apps/local/mihomo/mihomo -d /home/ubuntu/Apps/local/mihomo`

	output := parseSystemctlStatusCompact(input)
	expected := "Service: mihomo (loaded) | PID: 1022080\nState: active (running) | Mem: 30.3M | CPU: 12.589s"

	if output != expected {
		t.Errorf("Expected:\n%s\nGot:\n%s", expected, output)
	}

	// Test missing fields gracefully
	outputMissing := parseSystemctlStatusCompact("● mihomo.service - \n     Loaded: loaded\n")
	if outputMissing == "" {
		t.Errorf("Should not be empty on partial match")
	}
}

func TestFetchManagedSysStatusKeepsLogsFromInactiveUnit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemctl is a Linux command")
	}
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	t.Setenv("PATH", root)
	cfg := config.DefaultConfig
	cfg.Core.Mode = "managed"
	require.NoError(t, config.Save(&cfg))
	script := `#!/bin/sh
printf '%s\n' "$@" > "$MIHOSH_CONFIG_DIR/systemctl-args"
[ "$SYSTEMD_COLORS" = 1 ] && [ "$SYSTEMD_URLIFY" = 0 ] || exit 1
printf 'Active: inactive (dead)\n\033[1;31mNov 20 10:12:00 node mihosh[42]: Stopped managed core\033[0m\n'
exit 3
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "systemctl"), []byte(script), 0700))

	msg, ok := FetchManagedSysStatusCmd()().(messages.CoreServiceLogMsg)
	require.True(t, ok)
	require.Error(t, msg.Err)
	require.Contains(t, msg.Output, "Active: inactive (dead)")
	require.Contains(t, msg.Output, "\x1b[1;31mNov 20 10:12:00 node mihosh[42]: Stopped managed core\x1b[0m")
	require.Equal(t, host.ServiceName(root)+".service", msg.Unit)
	args, err := os.ReadFile(filepath.Join(root, "systemctl-args"))
	require.NoError(t, err)
	require.Equal(t, []string{"--user", "status", msg.Unit, "--no-pager", "--full", "--lines=10"}, strings.Fields(string(args)))
}
