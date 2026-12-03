package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
)

var ErrConfigBusy = errors.New("application configuration is busy")

// Update applies a field-scoped mutation to freshly loaded configuration. Callbacks
// must not call other config functions; the configuration mutex is held throughout.
func Update(change func(*Config) error) error {
	return WithLockedConfig(func(cfg *Config) error {
		if err := change(cfg); err != nil {
			return err
		}
		return saveLocked(cfg)
	})
}

// WithLockedConfig runs an operation against fresh configuration while holding its locks.
// Use Update to persist changes to configuration fields.
func WithLockedConfig(run func(*Config) error) error {
	return withConfigLock(func() error {
		cfg, err := loadOrDefaultLocked()
		if err != nil {
			return err
		}
		return run(cfg)
	})
}

func withConfigLock(run func() error) error {
	mu.Lock()
	defer mu.Unlock()
	unlock, err := lockAppConfig()
	if err != nil {
		return err
	}
	defer unlock()
	return run()
}

func lockAppConfig() (func(), error) {
	root, err := GetConfigDir()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return func() {}, recoverProfileRestore(root)
	}
	deadline := time.Now().Add(time.Second)
	for {
		release, err := lockAppConfigFile(filepath.Join(root, ".config.lock"))
		if err == nil {
			if err := recoverProfileRestore(root); err != nil {
				release()
				return nil, err
			}
			return release, nil
		}
		if !errors.Is(err, coreinfra.ErrRuntimeLocked) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: %v", ErrConfigBusy, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
