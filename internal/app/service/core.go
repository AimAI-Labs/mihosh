package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/host"
)

// CoreService serializes mutations and owns only the child it started.
// One instance is shared by all Core page commands for the TUI's lifetime.
type CoreService struct {
	daemon         bool
	services       host.Services
	network        host.Network
	startGuard     func(string) error
	failure        error
	closeErr       error
	endpoint       config.MihomoEndpoint
	control        *http.Server
	controlOwner   coreOwner
	controlCleanup func()
	ownerEvents    chan string
	lifetime       context.Context
	shutdown       context.CancelFunc
	releaseLock    func()
	logs           coreinfra.LogBuffer
	logging        atomic.Bool
	processLogs    atomic.Bool
	releaseJob     func()
	releaseFetcher func(ctx context.Context, cfg *config.Config, page int, goos, goarch string, notify func(coreinfra.Progress)) (coreinfra.ReleasePage, error)
	executableMu   sync.Mutex
	executable     struct {
		controller string
		path       string
		expires    time.Time
	}
	mu      sync.Mutex
	geoMu   sync.Mutex
	process *exec.Cmd
	done    chan error
	stop    context.CancelFunc
}

type CoreStatus = coreinfra.Status

func NewCoreService() *CoreService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &CoreService{lifetime: ctx, shutdown: cancel, ownerEvents: make(chan string, 1), network: host.NewNetwork()}
	s.startGuard = func(root string) error { return startNetworkGuard(root, s.daemon) }
	return s
}
func loadCoreConfig() (*config.Config, error) {
	cfg, err := config.Load()
	if errors.Is(err, config.ErrConfigNotFound) {
		c := config.DefaultConfig
		return &c, nil
	}
	return cfg, err
}
func (s *CoreService) Status() (CoreStatus, error) {
	return s.status(true)
}

// StatusSummary skips downloading proxy data when the caller only needs runtime status.
func (s *CoreService) StatusSummary() (CoreStatus, error) {
	return s.status(false)
}

func (s *CoreService) status(includeNodes bool) (CoreStatus, error) {
	cfg, err := loadCoreConfig()
	if err != nil {
		return CoreStatus{}, err
	}
	root, err := config.GetConfigDir()
	if err != nil {
		return CoreStatus{}, err
	}
	state := CoreStatus{Mode: cfg.Core.Mode, Version: cfg.Core.Version, Installed: []string{}}
	endpoint := config.ResolveMihomoEndpoint()
	state.Controller, state.MixedPort = endpoint.ExternalController, endpoint.MixedPort
	if path, e := config.GetMihomoConfigPath(); e == nil {
		state.ConfigPath = path
	}
	if state.Mode == "managed" && state.Version != "" {
		state.BinaryPath, _ = coreinfra.BinaryPath(root, state.Version, runtime.GOOS)
	} else if state.Mode != "managed" {
		state.BinaryPath = s.externalExecutable(endpoint.ExternalController)
	}
	state.Runtime = cfg.Core.Runtime
	if state.Runtime == "" {
		state.Runtime = "session"
	}
	state.SystemProxy = cfg.Core.SystemProxy
	state.TUN = cfg.Core.TUN
	state.ShellProxy = cfg.ShellProxy
	_, journalErr := os.Stat(filepath.Join(root, "runtime", "network-recovery.json"))
	state.RecoveryPending = journalErr == nil
	if state.Mode == "managed" {
		state.ServiceUnit = host.ManagedServiceUnit(root)
	}

	// Hold s.mu only for in-memory process reaping and service manager lookup;
	// keep slow subprocess (systemctl) and HTTP probes outside s.mu so polling
	// cannot cause spurious "another core operation is active" failures.
	s.mu.Lock()
	var svcManager host.Services
	if state.ServiceUnit != "" || state.Runtime == "service" {
		svcManager = s.serviceManager(root)
	}
	if s.process != nil {
		select {
		case <-s.done:
			s.failure = errors.New("managed core exited unexpectedly")
			if err = s.stopLocked(); err != nil {
				s.mu.Unlock()
				return state, err
			}
		default:
			state.Running = true
		}
	}
	s.mu.Unlock()

	if svcManager != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		service, serviceErr := svcManager.Status(ctx)
		cancel()
		state.ServiceInstalled = service.Installed
		state.ServiceRunning = service.Running
		state.AutoStart = service.Enabled
		if serviceErr != nil {
			state.ServiceError = serviceErr.Error()
			if state.Runtime == "service" {
				return state, serviceErr
			}
		}
	}
	if state.Mode == "" {
		state.Mode = "external"
	}
	entries, _ := os.ReadDir(filepath.Join(root, "core", "versions"))
	for _, entry := range entries {
		if entry.IsDir() {
			path, err := coreinfra.BinaryPath(root, entry.Name(), runtime.GOOS)
			if err == nil {
				if _, err = os.Stat(path); err == nil {
					state.Installed = append(state.Installed, entry.Name())
				}
			}
		}
	}
	if state.Mode == "managed" {
		client := api.NewClient(endpoint, 500)
		if !state.Running {
			lock := filepath.Join(root, "runtime", "process.lock")
			if _, err := os.Stat(lock); err == nil {
				unlock, lockErr := coreinfra.LockRuntime(lock)
				if lockErr == nil {
					unlock()
				} else {
					_, e := client.GetVersion()
					state.Running = e == nil
				}
			}
		}
		if state.Running && includeNodes {
			if proxies, e := client.GetProxies(); e == nil {
				state.HasNodes = hasProxyNodes(proxies)
			}
		}
	}
	state.RecoveryPending = state.RecoveryPending && !state.Running
	return state, nil
}

