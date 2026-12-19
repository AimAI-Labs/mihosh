package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

// UpdateMethod identifies how Mihosh was installed and will be updated.
type UpdateMethod string

const (
	UpdateMethodBinary   UpdateMethod = "binary"
	UpdateMethodHomebrew UpdateMethod = "homebrew"
)

const maxCapturedBrewOutput = 64 << 10

// UpdateOptions controls CLI update execution behavior.
type UpdateOptions struct {
	CheckOnly            bool
	AllowSudo            bool
	AllowInteractiveSudo bool
	StreamCommandOutput  bool
	Stdin                io.Reader
	Stdout               io.Writer
	Stderr               io.Writer
	OnProgress           func(stage string, detail string)
}

// UpdateResult summarizes the outcome of a check or upgrade operation.
type UpdateResult struct {
	Method          UpdateMethod `json:"method"`
	CurrentVersion  string       `json:"current_version"`
	LatestVersion   string       `json:"latest_version,omitempty"`
	UpdateAvailable bool         `json:"update_available"`
	Updated         bool         `json:"updated"`
	CheckOnly       bool         `json:"check_only"`
	Status          string       `json:"status"`
	ExecutablePath  string       `json:"executable_path,omitempty"`
	ResolvedPath    string       `json:"resolved_path,omitempty"`
	ServiceBinary   string       `json:"service_binary,omitempty"`
	ReleaseURL      string       `json:"release_url,omitempty"`
	Command         string       `json:"command,omitempty"`
	UsedSudo        bool         `json:"used_sudo,omitempty"`
	ManualRequired  bool         `json:"manual_required,omitempty"`
	Warnings        []string     `json:"warnings,omitempty"`
}

// UpdateService orchestrates checking and upgrading Mihosh for binary and Homebrew installs.
type UpdateService struct {
	currentVersion   string
	goos             string
	goarch           string
	executableLookup func() (string, error)
	checkReleaseFn   func(ctx context.Context, currentVersion, goos, goarch, executable string) (*model.UpdateInfo, error)
	applyBinaryFn    func(ctx context.Context, info model.UpdateInfo, target string, opts binaryApplyOptions) (string, bool, error)
	brewLookupFn     func(resolvedTarget string) (string, error)
	runBrewFn        func(ctx context.Context, brewBin string, opts UpdateOptions) error
	syncServiceFn    func(sourcePath string) (string, error)
}

// NewUpdateService creates an UpdateService using default host detection and update handlers.
func NewUpdateService() *UpdateService {
	return &UpdateService{
		currentVersion:   model.Version,
		goos:             runtime.GOOS,
		goarch:           runtime.GOARCH,
		executableLookup: os.Executable,
		checkReleaseFn:   refreshUpdateFor,
		applyBinaryFn:    defaultApplyBinaryUpdate,
		brewLookupFn:     resolveBrewBinary,
		runBrewFn:        runBrewUpgrade,
		syncServiceFn:    syncLinuxServiceBinary,
	}
}

// SetTargets overrides version, platform, and executable detection (primarily for tests).
func (s *UpdateService) SetTargets(version, goos, goarch, executable string) *UpdateService {
	s.currentVersion = version
	s.goos = goos
	s.goarch = goarch
	s.executableLookup = func() (string, error) { return executable, nil }
	return s
}

// SetHandlers overrides release lookup, binary application, Homebrew execution, and service sync (for tests).
func (s *UpdateService) SetHandlers(
	checkFn func(ctx context.Context, currentVersion, goos, goarch, executable string) (*model.UpdateInfo, error),
	applyFn func(ctx context.Context, info model.UpdateInfo, target string) (serviceBinary string, usedSudo bool, err error),
	brewLookupFn func(resolvedTarget string) (string, error),
	runBrewFn func(ctx context.Context, brewBin string, opts UpdateOptions) error,
	syncServiceFn func(sourcePath string) (string, error),
) *UpdateService {
	if checkFn != nil {
		s.checkReleaseFn = checkFn
	}
	if applyFn != nil {
		s.applyBinaryFn = func(ctx context.Context, info model.UpdateInfo, target string, _ binaryApplyOptions) (string, bool, error) {
			return applyFn(ctx, info, target)
		}
	}
	if brewLookupFn != nil {
		s.brewLookupFn = brewLookupFn
	}
	if runBrewFn != nil {
		s.runBrewFn = runBrewFn
	}
	if syncServiceFn != nil {
		s.syncServiceFn = syncServiceFn
	}
	return s
}

func (s *UpdateService) currentGOOS() string {
	if s.goos != "" {
		return s.goos
	}
	return runtime.GOOS
}

func (s *UpdateService) currentGOARCH() string {
	if s.goarch != "" {
		return s.goarch
	}
	return runtime.GOARCH
}

func (s *UpdateService) lookupExecutable() (exe string, resolved string) {
	if s.executableLookup == nil {
		return "", ""
	}
	raw, err := s.executableLookup()
	if err != nil || strings.TrimSpace(raw) == "" {
		return "", ""
	}
	if abs, err := filepath.Abs(raw); err == nil {
		raw = abs
	}
	res := raw
	if evaluated, err := filepath.EvalSymlinks(raw); err == nil && evaluated != "" {
		res = evaluated
	}
	return raw, res
}

