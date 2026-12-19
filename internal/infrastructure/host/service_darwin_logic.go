package host

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const darwinPlistMarker = "<!-- Managed by Mihosh -->\n"

// DarwinServiceLabel returns the launchd job label for a managed Mihosh root directory.
func DarwinServiceLabel(root string) string {
	return "io.mihosh." + ServiceName(root)
}

// DarwinServiceLogPath returns the stdout/stderr log file path for the macOS launchd job.
func DarwinServiceLogPath(root string) string {
	return filepath.Join(root, "runtime", "service.log")
}

// ManagedServiceUnit returns the platform-native service unit/plist filename for the managed core.
func ManagedServiceUnit(root string) string {
	switch runtime.GOOS {
	case "linux":
		return ServiceName(root) + ".service"
	case "darwin":
		return DarwinServiceLabel(root) + ".plist"
	default:
		return ""
	}
}

// LaunchdService manages a user-level macOS LaunchAgent plist via launchctl.
type LaunchdService struct {
	Root            string
	LaunchAgentsDir string
	UID             int
	Run             Runner
}

func (s *LaunchdService) label() string { return DarwinServiceLabel(s.Root) }
func (s *LaunchdService) domain() string {
	return fmt.Sprintf("gui/%d", s.UID)
}
func (s *LaunchdService) target() string {
	return s.domain() + "/" + s.label()
}
func (s *LaunchdService) plistPath() string {
	return filepath.Join(s.LaunchAgentsDir, s.label()+".plist")
}
func (s *LaunchdService) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if s.Run != nil {
		return s.Run(ctx, name, args...)
	}
	return Run(ctx, name, args...)
}

func (s *LaunchdService) validateDir() error {
	if s.LaunchAgentsDir == "" || !filepath.IsAbs(s.LaunchAgentsDir) {
		return errors.New("macOS LaunchAgents directory is unavailable")
	}
	return nil
}

func (s *LaunchdService) owned() ([]byte, error) {
	if err := s.validateDir(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.plistPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("background service is not installed; install it first: %w", err)
		}
		return nil, err
	}
	if !strings.HasPrefix(string(data), darwinPlistMarker) {
		return nil, errors.New("service plist is not owned by Mihosh")
	}
	return data, nil
}

func xmlEscape(value string) (string, error) {
	if strings.ContainsAny(value, "\x00\r\n") {
		return "", errors.New("invalid service path")
	}
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(value)); err != nil {
		return "", err
	}
	return b.String(), nil
}

func renderLaunchdPlist(label, executable, root, logPath string, runAtLoad bool) ([]byte, error) {
	escLabel, err := xmlEscape(label)
	if err != nil {
		return nil, err
	}
	escExe, err := xmlEscape(executable)
	if err != nil {
		return nil, err
	}
	escRoot, err := xmlEscape(root)
	if err != nil {
		return nil, err
	}
	escLog, err := xmlEscape(logPath)
	if err != nil {
		return nil, err
	}
	runAtLoadXML := "<false/>"
	if runAtLoad {
		runAtLoadXML = "<true/>"
	}
	content := darwinPlistMarker + `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + escLabel + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + escExe + `</string>
    <string>core</string>
    <string>service</string>
    <string>run</string>
    <string>--home</string>
    <string>` + escRoot + `</string>
  </array>
  <key>RunAtLoad</key>
  ` + runAtLoadXML + `
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>StandardOutPath</key>
  <string>` + escLog + `</string>
  <key>StandardErrorPath</key>
  <string>` + escLog + `</string>
</dict>
</plist>
`
	return []byte(content), nil
}

func setPlistRunAtLoad(data []byte, enabled bool) []byte {
	target := "<key>RunAtLoad</key>\n  <false/>"
	replacement := "<key>RunAtLoad</key>\n  <true/>"
	if !enabled {
		target, replacement = replacement, target
	}
	return bytes.Replace(data, []byte(target), []byte(replacement), 1)
}

func parsePlistRunAtLoad(data []byte) bool {
	return bytes.Contains(data, []byte("<key>RunAtLoad</key>\n  <true/>"))
}

// Install writes the user LaunchAgent plist after checking ownership if present.
func (s *LaunchdService) Install(_ context.Context, executable string) error {
	if err := s.validateDir(); err != nil {
		return err
	}
	path := s.plistPath()
	runAtLoad := false
	if _, err := os.Stat(path); err == nil {
		existing, ownErr := s.owned()
		if ownErr != nil {
			return ownErr
		}
		runAtLoad = parsePlistRunAtLoad(existing)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(DarwinServiceLogPath(s.Root)), 0700); err != nil {
		return err
	}
	data, err := renderLaunchdPlist(s.label(), executable, s.Root, DarwinServiceLogPath(s.Root), runAtLoad)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.LaunchAgentsDir, 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

// Action performs start/stop/restart/enable/disable/boot/uninstall on the user LaunchAgent.
func (s *LaunchdService) Action(ctx context.Context, action string) error {
	data, err := s.owned()
	if err != nil {
		return err
	}
	switch action {
	case "start":
		if _, err := s.run(ctx, "launchctl", "print", s.target()); err != nil {
			_, err = s.run(ctx, "launchctl", "bootstrap", s.domain(), s.plistPath())
			return err
		}
		_, err = s.run(ctx, "launchctl", "kickstart", "-k", s.target())
		return err
	case "stop":
		_, err = s.run(ctx, "launchctl", "bootout", s.domain(), s.plistPath())
		return err
	case "restart":
		if _, err := s.run(ctx, "launchctl", "print", s.target()); err != nil {
			_, err = s.run(ctx, "launchctl", "bootstrap", s.domain(), s.plistPath())
			return err
		}
		_, err = s.run(ctx, "launchctl", "kickstart", "-k", s.target())
		return err
	case "enable", "boot":
		updated := setPlistRunAtLoad(data, true)
		return os.WriteFile(s.plistPath(), updated, 0600)
	case "disable":
		updated := setPlistRunAtLoad(data, false)
		return os.WriteFile(s.plistPath(), updated, 0600)
	case "uninstall":
		_, _ = s.run(ctx, "launchctl", "bootout", s.domain(), s.plistPath())
		return os.Remove(s.plistPath())
	default:
		return errors.New("unsupported service action")
	}
}

// Status reports whether the LaunchAgent plist is installed, enabled (RunAtLoad), and running.
func (s *LaunchdService) Status(ctx context.Context) (ServiceState, error) {
	data, err := s.owned()
	if errors.Is(err, os.ErrNotExist) {
		return ServiceState{}, nil
	}
	if err != nil {
		return ServiceState{}, err
	}
	state := ServiceState{
		Installed: true,
		Enabled:   parsePlistRunAtLoad(data),
	}
	out, err := s.run(ctx, "launchctl", "print", s.target())
	if err != nil {
		return state, nil
	}
	if parseLaunchctlRunning(string(out)) {
		state.Running = true
	}
	return state, nil
}

func parseLaunchctlRunning(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "state = running") {
			return true
		}
	}
	return false
}
