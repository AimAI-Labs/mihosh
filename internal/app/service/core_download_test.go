package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/stretchr/testify/require"
)

func testStableReleaseForPlatform(tag, goos, arch string) coreinfra.Release {
	platform := arch
	if arch == "amd64" {
		platform = "amd64-compatible"
	}
	ext := ".gz"
	if goos == "windows" {
		ext = ".zip"
	}
	name := fmt.Sprintf("mihomo-%s-%s-%s%s", goos, platform, tag, ext)
	return coreinfra.Release{
		Tag:         tag,
		PublishedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		FetchedAt:   time.Now().UTC(),
		Trusted:     true,
		Route:       "direct",
		Assets: []coreinfra.Asset{{
			Name: name,
			URL:  "https://github.com/MetaCubeX/mihomo/releases/download/" + tag + "/" + name,
			Size: 1024,
		}},
	}
}

func TestCoreReleasesUsesPersistentDiskCacheAndSupportsExplicitRefresh(t *testing.T) {
	if coreinfra.ValidateManagedPlatform(runtime.GOOS) != nil {
		t.Skip("managed download catalog unavailable")
	}
	newIsolatedService(t)
	upstreamHits := 0
	currentTag := "v1.20.0"

	newTestSvc := func() *CoreService {
		svc := NewCoreService()
		svc.releaseFetcher = func(_ context.Context, _ *config.Config, page int, goos, goarch string, _ func(coreinfra.Progress)) (coreinfra.ReleasePage, error) {
			upstreamHits++
			switch page {
			case 1:
				return coreinfra.ReleasePage{
					Page:     1,
					HasNext:  true,
					Releases: []coreinfra.Release{testStableReleaseForPlatform(currentTag, goos, goarch)},
				}, nil
			case 2:
				return coreinfra.ReleasePage{
					Page:     2,
					HasNext:  false,
					Releases: []coreinfra.Release{testStableReleaseForPlatform("v1.19.0", goos, goarch)},
				}, nil
			default:
				return coreinfra.ReleasePage{Page: page}, nil
			}
		}
		return svc
	}

	svc1 := newTestSvc()
	defer svc1.Close()

	// 1. First fetch for page 1 hits upstream once and populates disk cache.
	page1, err := svc1.Releases(context.Background(), 1, nil)
	require.NoError(t, err)
	require.Equal(t, 1, upstreamHits)
	require.Len(t, page1.Releases, 1)
	require.Equal(t, "v1.20.0", page1.Releases[0].Tag)

	// 2. Repeated calls on same service and a brand-new service instance hit disk cache (0 upstream requests).
	cachedAgain, err := svc1.Releases(context.Background(), 1, nil)
	require.NoError(t, err)
	require.Equal(t, 1, upstreamHits)
	require.Equal(t, "v1.20.0", cachedAgain.Releases[0].Tag)

	svc2 := newTestSvc()
	defer svc2.Close()
	cachedNewSession, err := svc2.Releases(context.Background(), 1, nil)
	require.NoError(t, err)
	require.Equal(t, 1, upstreamHits)
	require.Equal(t, "v1.20.0", cachedNewSession.Releases[0].Tag)

	// 3. Page 2 caches independently and survives across service instances.
	page2, err := svc2.Releases(context.Background(), 2, nil)
	require.NoError(t, err)
	require.Equal(t, 2, upstreamHits)
	require.Equal(t, "v1.19.0", page2.Releases[0].Tag)

	page2Cached, err := svc1.Releases(context.Background(), 2, nil)
	require.NoError(t, err)
	require.Equal(t, 2, upstreamHits)
	require.Equal(t, "v1.19.0", page2Cached.Releases[0].Tag)

	// 4. Explicit refresh bypasses cache, invalidates old page 2 cache, and persists updated page 1.
	currentTag = "v1.21.0"
	refreshed, err := svc2.RefreshReleases(context.Background(), 1, nil)
	require.NoError(t, err)
	require.Equal(t, 3, upstreamHits)
	require.Equal(t, "v1.21.0", refreshed.Releases[0].Tag)

	dir, err := releasePageCacheDir()
	require.NoError(t, err)
	_, err = os.Stat(releasePageCachePath(dir, runtime.GOOS, runtime.GOARCH, 2))
	require.True(t, os.IsNotExist(err), "stale page 2 cache should be cleared on explicit page 1 refresh")

	afterRefresh, err := svc1.Releases(context.Background(), 1, nil)
	require.NoError(t, err)
	require.Equal(t, 3, upstreamHits)
	require.Equal(t, "v1.21.0", afterRefresh.Releases[0].Tag)
}

