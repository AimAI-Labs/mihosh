package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"golang.org/x/mod/semver"
)

const (
	releaseBase       = "https://github.com/AimAI-Labs/mihosh/releases/"
	maxUpdateSize     = 128 << 20
	updateCheckTTL    = 24 * time.Hour
	updateErrorTTL    = 5 * time.Minute
	maxUpdateMetadata = 4 << 20
)

// githubRelease represents the JSON structure of a GitHub release.
type githubRelease struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Digest             string `json:"digest"`
	} `json:"assets"`
}

// CheckUpdate checks the GitHub API for the latest release.
// It returns an UpdateInfo if a newer version is found, or nil if no update is needed or on error.
func CheckUpdate(ctx context.Context, currentVersion string) (*model.UpdateInfo, error) {
	client := configuredUpdateHTTPClient(10 * time.Second)
	defer client.CloseIdleConnections()
	executable, _ := os.Executable()
	return checkUpdateFor(ctx, currentVersion, runtime.GOOS, runtime.GOARCH, executable, updateCachePath(), time.Now(), false, func(ctx context.Context, etag string) (*githubRelease, string, error) {
		return fetchUpdateRelease(ctx, client, coreinfra.MihoshReleaseAPI, etag)
	})
}

// RefreshUpdate bypasses the check cache and uses the configured release metadata routes.
func RefreshUpdate(ctx context.Context, currentVersion string) (*model.UpdateInfo, error) {
	executable, _ := os.Executable()
	return refreshUpdateFor(ctx, currentVersion, runtime.GOOS, runtime.GOARCH, executable)
}

func refreshUpdateFor(ctx context.Context, currentVersion, goos, goarch, executable string) (*model.UpdateInfo, error) {
	return checkUpdateFor(ctx, currentVersion, goos, goarch, executable, updateCachePath(), time.Now(), true, func(ctx context.Context, _ string) (*githubRelease, string, error) {
		cfg, err := loadCoreConfig()
		if err != nil {
			return nil, "", errors.New("could not load download settings")
		}
		fetcher := coreFetcher(cfg, nil)
		fetcher.RunningProxy = managedDownloadProxy(cfg)
		release, err := fetchRoutedUpdateRelease(ctx, fetcher.Metadata)
		return release, "", err
	})
}

func updateCachePath() string {
	root, err := config.GetConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "runtime", "mihosh-update.json")
}

type updateCheckCache struct {
	CheckedAt time.Time      `json:"checked_at"`
	Release   *githubRelease `json:"release,omitempty"`
	ETag      string         `json:"etag,omitempty"`
	Failed    bool           `json:"failed,omitempty"`
}

func checkUpdate(ctx context.Context, currentVersion, cachePath string, now time.Time, force bool, fetch func(context.Context, string) (*githubRelease, string, error)) (*model.UpdateInfo, error) {
	executable, _ := os.Executable()
	return checkUpdateFor(ctx, currentVersion, runtime.GOOS, runtime.GOARCH, executable, cachePath, now, force, fetch)
}

func checkUpdateFor(ctx context.Context, currentVersion, goos, goarch, executable, cachePath string, now time.Time, force bool, fetch func(context.Context, string) (*githubRelease, string, error)) (*model.UpdateInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var cache updateCheckCache
	if cachePath != "" {
		if file, err := os.Open(cachePath); err == nil {
			if err := json.NewDecoder(io.LimitReader(file, maxUpdateMetadata)).Decode(&cache); err != nil {
				cache = updateCheckCache{}
			}
			_ = file.Close()
		}
	}
	age := now.Sub(cache.CheckedAt)
	if !force && age >= 0 {
		if cache.Failed && age < updateErrorTTL {
			return nil, nil
		}
		if !cache.Failed && cache.Release != nil && age < updateCheckTTL {
			return cachedUpdateInfoFor(*cache.Release, currentVersion, goos, goarch, executable), nil
		}
	}

	etag := ""
	if cache.Release != nil {
		etag = cache.ETag
	}
	release, etag, err := fetch(ctx, etag)
	cache.CheckedAt = now
	cache.Failed = err != nil || release == nil && cache.Release == nil
	if release != nil {
		cache.Release, cache.ETag = release, etag
	}
	if cachePath != "" && ctx.Err() == nil {
		if data, encodeErr := json.Marshal(cache); encodeErr == nil {
			_ = fsutil.WriteFileAtomic(cachePath, data, fsutil.WriteOptions{Perm: 0600, DirPerm: 0700, EnsureDir: true})
		}
	}
	if err != nil || cache.Release == nil {
		return nil, err
	}
	return cachedUpdateInfoFor(*cache.Release, currentVersion, goos, goarch, executable), nil
}