func (s *CoreService) externalExecutable(controller string) string {
	s.executableMu.Lock()
	defer s.executableMu.Unlock()
	if s.executable.controller != controller || time.Now().After(s.executable.expires) {
		s.executable.controller = controller
		s.executable.path = host.LocalCoreExecutable(controller)
		s.executable.expires = time.Now().Add(2 * time.Second)
	}
	return s.executable.path
}

func hasProxyNodes(proxies map[string]model.Proxy) bool {
	for name, p := range proxies {
		if len(p.All) == 0 && name != "DIRECT" && name != "REJECT" && name != "REJECT-DROP" && name != "PASS" && name != "COMPATIBLE" {
			return true
		}
	}
	return false
}

// The caller holds s.mu. An inactive session must prove there is no other runtime
// owner before changing the active target or version.
func (s *CoreService) lockCoreMutation(root string) (func(), error) {
	dir := filepath.Join(root, "runtime")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	releaseConfig, err := coreinfra.LockRuntime(filepath.Join(dir, "config.lock"))
	if err != nil {
		return nil, err
	}
	if s.process != nil {
		select {
		case <-s.done:
			if err := s.stopLocked(); err != nil {
				releaseConfig()
				return nil, err
			}
		default:
			return releaseConfig, nil
		}
	}
	releaseProcess, err := coreinfra.LockRuntime(filepath.Join(dir, "process.lock"))
	if err != nil {
		releaseConfig()
		return nil, err
	}
	return func() { releaseProcess(); releaseConfig() }, nil
}
func (s *CoreService) operationContext(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	unregister := context.AfterFunc(s.lifetime, cancel)
	return ctx, func() { unregister(); cancel() }
}
func (s *CoreService) Close() {
	s.shutdown()
	s.geoMu.Lock()
	s.geoMu.Unlock() //nolint:staticcheck // SA2001: wait for any in-flight GEO update to release geoMu after shutdown
	s.mu.Lock()
	if err := s.stopLocked(); err != nil {
		s.failure = errors.Join(s.failure, err)
		s.closeErr = err
	}
	cleanup := s.controlCleanup
	s.mu.Unlock()
	if cleanup != nil {
		cleanup()
	}
}

// CloseError reports the network cleanup result from the owned session core.
func (s *CoreService) CloseError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeErr
}
