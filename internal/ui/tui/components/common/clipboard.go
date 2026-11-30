package common

import (
	"errors"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/x/ansi"
)

func ClipboardAvailable() bool { return supportsClipboard(runtime.GOOS) }

func supportsClipboard(platform string) bool {
	return platform == "windows" || platform == "linux" || platform == "darwin"
}

func WriteClipboard(value string) bool {
	return writeClipboard(value, runtime.GOOS, os.Getenv("SSH_CONNECTION") != "", clipboard.WriteAll, writeTerminalClipboard)
}

func writeClipboard(value, platform string, remote bool, writeDesktop, writeTerminal func(string) error) bool {
	if strings.TrimSpace(value) == "" || !supportsClipboard(platform) {
		return false
	}
	if platform == "windows" {
		return writeDesktop(value) == nil
	}
	if !remote && writeDesktop(value) == nil {
		return true
	}
	return writeTerminal(value) == nil
}

func writeTerminalClipboard(value string) error {
	terminal, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(terminal, ansi.SetSystemClipboard(value))
	return errors.Join(writeErr, terminal.Close())
}
