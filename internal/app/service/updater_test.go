package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/stretchr/testify/require"
)

func TestUpdateCheckCacheRevalidatesAndBacksOffAfterFailure(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1:
			w.Header().Set("ETag", "\"fixture\"")
			_, _ = w.Write([]byte("{\"tag_name\":\"v2.0.0\"}"))
		case 2, 3:
			if received := r.Header.Get("If-None-Match"); received != "\"fixture\"" {
				t.Errorf("expected conditional request, got %q", received)
			}
			w.WriteHeader(http.StatusNotModified)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	cache := filepath.Join(t.TempDir(), "runtime", "mihosh-update.json")
	now := time.Now()
	check := func(at time.Time, version string, force bool) (*model.UpdateInfo, error) {
		return checkUpdate(t.Context(), version, cache, at, force, func(ctx context.Context, etag string) (*githubRelease, string, error) {
			return fetchUpdateRelease(ctx, server.Client(), server.URL, etag)
		})
	}
	info, err := check(now, "v1.0.0", false)
	require.NoError(t, err)
	require.Equal(t, "v2.0.0", info.Version)
	info, err = check(now.Add(time.Hour), "v2.0.0", false)
	require.NoError(t, err)
	require.Nil(t, info)
	require.EqualValues(t, 1, requests.Load())
	info, err = check(now.Add(time.Hour+time.Minute), "v1.0.0", true)
	require.NoError(t, err)
	require.Equal(t, "v2.0.0", info.Version)
	info, err = check(now.Add(updateCheckTTL+2*time.Hour), "v1.0.0", false)
	require.NoError(t, err)
	require.Equal(t, "v2.0.0", info.Version)
	failedAt := now.Add(3 * updateCheckTTL)
	_, err = check(failedAt, "v1.0.0", false)
	require.Error(t, err)
	_, err = check(failedAt.Add(time.Minute), "v1.0.0", false)
	require.NoError(t, err)
	require.EqualValues(t, 4, requests.Load())
	_, err = check(failedAt.Add(2*time.Minute), "v1.0.0", true)
	require.Error(t, err)
	require.EqualValues(t, 5, requests.Load())
}

func TestRoutedUpdateOnlyUsesTrustedAssetDigests(t *testing.T) {
	const asset = releaseBase + "download/v2.0.0/mihosh-linux-amd64-v2.0.0.gz"
	digest := strings.Repeat("a", 64)
	for _, gateway := range []string{"", "https://mirror.example/"} {
		release, err := fetchRoutedUpdateRelease(t.Context(), func(_ context.Context, endpoint string, validate func([]byte) error) ([]byte, coreinfra.Route, error) {
			require.Equal(t, coreinfra.MihoshReleaseAPI, endpoint)
			require.Error(t, validate([]byte(`{}`)))
			body := fmt.Appendf(nil, `{"tag_name":"v2.0.0","assets":[{"name":"mihosh-linux-amd64-v2.0.0.gz","browser_download_url":%q,"digest":"sha256:%s"}]}`, asset, digest)
			return body, coreinfra.Route{Gateway: gateway}, validate(body)
		})
		require.NoError(t, err)
		info := release.updateInfo("v1.0.0", "linux", "amd64", "")
		require.Equal(t, "v2.0.0", info.Version)
		if gateway == "" {
			require.Equal(t, asset, info.DownloadURL)
			require.Equal(t, digest, info.DownloadSHA256)
		} else {
			require.Empty(t, info.DownloadURL)
			require.Empty(t, info.DownloadSHA256)
		}
	}
}

