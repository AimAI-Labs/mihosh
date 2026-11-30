package service

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	coreinfra "github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/host"
)

var ErrUnlockLocalCore = errors.New("unlock batch requires a local Mihomo binary and configuration")

const MaxUnlockBatchNodes = coreinfra.MaxUnlockBatchNodes

func UnlockBatchNodes(ctx context.Context, client *Client) ([]model.UnlockNode, error) {
	if client == nil || client.ReadOnly() {
		return nil, ErrUnlockLocalCore
	}
	proxies, err := client.GetProxiesContext(ctx)
	if err != nil {
		return nil, err
	}
	providers, err := client.GetProxyProviderNodes(ctx)
	if err != nil && !errors.Is(err, api.ErrProvidersUnsupported) {
		return nil, err
	}
	var nodes []model.UnlockNode
	for name, proxy := range proxies {
		if proxy.Provider == "" && len(proxy.All) == 0 && name != "GLOBAL" && !IsChainBuiltInProxy(name) {
			nodes = append(nodes, model.UnlockNode{Name: name})
		}
	}
	for provider, proxies := range providers {
		for _, name := range proxies {
			if name != "" && !IsChainBuiltInProxy(name) {
				nodes = append(nodes, model.UnlockNode{Name: name, Provider: provider})
			}
		}
	}
	slices.SortFunc(nodes, func(a, b model.UnlockNode) int {
		if order := strings.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return strings.Compare(a.Provider, b.Provider)
	})
	return slices.Compact(nodes), nil
}

// StartUnlockBatch opens an isolated loopback proxy for each selected node until ctx is canceled.
func StartUnlockBatch(ctx context.Context, client *Client, nodes []model.UnlockNode) ([]string, error) {
	if client == nil || client.ReadOnly() {
		return nil, ErrUnlockLocalCore
	}
	cfg, err := loadCoreConfig()
	if err != nil {
		return nil, ErrUnlockLocalCore
	}
	target := config.ResolveMihomoTarget(cfg)
	controller := client.EndpointSnapshot().ExternalController
	if target.ConfigPath == "" || api.ControllerHTTPURL(controller) != api.ControllerHTTPURL(target.Endpoint.ExternalController) {
		return nil, ErrUnlockLocalCore
	}
	var binary string
	if cfg.Core.Mode == "managed" {
		if root, err := config.GetConfigDir(); err == nil {
			binary, _ = coreinfra.BinaryPath(root, cfg.Core.Version, runtime.GOOS)
		}
	} else {
		binary = host.LocalCoreExecutable(controller)
	}
	if binary == "" {
		return nil, ErrUnlockLocalCore
	}
	active, err := config.ReadMihomoYAML(target.ConfigPath)
	if err != nil {
		return nil, ErrUnlockLocalCore
	}
	return coreinfra.StartUnlockProxies(ctx, binary, filepath.Dir(target.ConfigPath), active, nodes)
}
