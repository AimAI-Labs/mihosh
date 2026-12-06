package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
)

// lockExternalConfig serializes the full read, application and rollback across
// Mihosh processes, including callers that use different symlinks to the file.
func lockExternalConfig(ctx context.Context, path string) (string, func(), error) {
	resolved, err := filepath.EvalSymlinks(path)
	if os.IsNotExist(err) {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return "", nil, errors.New("external configuration has an unresolved target")
		}
		var dir string
		dir, err = filepath.EvalSymlinks(filepath.Dir(path))
		resolved = filepath.Join(dir, filepath.Base(path))
	}
	if err != nil {
		return "", nil, err
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return "", nil, errors.New("external configuration locking is unavailable on this platform")
	}
	lockPath := filepath.Join(filepath.Dir(resolved), "."+filepath.Base(resolved)+".mihosh-apply.lock")
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return "", nil, errors.Join(coreinfra.ErrRuntimeLocked, err)
		}
		unlock, err := coreinfra.LockRuntime(lockPath)
		if !errors.Is(err, coreinfra.ErrRuntimeLocked) {
			return resolved, unlock, err
		}
		select {
		case <-ctx.Done():
			return "", nil, errors.Join(err, ctx.Err())
		case <-ticker.C:
		}
	}
}

type externalConfigChange struct {
	path    string
	old     []byte
	existed bool
	next    []byte
}

func (c externalConfigChange) write() (string, error) {
	backup, err := profile.BackupConfig(c.path)
	if err != nil {
		return "", err
	}
	return backup, profile.WriteFinal(c.path, c.next)
}

func (c externalConfigChange) restore() error {
	current, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, c.next) {
		return errors.New("external configuration changed during rollback")
	}
	return restoreConfigFile(c.path, c.existed, c.old)
}

type externalReloadResult struct {
	applied, restarted, needsRestart bool
}

func reloadExternalConfig(ctx context.Context, client *api.Client, path string, restartNeeded, allowOffline bool, restart func() error) (externalReloadResult, error) {
	if client == nil {
		return externalReloadResult{needsRestart: true}, nil
	}
	if restartNeeded && restart != nil {
		if err := ctx.Err(); err != nil {
			return externalReloadResult{}, err
		}
		var readyClient *api.Client
		if !allowOffline {
			raw, err := os.ReadFile(path)
			if err != nil {
				return externalReloadResult{}, err
			}
			controller, secret, _ := controllerIdentityFromYAML(raw)
			if controller == "" {
				return externalReloadResult{}, errors.New("candidate has no controller to verify after restart")
			}
			readyClient = api.NewClient(config.MihomoEndpoint{ExternalController: controller, Secret: secret}, 500)
			if api.ControllerHTTPURL(controller) != api.ControllerHTTPURL(client.EndpointSnapshot().ExternalController) &&
				externalControllerReady(ctx, readyClient) {
				return externalReloadResult{}, errors.New("candidate controller is already responding before restart")
			}
		}
		if err := restart(); err == nil {
			result := externalReloadResult{restarted: true}
			if readyClient != nil {
				if err := waitExternalController(ctx, readyClient); err != nil {
					return result, err
				}
			}
			result.applied = true
			return result, nil
		} else if readyClient != nil {
			return externalReloadResult{}, err
		}
	}
	if err := client.ReloadConfig(path); err != nil {
		var transport *url.Error
		if allowOffline && errors.As(err, &transport) {
			return externalReloadResult{needsRestart: true}, nil
		}
		return externalReloadResult{}, err
	}
	return externalReloadResult{applied: true, needsRestart: restartNeeded}, nil
}

func externalControllerReady(ctx context.Context, client *api.Client) bool {
	info, err := client.GetVersionContext(ctx)
	return err == nil && info.Version != ""
}

func waitExternalController(ctx context.Context, client *api.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for !externalControllerReady(ctx, client) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("external controller did not become ready after restart: %w", ctx.Err())
		case <-ticker.C:
		}
	}
	return nil
}