func TestUpdateSelectsExactVerifiedReleaseAsset(t *testing.T) {
	digest := strings.Repeat("a", 64)
	const asset = releaseBase + "download/v2/mihosh-linux-amd64.tar.gz"
	page := releaseBase + "tag/v2"
	for _, tc := range []struct {
		name, filename, url, digest, download string
	}{
		{"verified", "mihosh-linux-amd64.tar.gz", asset, "sha256:" + digest, asset},
		{"wrong platform", "mihosh-linux-arm64.tar.gz", asset, "sha256:" + digest, ""},
		{"prefix match", "mihosh-linux-amd64.tar.gz.bak", asset, "sha256:" + digest, ""},
		{"missing digest", "mihosh-linux-amd64.tar.gz", asset, "", ""},
		{"release page", "mihosh-linux-amd64.tar.gz", page, "sha256:" + digest, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var release githubRelease
			if err := json.Unmarshal(fmt.Appendf(nil, `{"tag_name":"v2","assets":[{"name":%q,"browser_download_url":%q,"digest":%q}]}`, tc.filename, tc.url, tc.digest), &release); err != nil {
				t.Fatal(err)
			}
			info := release.updateInfo("v1", "linux", "amd64", "")
			if info.ReleaseURL != page || info.DownloadURL != tc.download {
				t.Fatalf("unexpected update info: %+v", info)
			}
			if tc.download != "" && info.DownloadSHA256 != digest {
				t.Fatalf("unexpected update digest: %s", info.DownloadSHA256)
			}
		})
	}
	t.Run("versioned gzip preferred over legacy tarball", func(t *testing.T) {
		const tag = "v2.0.0+ci-build.1"
		const filename = "mihosh-linux-amd64-v2.0.0_ci-build.1.gz"
		const download = releaseBase + "download/" + tag + "/" + filename
		data := fmt.Appendf(nil, `{"tag_name":%q,"assets":[
			{"name":"mihosh-linux-amd64.tar.gz","browser_download_url":%q,"digest":%q},
			{"name":%q,"browser_download_url":%q,"digest":%q}]}`,
			tag, releaseBase+"download/"+tag+"/mihosh-linux-amd64.tar.gz", "sha256:"+digest, filename, download, "sha256:"+digest)
		var release githubRelease
		if err := json.Unmarshal(data, &release); err != nil {
			t.Fatal(err)
		}
		info := release.updateInfo("v1", "linux", "amd64", "")
		if info.DownloadURL != download || info.DownloadSHA256 != digest || !isTrustedUpdateURL(info.DownloadURL) {
			t.Fatalf("expected verified versioned gzip, got %+v", info)
		}
	})
}