func fetchUpdateRelease(ctx context.Context, client updateRequestClient, endpoint, etag string) (*githubRelease, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", fmt.Errorf("create request failed: %w", err)
	}
	if etag != "" && !strings.ContainsAny(etag, "\r\n") {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("request failed: %w", safeUpdateRequestError(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified && req.Header.Get("If-None-Match") != "" {
		return nil, "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	var release githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUpdateMetadata)).Decode(&release); err != nil {
		return nil, "", fmt.Errorf("decode json failed: %w", err)
	}
	return &release, resp.Header.Get("ETag"), nil
}

func fetchRoutedUpdateRelease(ctx context.Context, fetch func(context.Context, string, func([]byte) error) ([]byte, coreinfra.Route, error)) (*githubRelease, error) {
	var release githubRelease
	_, route, err := fetch(ctx, coreinfra.MihoshReleaseAPI, func(data []byte) error {
		var candidate githubRelease
		if err := json.Unmarshal(data, &candidate); err != nil {
			return errors.New("invalid update release JSON")
		}
		if !stableUpdateRelease(candidate) {
			return errors.New("invalid stable update release")
		}
		release = candidate
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !route.Trusted() {
		// Mirror metadata can announce a version but cannot authorize an executable.
		release.Assets = nil
	}
	return &release, nil
}

func stableUpdateRelease(release githubRelease) bool {
	latest := "v" + strings.TrimPrefix(release.TagName, "v")
	return !release.Draft && !release.Prerelease && semver.IsValid(latest) && semver.Prerelease(latest) == ""
}

func cachedUpdateInfo(release githubRelease, currentVersion string) *model.UpdateInfo {
	executable, _ := os.Executable()
	return cachedUpdateInfoFor(release, currentVersion, runtime.GOOS, runtime.GOARCH, executable)
}

func cachedUpdateInfoFor(release githubRelease, currentVersion, goos, goarch, executable string) *model.UpdateInfo {
	if !stableUpdateRelease(release) {
		return nil
	}

	// 正式构建（通过 -ldflags 注入了 semver 版本号）才做版本比对；
	// dev/unknown/空 = 本地开发构建，始终展示最新 release 以便测试。
	isDev := currentVersion == "" || currentVersion == "dev" || currentVersion == "unknown"
	if !isDev {
		current := "v" + strings.TrimPrefix(currentVersion, "v")
		latest := "v" + strings.TrimPrefix(release.TagName, "v")
		// 仅当远程版本严格大于本地版本时才提示更新
		if !semver.IsValid(current) || semver.Compare(current, latest) >= 0 {
			return nil
		}
	}

	return release.updateInfo(currentVersion, goos, goarch, executable)
}

func (r githubRelease) updateInfo(currentVersion, goos, goarch, executable string) *model.UpdateInfo {
	tag := url.PathEscape(r.TagName)
	info := &model.UpdateInfo{
		CurrentVersion: currentVersion,
		Version:        r.TagName,
		ReleaseURL:     releaseBase + "tag/" + tag,
	}
	if goos != "linux" && goos != "darwin" {
		return info
	}
	if target, err := filepath.EvalSymlinks(executable); err == nil && isHomebrewUpdateTarget(target) {
		info.HomebrewManaged = true
		return info
	}
	// 发布制品将版本中的 + 替换为 _，旧版本仍使用不带版本的 tar.gz。
	prefix := fmt.Sprintf("mihosh-%s-%s", goos, goarch)
	version := strings.ReplaceAll(r.TagName, "+", "_")
	for _, name := range []string{prefix + "-" + version + ".gz", prefix + ".tar.gz"} {
		downloadURL := releaseBase + "download/" + tag + "/" + name
		for _, asset := range r.Assets {
			digest, ok := strings.CutPrefix(asset.Digest, "sha256:")
			if asset.Name == name && asset.BrowserDownloadURL == downloadURL && ok && len(decodeUpdateDigest(digest)) == sha256.Size {
				info.DownloadURL = downloadURL
				info.DownloadSHA256 = digest
				return info
			}
		}
	}
	return info
}

func decodeUpdateDigest(digest string) []byte {
	if len(digest) != sha256.Size*2 {
		return nil
	}
	decoded, err := hex.DecodeString(digest)
	if err != nil {
		return nil
	}
	return decoded
}

func isTrustedUpdateURL(raw string) bool {
	relative, ok := strings.CutPrefix(raw, releaseBase+"download/")
	if !ok {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") ||
		u.EscapedPath() != u.Path || path.Clean(u.Path) != u.Path {
		return false
	}
	tag, asset, ok := strings.Cut(relative, "/")
	return ok && tag != "" && asset != "" && !strings.Contains(asset, "/")
}

func isHomebrewUpdateTarget(target string) bool {
	if strings.Contains(filepath.ToSlash(target), "/Cellar/mihosh/") {
		return true
	}
	cellar := os.Getenv("HOMEBREW_CELLAR")
	return filepath.IsAbs(cellar) && strings.HasPrefix(target, filepath.Join(cellar, "mihosh")+string(filepath.Separator))
}

// DownloadAndApplyUpdate verifies the release archive before replacing the running executable.
// It returns the Linux service executable path if the update also replaced it.
func DownloadAndApplyUpdate(ctx context.Context, info model.UpdateInfo) (string, error) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return "", errors.New("automatic updates are unavailable on this platform")
	}
	if !isTrustedUpdateURL(info.DownloadURL) {
		return "", errors.New("untrusted update download URL")
	}
	target, err := os.Executable()
	if err != nil {
		return "", err
	}
	client := configuredUpdateHTTPClient(60 * time.Second)
	defer client.CloseIdleConnections()
	return applyReleaseUpdate(ctx, client, info, target)
}

type binaryApplyOptions struct {
	AllowSudo            bool
	AllowInteractiveSudo bool
	Stdin                io.Reader
	Stderr               io.Writer
	canElevateFn         func(ctx context.Context, allowInteractive bool) error
	elevateInstallFn     func(ctx context.Context, stagedPath, target string, perm os.FileMode, opts binaryApplyOptions) error
}

func applyReleaseUpdate(ctx context.Context, client updateRequestClient, info model.UpdateInfo, target string) (string, error) {
	serviceBinary, _, err := applyReleaseUpdateWithOptions(ctx, client, info, target, binaryApplyOptions{})
	return serviceBinary, err
}

func applyReleaseUpdateWithOptions(ctx context.Context, client updateRequestClient, info model.UpdateInfo, target string, opts binaryApplyOptions) (string, bool, error) {
	digest := decodeUpdateDigest(info.DownloadSHA256)
	if info.DownloadURL == "" || digest == nil {
		return "", false, errors.New("no verified update archive available")
	}
	target, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", false, err
	}
	if isHomebrewUpdateTarget(target) {
		return "", false, errors.New("use brew upgrade mihosh for Homebrew installations")
	}
	usedSudo := false
	staged, err := os.CreateTemp(filepath.Dir(target), ".mihosh-update-*")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			if !opts.AllowSudo {
				return "", false, fmt.Errorf("cannot write to the install directory. Please rerun the installer with the required permissions: %w", err)
			}
			canElevate := opts.canElevateFn
			if canElevate == nil {
				canElevate = canElevateInstall
			}
			if elevErr := canElevate(ctx, opts.AllowInteractiveSudo); elevErr != nil {
				return "", false, fmt.Errorf("cannot write to the install directory. Please rerun the installer with the required permissions: %w", errors.Join(err, elevErr))
			}
			staged, err = os.CreateTemp("", ".mihosh-update-*")
			if err != nil {
				return "", false, err
			}
			usedSudo = true
		} else {
			return "", false, err
		}
	}
	defer func() { _ = os.Remove(staged.Name()) }()
	defer func() { _ = staged.Close() }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return "", false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("download failed: %w", safeUpdateRequestError(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("unexpected status code during download: %d", resp.StatusCode)
	}

	archive, err := os.CreateTemp("", "mihosh-update-*.gz")
	if err != nil {
		return "", false, err
	}
	defer func() { _ = os.Remove(archive.Name()) }()
	defer func() { _ = archive.Close() }()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(archive, hash), io.LimitReader(resp.Body, maxUpdateSize+1))
	if err != nil {
		return "", false, fmt.Errorf("read update archive: %w", err)
	}
	if size > maxUpdateSize {
		return "", false, errors.New("update archive exceeds size limit")
	}
	if !bytes.Equal(hash.Sum(nil), digest) {
		return "", false, errors.New("update archive SHA-256 mismatch")
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return "", false, err
	}
	legacyName := fmt.Sprintf("mihosh-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	if err := extractUpdateExecutable(archive, staged, path.Base(info.DownloadURL) == legacyName); err != nil {
		return "", false, err
	}
	current, err := os.Stat(target)
	if err != nil {
		return "", false, err
	}
	perm := current.Mode().Perm()
	if err := staged.Chmod(perm); err != nil {
		return "", false, err
	}
	if err := staged.Sync(); err != nil {
		return "", false, err
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	replacePrimary := func() error {
		if err := staged.Close(); err != nil {
			return err
		}
		if !usedSudo {
			return os.Rename(staged.Name(), target)
		}
		elevate := opts.elevateInstallFn
		if elevate == nil {
			elevate = installElevatedExecutable
		}
		return elevate(ctx, staged.Name(), target, perm, opts)
	}
	serviceBinary, err := installUpdatedExecutablesWithReplacer(staged, target, replacePrimary)
	return serviceBinary, usedSudo, err
}

func extractUpdateExecutable(archive io.Reader, staged io.Writer, legacyTar bool) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("open update archive: %w", err)
	}
	defer func() { _ = gz.Close() }()
	if !legacyTar {
		n, err := io.Copy(staged, io.LimitReader(gz, maxUpdateSize+1))
		if err != nil {
			return fmt.Errorf("extract gzip update executable: %w", err)
		}
		if n == 0 || n > maxUpdateSize {
			return errors.New("invalid update executable size")
		}
		return nil
	}

	uncompressed := &io.LimitedReader{R: gz, N: maxUpdateSize + (64 << 10)}
	contents := tar.NewReader(uncompressed)
	header, err := contents.Next()
	if err != nil || header.Name != "mihosh" || !header.FileInfo().Mode().IsRegular() || header.Size <= 0 || header.Size > maxUpdateSize {
		return errors.New("update archive must contain the mihosh executable")
	}
	if _, err := io.Copy(staged, contents); err != nil {
		return fmt.Errorf("extract update executable: %w", err)
	}
	if _, err := contents.Next(); err != io.EOF {
		return errors.New("unexpected data in update archive")
	}
	// Read through the gzip trailer before committing the replacement.
	if _, err := io.Copy(io.Discard, uncompressed); err != nil || uncompressed.N == 0 {
		return errors.New("incomplete or oversized gzip stream in update archive")
	}
	return nil
}

