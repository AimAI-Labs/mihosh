package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestNetworkRecoveryNoticePrintsRetryCommandOnSessionFailure(t *testing.T) {
	i18n.Init()
	var stderr bytes.Buffer
	writeNetworkRecoveryNotice(&stderr, nil)
	require.Empty(t, stderr.String())
	writeNetworkRecoveryNotice(&stderr, errors.New("host cleanup failed"))
	require.Contains(t, stderr.String(), "mihosh core network-recover")
}

func TestRootRejectsUnknownCommandsWithoutLaunchingTUI(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	initial := rootCmd.RunE
	calls := 0
	rootCmd.RunE = func(*cobra.Command, []string) error {
		calls++
		return nil
	}
	t.Cleanup(func() {
		rootCmd.RunE = initial
		rootCmd.SetArgs(nil)
	})
	for _, args := range [][]string{{"stauts"}, {"--", "stauts"}} {
		rootCmd.SetArgs(args)
		var stderr bytes.Buffer
		require.Equal(t, exitCodeParameter, executeRootCommand(rootCmd, &stderr), args)
		require.Contains(t, stderr.String(), "stauts")
		require.Zero(t, calls)
	}

	rootCmd.SetArgs([]string{})
	var stderr bytes.Buffer
	require.Equal(t, exitCodeOK, executeRootCommand(rootCmd, &stderr))
	require.Equal(t, 1, calls)
}

func TestRootHelpFollowsConfiguredLanguage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", dir)
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetArgs([]string{"help"})
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		i18n.SetLanguageOverride("auto")
		localizeCommands()
	})

	for _, lang := range []string{"zh-CN", "en-US"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("language: "+lang+"\n"), 0600))
		out.Reset()
		require.Equal(t, exitCodeOK, executeRootCommand(rootCmd, &out))
		help := out.String()
		if lang == "zh-CN" {
			for _, text := range []string{"用法", "可用命令", "常用选项", "使用示例", "显示版本信息"} {
				require.Contains(t, help, text)
			}
			for _, text := range []string{"Usage:", "Available Commands:", "Flags:", "Help about", "help for", "version for", "for more information"} {
				require.NotContains(t, help, text)
			}
		} else {
			for _, text := range []string{"Usage:", "Available Commands:", "Common options", "Examples", "Show help"} {
				require.Contains(t, help, text)
			}
			require.NotContains(t, help, "用法")
		}
		require.NotContains(t, help, "cli.")
		for _, cmd := range rootCmd.Commands() {
			if cmd.IsAvailableCommand() || cmd.Name() == "help" {
				require.NotEmpty(t, strings.TrimSpace(cmd.Short), cmd.Name())
				require.Contains(t, help, cmd.Short)
			}
		}
		for _, flag := range []string{"-c, --controller", "-h, --help", "-v, --version", "-o, --output", "-t, --type", "-n, --lines", "-f, --follow", "-y, --yes"} {
			require.Contains(t, help, flag)
		}
		for _, name := range []string{"output", "type", "lines", "follow", "yes"} {
			require.Nil(t, rootCmd.Flags().Lookup(name))
		}
	}
}