func TestCheckUpdateOnlyOffersStableReleases(t *testing.T) {
	for _, tc := range []struct {
		name, current, latest   string
		draft, prerelease, want bool
	}{
		{"draft", "v2.0.0", "v2.1.0", true, false, false},
		{"flagged prerelease", "v2.0.0", "v2.1.0", false, true, false},
		{"unflagged prerelease", "v2.0.0", "v2.1.0-rc.1", false, false, false},
		{"dev ignores prereleases", "dev", "v2.1.0-rc.1", false, false, false},
		{"RC to stable", "v2.0.0-rc.4", "v2.0.0", false, false, true},
		{"stable metadata", "2.0.0", "v2.1.0+ci-build.1", false, false, true},
		{"no downgrade", "v2.0.0", "v1.0.0", false, false, false},
		{"invalid dev update", "dev", "invalid", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"tag_name":%q,"draft":%t,"prerelease":%t}`, tc.latest, tc.draft, tc.prerelease)
			}))
			defer server.Close()
			info, err := checkUpdate(t.Context(), tc.current, "", time.Now(), false, func(ctx context.Context, etag string) (*githubRelease, string, error) {
				return fetchUpdateRelease(ctx, server.Client(), server.URL, etag)
			})
			if err != nil || (info != nil) != tc.want {
				t.Fatalf("checkUpdate() = %+v, %v, want update: %t", info, err, tc.want)
			}
		})
	}
}

func TestApplyReleaseUpdatePreservesRunnableTargetOnFailure(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("release workflow packages Unix binaries")
	}
	dir := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	binary := filepath.Join(dir, "mihosh")
	wantVersion := "new version"
	if path := os.Getenv("MIHOSH_UPDATE_TEST_BINARY"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		write(binary, string(data))
		out, err := exec.Command(binary, "version").CombinedOutput()
		if err != nil || len(out) == 0 {
			t.Fatalf("new executable version: %s (%v)", out, err)
		}
		wantVersion = strings.TrimSpace(string(out))
	} else {
		write(binary, "#!/bin/sh\necho new version\n")
	}
	archivePath := filepath.Join(dir, "mihosh.tar.gz")
	// Keep testing tarballs published by older releases.
	pack := exec.Command("tar", "-czf", archivePath, "mihosh")
	pack.Dir = dir
	if out, err := pack.CombinedOutput(); err != nil {
		t.Fatalf("package binary: %s (%v)", out, err)
	}
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	truncated := archive[:len(archive)-4]
	archiveDigest := fmt.Sprintf("%x", sha256.Sum256(archive))
	gzipBinary, err := exec.Command("gzip", "-c", binary).Output()
	if err != nil {
		t.Fatal(err)
	}
	truncatedGzip := gzipBinary[:len(gzipBinary)-4]
	platform := "mihosh-" + runtime.GOOS + "-" + runtime.GOARCH
	for _, tc := range []struct {
		name, filename, digest, version, wantError string
		archive                                    []byte
		skipService                                bool
	}{
		{"legacy tarball", platform + ".tar.gz", archiveDigest, wantVersion, "", archive, false},
		{"gzip binary", platform + "-v2.0.0.gz", fmt.Sprintf("%x", sha256.Sum256(gzipBinary)), wantVersion, "", gzipBinary, false},
		{"success without service", platform + "-v2.0.0.gz", fmt.Sprintf("%x", sha256.Sum256(gzipBinary)), wantVersion, "", gzipBinary, true},
		{"missing asset", "", "", "old version", "no verified update archive", nil, false},
		{"wrong digest", platform + "-v2.0.0.gz", strings.Repeat("0", 64), "old version", "SHA-256 mismatch", gzipBinary, false},
		{"truncated legacy tarball", platform + ".tar.gz", fmt.Sprintf("%x", sha256.Sum256(truncated)), "old version", "incomplete or oversized gzip", truncated, false},
		{"truncated gzip binary", platform + "-v2.0.0.gz", fmt.Sprintf("%x", sha256.Sum256(truncatedGzip)), "old version", "extract gzip update executable", truncatedGzip, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("MIHOSH_CONFIG_DIR", root)
			target := filepath.Join(root, "installed-mihosh")
			write(target, "#!/bin/sh\necho old version\n")
			serviceBinary := filepath.Join(root, "bin", "mihosh")
			hasService := runtime.GOOS == "linux" && !tc.skipService
			if hasService {
				if err := os.Mkdir(filepath.Dir(serviceBinary), 0700); err != nil {
					t.Fatal(err)
				}
				write(serviceBinary, "#!/bin/sh\necho old version\n")
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.archive == nil {
					t.Error("manual update must not download a release page")
				}
				_, _ = w.Write(tc.archive)
			}))
			defer srv.Close()
			info := model.UpdateInfo{ReleaseURL: srv.URL, DownloadSHA256: tc.digest}
			if tc.archive != nil {
				info.DownloadURL = srv.URL + "/" + tc.filename
			}
			updatedService, err := applyReleaseUpdate(context.Background(), srv.Client(), info, target)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("apply error = %v, want %q", err, tc.wantError)
			}
			wantService := ""
			if hasService && tc.wantError == "" {
				wantService = serviceBinary
			}
			if updatedService != wantService {
				t.Fatalf("updated service path = %q, want %q", updatedService, wantService)
			}
			out, err := exec.Command(target, "version").CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != tc.version {
				t.Fatalf("installed executable version: %s (%v), want %q", out, err, tc.version)
			}
			if hasService {
				out, err := exec.Command(serviceBinary, "version").CombinedOutput()
				if err != nil || strings.TrimSpace(string(out)) != tc.version {
					t.Fatalf("service executable version: %s (%v), want %q", out, err, tc.version)
				}
				if tc.wantError == "" {
					stat, err := os.Stat(serviceBinary)
					if err != nil || stat.Mode().Perm() != 0700 {
						t.Fatalf("service executable mode: %v (%v), want 0700", stat, err)
					}
				}
			}
		})
	}
}

func TestIsTrustedUpdateURL(t *testing.T) {
	if !isTrustedUpdateURL(releaseBase + "download/v2.0.0/mihosh-linux-amd64.tar.gz") {
		t.Fatal("expected official release download URL to be trusted")
	}
	for _, bad := range []string{
		"",
		"http://github.com/AimAI-Labs/mihosh/releases/download/v2/mihosh.tar.gz",
		"https://evil.example/AimAI-Labs/mihosh/releases/download/v2/mihosh.tar.gz",
		releaseBase + "tag/v2.0.0",
	} {
		if isTrustedUpdateURL(bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestApplyReleaseUpdateRejectsUnavailableTargetsBeforeDownload(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("release workflow packages Unix binaries")
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	info := model.UpdateInfo{
		DownloadURL:    server.URL,
		DownloadSHA256: strings.Repeat("a", 64),
	}
	t.Run("Homebrew symlink", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "Cellar", "mihosh", "2.0.0", "bin")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, "mihosh")
		if err := os.WriteFile(target, []byte("current"), 0755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "mihosh")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		var release githubRelease
		const filename = "mihosh-linux-amd64.tar.gz"
		data := fmt.Appendf(nil, `{"tag_name":"v2","assets":[{"name":%q,"browser_download_url":%q,"digest":%q}]}`,
			filename, releaseBase+"download/v2/"+filename, "sha256:"+info.DownloadSHA256)
		if err := json.Unmarshal(data, &release); err != nil {
			t.Fatal(err)
		}
		update := release.updateInfo("v1", "linux", "amd64", link)
		if !update.HomebrewManaged || update.DownloadURL != "" || update.DownloadSHA256 != "" || update.ReleaseURL != releaseBase+"tag/v2" {
			t.Fatalf("expected manual Homebrew update info, got %+v", update)
		}
		before := requests.Load()
		_, err := applyReleaseUpdate(context.Background(), server.Client(), info, link)
		if err == nil || !strings.Contains(err.Error(), "brew upgrade mihosh") || requests.Load() != before {
			t.Fatalf("expected Homebrew guidance before download, got %v and %d requests", err, requests.Load()-before)
		}
	})
	t.Run("read-only directory", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write into directories without write permission")
		}
		dir := t.TempDir()
		target := filepath.Join(dir, "mihosh")
		if err := os.WriteFile(target, []byte("current"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, 0700); err != nil {
				t.Error(err)
			}
		})
		before := requests.Load()
		_, err := applyReleaseUpdate(context.Background(), server.Client(), info, target)
		if !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), "rerun the installer") {
			t.Fatalf("expected install permissions error, got %v", err)
		}
		if requests.Load() != before {
			t.Fatal("read-only target must be rejected before download")
		}
	})
}

func TestInstallUpdatedExecutablesRestoresServiceOnPrimaryFailure(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("background service is only supported on Linux")
	}
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	serviceBinary := filepath.Join(root, "bin", "mihosh")
	if err := os.Mkdir(filepath.Dir(serviceBinary), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(serviceBinary, []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	old, err := os.Stat(serviceBinary)
	if err != nil {
		t.Fatal(err)
	}
	staged, err := os.CreateTemp(root, "staged-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = staged.Close() }()
	if _, err := staged.WriteString("new"); err != nil {
		t.Fatal(err)
	}
	path, err := installUpdatedExecutables(staged, filepath.Join(root, "missing", "mihosh"))
	if path != "" || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected primary install failure, got %q and %v", path, err)
	}
	current, err := os.Stat(serviceBinary)
	if err != nil || !os.SameFile(old, current) {
		t.Fatalf("expected original service file after rollback, got %v and %v", current, err)
	}
}

func TestUpdateDownloadURLRequiresCanonicalReleaseAsset(t *testing.T) {
	asset := releaseBase + "download/v2.0.0/mihosh-linux-amd64.tar.gz"
	for _, raw := range []string{
		asset + "?tracking=fixture",
		asset + "#asset",
		asset + "?",
		asset + "#",
		releaseBase + "download//v2.0.0/mihosh-linux-amd64.tar.gz",
		releaseBase + "download/v2.0.0",
	} {
		if isTrustedUpdateURL(raw) {
			t.Errorf("noncanonical release asset URL was accepted: %q", raw)
		}
	}
}

func TestUpdateRedirectRejectsUnencryptedHops(t *testing.T) {
	for _, trial := range []struct {
		target string
		hops   int
		want   bool
	}{
		{"https://assets.example.test/release?signature=fixture", 1, true},
		{"http://assets.example.test/release", 1, false},
		{"https://user@assets.example.test/release", 1, false},
		{"https://assets.example.test/release", 10, false},
	} {
		req, err := http.NewRequest(http.MethodGet, trial.target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = checkUpdateRedirect(req, make([]*http.Request, trial.hops)); (err == nil) != trial.want {
			t.Errorf("unexpected redirect policy for %s after %d hops: %v", trial.target, trial.hops, err)
		}
	}
}

func TestUpdateRequestFallsBackToConfiguredProxyAndHonorsCancellation(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	var directCalls, proxyCalls atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		directCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer direct.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		proxyCalls.Add(1)
		if req.URL.Host == "" {
			t.Error("expected an HTTP proxy request")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()
	cfg := config.DefaultConfig
	cfg.Core.Proxy = proxy.URL
	if err := config.Save(&cfg); err != nil {
		t.Fatal(err)
	}
	client := configuredUpdateHTTPClient(4 * time.Second)
	defer client.CloseIdleConnections()

	req, err := http.NewRequest(http.MethodGet, direct.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || directCalls.Load() != 1 || proxyCalls.Load() != 1 {
		t.Fatalf("unexpected fallback status=%d direct=%d proxy=%d", resp.StatusCode, directCalls.Load(), proxyCalls.Load())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = client.Do(req.WithContext(ctx)); !errors.Is(err, context.Canceled) || proxyCalls.Load() != 1 {
		t.Fatalf("canceled request reached the fallback: calls=%d, err=%v", proxyCalls.Load(), err)
	}
}

func TestUpdateHTTPClientPreserves304WithoutFallback(t *testing.T) {
	var directCalls, proxyCalls atomic.Int32
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directCalls.Add(1)
		w.WriteHeader(http.StatusNotModified)
	}))
	defer direct.Close()

	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer fallback.Close()

	client := updateHTTPClient{
		primary:  direct.Client(),
		fallback: fallback.Client(),
	}
	req, err := http.NewRequest(http.MethodGet, direct.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified || directCalls.Load() != 1 || proxyCalls.Load() != 0 {
		t.Fatalf("expected direct 304 without fallback, got status=%d direct=%d proxy=%d", resp.StatusCode, directCalls.Load(), proxyCalls.Load())
	}
}
