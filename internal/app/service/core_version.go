package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"golang.org/x/mod/semver"
)

func (s *CoreService) ActivateVersion(ctx context.Context, version string) error {
	if forwarded, err := s.forward(ctx, "activate", version); forwarded {
		return err
	}
	return s.activateVersion(ctx, version, false)
}
func (s *CoreService) UpgradeVersion(ctx context.Context, version string) error {
	if forwarded, err := s.forward(ctx, "upgrade", version); forwarded {
		return err
	}
	return s.activateVersion(ctx, version, true)
}

func (s *CoreService) activateVersion(ctx context.Context, version string, upgrade bool) error {
	ctx, cancelOperation := s.operationContext(ctx)
	defer cancelOperation()
	if !s.mu.TryLock() {
		return errors.New("another core operation is active")
	}
	defer s.mu.Unlock()
	rootForLock, lockErr := config.GetConfigDir()
	if lockErr != nil {
		return lockErr
	}
	releaseMutation, lockErr := s.lockCoreMutation(rootForLock)
	if lockErr != nil {
		return lockErr
	}
	defer releaseMutation()

	cfg, err := loadCoreConfig()
	if err != nil {
		return err
	}
	if version == "" {
		version = cfg.Core.PreviousVersion
	}
	root, err := config.GetConfigDir()
	if err != nil {
		return err
	}
	binary, err := coreinfra.BinaryPath(root, version, runtime.GOOS)
	if err != nil {
		return err
	}
	if _, err = os.Stat(binary); err != nil {
		return err
	}
	old := cfg.Core
	if upgrade && old.Version != "" && semver.Compare(version, old.Version) < 0 {
		return errors.New("upgrade metadata is older than the selected version; use explicit activation or rollback")
	}
	if version == old.Version {
		return nil
	}
	validationCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	output := &coreinfra.LogBuffer{}
	command := exec.CommandContext(validationCtx, binary, "-v")
	command.Stdout = output
	command.Stderr = output
	coreinfra.ConfigureProcess(command)
	if err = command.Run(); err != nil || !strings.Contains(" "+output.String()+" ", " "+version+" ") {
		return errors.New("candidate executable version check failed")
	}
	if path, e := config.ManagedMihomoConfigPath(); e == nil {
		if _, e = os.Stat(path); e == nil {
			command = exec.CommandContext(validationCtx, binary, "-t", "-d", filepath.Dir(path), "-f", path)
			coreinfra.ConfigureProcess(command)
			if err = command.Run(); err != nil {
				return errors.New("candidate core configuration validation failed")
			}
		}
	}
	return s.replaceCore(ctx, &versionReplacement{previous: old, version: version})
}