func resolveBrewBinary(resolvedTarget string) (string, error) {
	if path, err := exec.LookPath("brew"); err == nil && path != "" {
		return path, nil
	}
	if prefix := strings.TrimSpace(os.Getenv("HOMEBREW_PREFIX")); filepath.IsAbs(prefix) {
		candidate := filepath.Join(prefix, "bin", "brew")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if resolvedTarget != "" {
		slashed := filepath.ToSlash(resolvedTarget)
		if idx := strings.Index(slashed, "/Cellar/mihosh/"); idx > 0 {
			prefix := filepath.FromSlash(slashed[:idx])
			candidate := filepath.Join(prefix, "bin", "brew")
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}
	return "", errors.New("brew executable not found; run brew upgrade mihosh manually")
}

type boundedTailWriter struct {
	limit int
	buf   []byte
}

func (w *boundedTailWriter) Write(p []byte) (int, error) {
	n := len(p)
	if w.limit <= 0 {
		return n, nil
	}
	if len(p) >= w.limit {
		w.buf = append(w.buf[:0], p[len(p)-w.limit:]...)
		return n, nil
	}
	total := len(w.buf) + len(p)
	if total > w.limit {
		drop := total - w.limit
		copy(w.buf, w.buf[drop:])
		w.buf = w.buf[:len(w.buf)-drop]
	}
	w.buf = append(w.buf, p...)
	return n, nil
}

func (w *boundedTailWriter) String() string {
	return string(w.buf)
}

func runBrewUpgrade(ctx context.Context, brewBin string, opts UpdateOptions) error {
	cmd := exec.CommandContext(ctx, brewBin, "upgrade", "mihosh")
	if opts.StreamCommandOutput {
		stdin := opts.Stdin
		if stdin == nil {
			stdin = os.Stdin
		}
		stdout := opts.Stdout
		if stdout == nil {
			stdout = os.Stdout
		}
		stderr := opts.Stderr
		if stderr == nil {
			stderr = os.Stderr
		}
		cmd.Stdin = stdin
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		return cmd.Run()
	}
	tail := &boundedTailWriter{limit: maxCapturedBrewOutput}
	cmd.Stdout = tail
	cmd.Stderr = tail
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(tail.String())
		if detail != "" {
			if len(detail) > 500 {
				detail = detail[len(detail)-500:]
			}
			return fmt.Errorf("%w: %s", err, detail)
		}
		return err
	}
	return nil
}

func defaultApplyBinaryUpdate(ctx context.Context, info model.UpdateInfo, target string, opts binaryApplyOptions) (string, bool, error) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return "", false, errors.New("automatic updates are unavailable on this platform")
	}
	if !isTrustedUpdateURL(info.DownloadURL) {
		return "", false, errors.New("untrusted update download URL")
	}
	client := configuredUpdateHTTPClient(60 * time.Second)
	defer client.CloseIdleConnections()
	return applyReleaseUpdateWithOptions(ctx, client, info, target, opts)
}