func installUpdatedExecutables(staged *os.File, target string) (string, error) {
	replacePrimary := func() error {
		if err := staged.Close(); err != nil {
			return err
		}
		return os.Rename(staged.Name(), target)
	}
	return installUpdatedExecutablesWithReplacer(staged, target, replacePrimary)
}

func installUpdatedExecutablesWithReplacer(staged *os.File, target string, replacePrimary func() error) (string, error) {
	if runtime.GOOS != "linux" {
		return "", replacePrimary()
	}
	root, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	serviceBinary := filepath.Join(root, "bin", "mihosh")
	if _, err := os.Lstat(serviceBinary); os.IsNotExist(err) {
		return "", replacePrimary()
	} else if err != nil {
		return "", err
	}
	runtimeDir := filepath.Join(root, "runtime")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return "", err
	}
	unlock, err := coreinfra.LockRuntime(filepath.Join(runtimeDir, "config.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	resolvedService, err := filepath.EvalSymlinks(serviceBinary)
	if err != nil {
		return "", err
	}
	if resolvedService == target {
		if err := replacePrimary(); err != nil {
			return "", err
		}
		return serviceBinary, nil
	}
	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	// Keep the old inode, including any file capabilities, until both paths are replaced.
	backupDir, err := os.MkdirTemp(filepath.Dir(serviceBinary), ".mihosh-update-backup-*")
	if err != nil {
		return "", err
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(backupDir)
		}
	}()
	backup := filepath.Join(backupDir, "mihosh")
	if err := os.Link(serviceBinary, backup); err != nil {
		return "", err
	}
	if err := fsutil.WriteStreamAtomic(serviceBinary, fsutil.WriteOptions{Perm: 0700}, func(w io.Writer) error {
		_, err := io.Copy(w, staged)
		return err
	}); err != nil {
		return "", fmt.Errorf("update service executable: %w", err)
	}
	if err := replacePrimary(); err != nil {
		if restoreErr := os.Rename(backup, serviceBinary); restoreErr != nil {
			keepBackup = true
			return "", errors.Join(err, fmt.Errorf("restore service executable from %s: %w", backup, restoreErr))
		}
		return "", err
	}
	return serviceBinary, nil
}

func syncLinuxServiceBinary(sourcePath string) (string, error) {
	if runtime.GOOS != "linux" || strings.TrimSpace(sourcePath) == "" {
		return "", nil
	}
	root, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	serviceBinary := filepath.Join(root, "bin", "mihosh")
	if _, err := os.Lstat(serviceBinary); os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	runtimeDir := filepath.Join(root, "runtime")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return "", err
	}
	unlock, err := coreinfra.LockRuntime(filepath.Join(runtimeDir, "config.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	resolvedService, err := filepath.EvalSymlinks(serviceBinary)
	if err != nil {
		return "", err
	}
	resolvedSource, err := filepath.EvalSymlinks(sourcePath)
	if err != nil {
		return "", err
	}
	if resolvedService == resolvedSource {
		return serviceBinary, nil
	}
	src, err := os.Open(resolvedSource)
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()
	if err := fsutil.WriteStreamAtomic(serviceBinary, fsutil.WriteOptions{Perm: 0700}, func(w io.Writer) error {
		_, err := io.Copy(w, src)
		return err
	}); err != nil {
		return "", fmt.Errorf("update service executable: %w", err)
	}
	return serviceBinary, nil
}