// DeleteVersion removes one installed, inactive managed binary and its metadata.
func (s *CoreService) DeleteVersion(ctx context.Context, version string) error {
	if !s.mu.TryLock() {
		return errors.New("another core operation is active")
	}
	defer s.mu.Unlock()
	root, err := config.GetConfigDir()
	if err != nil {
		return err
	}
	binary, err := coreinfra.BinaryPath(root, version, runtime.GOOS)
	if err != nil {
		return err
	}
	runtimeDir := filepath.Join(root, "runtime")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return err
	}
	unlockConfig, err := coreinfra.LockRuntime(filepath.Join(runtimeDir, "config.lock"))
	if err != nil {
		return err
	}
	defer unlockConfig()

	installed := filepath.Dir(binary)
	// Refuse symlinked version stores and version directories.
	versionsDir := filepath.Dir(installed)
	for _, dir := range []string{filepath.Dir(versionsDir), versionsDir} {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("managed core version path is not a directory")
		}
	}
	unlockInstall, err := coreinfra.LockRuntime(filepath.Join(root, "core", "install.lock"))
	if err != nil {
		return err
	}
	defer unlockInstall()

	// Move the installation out of the version list in one rename. If updating
	// the rollback target fails, restore the complete installation.
	var staging string
	var rollback bool
	err = config.WithLockedConfig(func(cfg *config.Config) error {
		if err := recoverVersionRemovals(root, cfg); err != nil {
			return err
		}
		if version == cfg.Core.Version || version == cfg.Core.PendingVersion {
			return errors.New("the selected core version and any pending recovery version are protected")
		}
		info, err := os.Lstat(installed)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("managed core version path is not a directory")
		}
		info, err = os.Lstat(binary)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("managed core binary is not a regular file")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		staging, err = os.MkdirTemp(versionsDir, ".remove-")
		if err != nil {
			return err
		}
		rollback = cfg.Core.PreviousVersion == version
		return os.Rename(installed, filepath.Join(staging, version))
	})
	if err != nil {
		if staging != "" {
			_ = os.Remove(staging)
		}
		return err
	}
	if rollback {
		err = config.Update(func(cfg *config.Config) error {
			if cfg.Core.PreviousVersion == version {
				cfg.Core.PreviousVersion = ""
			}
			return nil
		})
		if err != nil {
			if restoreErr := os.Rename(filepath.Join(staging, version), installed); restoreErr != nil {
				return errors.Join(err, restoreErr)
			}
			_ = os.Remove(staging)
			return err
		}
	}
	return os.RemoveAll(staging)
}

// recoverVersionRemovals runs while the install lock is held. A staged copy
// still named in configuration may be the only retained rollback binary.
func recoverVersionRemovals(root string, cfg *config.Config) error {
	versions := filepath.Join(root, "core", "versions")
	entries, err := os.ReadDir(versions)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), ".remove-") {
			continue
		}
		stage := filepath.Join(versions, entry.Name())
		children, err := os.ReadDir(stage)
		if err != nil {
			return err
		}
		if len(children) == 1 && children[0].IsDir() {
			version := children[0].Name()
			binary, err := coreinfra.BinaryPath(root, version, runtime.GOOS)
			if err != nil {
				continue
			}
			stagedVersion := filepath.Join(stage, version)
			binInfo, err := os.Lstat(filepath.Join(stagedVersion, filepath.Base(binary)))
			if err != nil || !binInfo.Mode().IsRegular() {
				continue
			}
			if version == cfg.Core.Version || version == cfg.Core.PendingVersion || version == cfg.Core.PreviousVersion {
				installed := filepath.Dir(binary)
				if _, err := os.Lstat(installed); os.IsNotExist(err) {
					if err := os.Rename(stagedVersion, installed); err != nil {
						return err
					}
				} else if info, err := os.Lstat(binary); err != nil || !info.Mode().IsRegular() {
					continue
				}
			}
		} else if len(children) != 0 {
			continue
		}
		if err := os.RemoveAll(stage); err != nil {
			return err
		}
	}
	return nil
}

type versionReplacement struct {
	previous config.CoreConfig
	version  string
	running  bool
	applied  bool
}

func (c *versionReplacement) apply(running bool) error {
	c.running = running
	pending := ""
	if running {
		pending = c.previous.Version
	}
	err := config.Update(func(latest *config.Config) error {
		latest.Core.Version = c.version
		latest.Core.PreviousVersion = c.previous.Version
		latest.Core.PendingVersion = pending
		return nil
	})
	c.applied = err == nil
	return err
}

func (c *versionReplacement) commit() error {
	if !c.running {
		return nil
	}
	return config.Update(func(latest *config.Config) error { latest.Core.PendingVersion = ""; return nil })
}

func (c *versionReplacement) restore() error {
	if !c.applied {
		return nil
	}
	return config.Update(func(latest *config.Config) error {
		latest.Core.Version = c.previous.Version
		latest.Core.PreviousVersion = c.previous.PreviousVersion
		latest.Core.PendingVersion = c.previous.PendingVersion
		return nil
	})
}