// Update checks for a newer stable release and applies it using Homebrew or direct binary replacement.
func (s *UpdateService) Update(ctx context.Context, opts UpdateOptions) (UpdateResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	exe, resolved := s.lookupExecutable()
	isHomebrew := (exe != "" && isHomebrewUpdateTarget(exe)) || (resolved != "" && isHomebrewUpdateTarget(resolved))
	method := UpdateMethodBinary
	if isHomebrew {
		method = UpdateMethodHomebrew
	}
	result := UpdateResult{
		Method:         method,
		CurrentVersion: s.currentVersion,
		CheckOnly:      opts.CheckOnly,
		ExecutablePath: exe,
		ResolvedPath:   resolved,
	}

	checkFn := s.checkReleaseFn
	if checkFn == nil {
		checkFn = refreshUpdateFor
	}
	info, err := checkFn(ctx, s.currentVersion, s.currentGOOS(), s.currentGOARCH(), exe)
	if err != nil {
		return result, err
	}
	if info == nil {
		result.Status = "up_to_date"
		result.LatestVersion = s.currentVersion
		return result, nil
	}

	result.UpdateAvailable = true
	result.LatestVersion = info.Version
	result.ReleaseURL = info.ReleaseURL
	if isHomebrew || info.HomebrewManaged {
		result.Method = UpdateMethodHomebrew
		result.Command = "brew upgrade mihosh"
	}

	if opts.CheckOnly {
		result.Status = "available"
		if result.Method == UpdateMethodBinary {
			if info.DownloadURL == "" || decodeUpdateDigest(info.DownloadSHA256) == nil {
				result.ManualRequired = true
			}
			if resolved != "" && !isDirWritable(filepath.Dir(resolved)) {
				result.Warnings = append(result.Warnings, i18n.Tf("update.cli.sudo_required_hint", resolved))
			}
		}
		return result, nil
	}

	if result.Method == UpdateMethodHomebrew {
		brewLookup := s.brewLookupFn
		if brewLookup == nil {
			brewLookup = resolveBrewBinary
		}
		brewBin, err := brewLookup(resolved)
		if err != nil {
			return result, err
		}
		if opts.OnProgress != nil {
			opts.OnProgress("brew", "brew upgrade mihosh")
		}
		isSymlink := exe != "" && resolved != "" && exe != resolved
		beforeResolved := resolved
		runBrew := s.runBrewFn
		if runBrew == nil {
			runBrew = runBrewUpgrade
		}
		if err := runBrew(ctx, brewBin, opts); err != nil {
			return result, fmt.Errorf("brew upgrade mihosh: %w", err)
		}
		afterResolved := ""
		if exe != "" {
			if evaluated, evalErr := filepath.EvalSymlinks(exe); evalErr == nil && evaluated != "" {
				afterResolved = evaluated
			}
		}
		if isSymlink && afterResolved != "" && afterResolved == beforeResolved {
			result.Status = "unchanged"
			result.Updated = false
			result.Warnings = append(result.Warnings, i18n.T("update.cli.brew_unchanged"))
			return result, nil
		}
		result.Updated = true
		result.Status = "updated"
		if afterResolved != "" {
			result.ResolvedPath = afterResolved
		}
		if s.currentGOOS() == "linux" && s.syncServiceFn != nil {
			src := afterResolved
			if src == "" {
				src = exe
			}
			if serviceBinary, syncErr := s.syncServiceFn(src); syncErr != nil {
				result.Warnings = append(result.Warnings, fmt.Sprintf("update service executable: %v", syncErr))
			} else if serviceBinary != "" {
				result.ServiceBinary = serviceBinary
				result.Warnings = append(result.Warnings, i18n.Tf("update.service_updated", serviceBinary))
			}
		}
		return result, nil
	}

	if goos := s.currentGOOS(); goos != "linux" && goos != "darwin" {
		result.ManualRequired = true
		return result, errors.New("automatic updates are unavailable on this platform")
	}
	if info.DownloadURL == "" || decodeUpdateDigest(info.DownloadSHA256) == nil {
		result.ManualRequired = true
		return result, fmt.Errorf("%s", i18n.Tf("update.cli.err_manual_required", info.ReleaseURL))
	}
	if opts.OnProgress != nil {
		opts.OnProgress("download", info.Version)
	}
	applyFn := s.applyBinaryFn
	if applyFn == nil {
		applyFn = defaultApplyBinaryUpdate
	}
	serviceBinary, usedSudo, err := applyFn(ctx, *info, exe, binaryApplyOptions{
		AllowSudo:            opts.AllowSudo,
		AllowInteractiveSudo: opts.AllowInteractiveSudo,
		Stdin:                opts.Stdin,
		Stderr:               opts.Stderr,
	})
	if err != nil {
		return result, err
	}
	result.Updated = true
	result.Status = "updated"
	result.UsedSudo = usedSudo
	result.ServiceBinary = serviceBinary
	if serviceBinary != "" {
		result.Warnings = append(result.Warnings, i18n.Tf("update.service_updated", serviceBinary))
	}
	return result, nil
}

// FormatUpdateSummary returns a localized plain-text summary for CLI output.
func FormatUpdateSummary(res UpdateResult) string {
	var lines []string
	switch res.Status {
	case "up_to_date":
		lines = append(lines, i18n.Tf("update.cli.up_to_date", res.CurrentVersion))
	case "available":
		lines = append(lines, i18n.Tf("update.cli.available_header", res.CurrentVersion, res.LatestVersion))
		switch {
		case res.Method == UpdateMethodHomebrew:
			lines = append(lines, i18n.Tf("update.cli.available_next_brew", res.Command))
		case res.ManualRequired:
			lines = append(lines, i18n.Tf("update.cli.available_next_manual", res.ReleaseURL))
		default:
			lines = append(lines, i18n.T("update.cli.available_next_binary"))
		}
		if res.ReleaseURL != "" && !res.ManualRequired {
			lines = append(lines, fmt.Sprintf("  %s: %s", i18n.T("update.release_page"), res.ReleaseURL))
		}
	case "unchanged":
		lines = append(lines, i18n.Tf("update.cli.unchanged_brew", res.CurrentVersion))
	case "updated":
		switch {
		case res.Method == UpdateMethodHomebrew:
			lines = append(lines, i18n.Tf("update.cli.updated_brew", res.CurrentVersion, res.LatestVersion))
		case res.UsedSudo:
			lines = append(lines, i18n.Tf("update.cli.updated_binary_sudo", res.CurrentVersion, res.LatestVersion))
		default:
			lines = append(lines, i18n.Tf("update.cli.updated_binary", res.CurrentVersion, res.LatestVersion))
		}
	}
	for _, warning := range res.Warnings {
		lines = append(lines, i18n.Tf("update.cli.warning", warning))
	}
	return strings.Join(lines, "\n")
}