func TestCoreReleasesIgnoresExpiredAndInvalidCacheEntries(t *testing.T) {
	if coreinfra.ValidateManagedPlatform(runtime.GOOS) != nil {
		t.Skip("managed download catalog unavailable")
	}
	newIsolatedService(t)
	upstreamHits := 0
	svc := NewCoreService()
	defer svc.Close()
	svc.releaseFetcher = func(_ context.Context, _ *config.Config, page int, goos, goarch string, _ func(coreinfra.Progress)) (coreinfra.ReleasePage, error) {
		upstreamHits++
		return coreinfra.ReleasePage{
			Page:     page,
			HasNext:  false,
			Releases: []coreinfra.Release{testStableReleaseForPlatform("v1.22.0", goos, goarch)},
		}, nil
	}

	dir, err := releasePageCacheDir()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0700))
	cachePath := releasePageCachePath(dir, runtime.GOOS, runtime.GOARCH, 1)

	// Expired cache triggers upstream fetch.
	expired := cachedReleasePage{
		FetchedAt: time.Now().UTC().Add(-(releasePageCacheTTL + time.Minute)),
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		Page: coreinfra.ReleasePage{
			Page:     1,
			Releases: []coreinfra.Release{testStableReleaseForPlatform("v1.18.0", runtime.GOOS, runtime.GOARCH)},
		},
	}
	raw, err := json.Marshal(expired)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(cachePath, raw, 0600))

	got, err := svc.Releases(context.Background(), 1, nil)
	require.NoError(t, err)
	require.Equal(t, 1, upstreamHits)
	require.Equal(t, "v1.22.0", got.Releases[0].Tag)

	// Prerelease injected into cache is rejected cleanly.
	badRelease := testStableReleaseForPlatform("v1.18.0", runtime.GOOS, runtime.GOARCH)
	badRelease.Prerelease = true
	tampered := cachedReleasePage{
		FetchedAt: time.Now().UTC(),
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		Page:      coreinfra.ReleasePage{Page: 1, Releases: []coreinfra.Release{badRelease}},
	}
	raw, err = json.Marshal(tampered)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(cachePath, raw, 0600))

	got, err = svc.Releases(context.Background(), 1, nil)
	require.NoError(t, err)
	require.Equal(t, 2, upstreamHits)
	require.Equal(t, "v1.22.0", got.Releases[0].Tag)
}

func TestMacOSManagedEntryPointsRequireExternalController(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS managed download policy")
	}
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	svc := NewCoreService()
	t.Cleanup(svc.Close)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	want := coreinfra.ValidateManagedPlatform("darwin").Error()
	_, err := svc.Releases(ctx, 1, nil)
	require.EqualError(t, err, want)
	_, err = svc.RefreshReleases(ctx, 1, nil)
	require.EqualError(t, err, want)
	_, err = svc.Release(ctx, "v1.19.33", nil)
	require.EqualError(t, err, want)
	require.EqualError(t, svc.Install(ctx, coreinfra.PinnedRelease(), nil), want)
	require.EqualError(t, svc.Setup(ctx, nil), want)
	require.EqualError(t, svc.Configure(), want)

	cacheDir, err := releasePageCacheDir()
	require.NoError(t, err)
	_, err = os.Stat(cacheDir)
	require.ErrorIs(t, err, os.ErrNotExist)

	require.True(t, saveCachedReleasePage(coreinfra.ReleasePage{Page: 1, FetchedAt: time.Now()}, runtime.GOOS, runtime.GOARCH))
	_, ok := CachedReleasePage(1)
	require.False(t, ok)
}

func TestDeleteVersionProtectsSelectedAndPendingVersions(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	ctx := context.Background()
	svc := NewCoreService()
	t.Cleanup(svc.Close)

	const selected, pending, previous, other = "v1.20.0", "v1.19.0", "v1.18.0", "alpha-abcdef0"
	require.NoError(t, config.Update(func(cfg *config.Config) error {
		cfg.Core.Mode = "external"
		cfg.Core.Version = selected
		cfg.Core.PendingVersion = pending
		cfg.Core.PreviousVersion = previous
		return nil
	}))

	paths := make(map[string]string)
	for _, version := range []string{selected, pending, previous, other} {
		path, err := coreinfra.BinaryPath(root, version, runtime.GOOS)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, []byte("fixture"), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(path), "installation.json"), []byte("{}"), 0600))
		paths[version] = path
	}
	versions := filepath.Dir(filepath.Dir(paths[previous]))
	stage, err := os.MkdirTemp(versions, ".remove-")
	require.NoError(t, err)
	require.NoError(t, os.Rename(filepath.Dir(paths[previous]), filepath.Join(stage, previous)))
	stale, err := os.MkdirTemp(versions, ".remove-")
	require.NoError(t, err)
	staleVersion := filepath.Join(stale, "v1.16.0")
	require.NoError(t, os.Mkdir(staleVersion, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(staleVersion, filepath.Base(paths[previous])), []byte("fixture"), 0700))
	for _, version := range []string{"../v1.20.0", selected, pending} {
		require.Error(t, svc.DeleteVersion(ctx, version), version)
	}
	require.ErrorIs(t, svc.DeleteVersion(ctx, "v1.1.0"), os.ErrNotExist)
	require.FileExists(t, paths[previous])
	require.NoDirExists(t, stage)
	require.NoDirExists(t, stale)
	require.NoError(t, svc.DeleteVersion(ctx, previous))
	require.NoDirExists(t, filepath.Dir(paths[previous]))
	require.NoError(t, svc.DeleteVersion(ctx, other))
	require.NoDirExists(t, filepath.Dir(paths[other]))
	require.FileExists(t, paths[selected])
	require.FileExists(t, paths[pending])
	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, selected, cfg.Core.Version)
	require.Equal(t, pending, cfg.Core.PendingVersion)
	require.Empty(t, cfg.Core.PreviousVersion)
}
