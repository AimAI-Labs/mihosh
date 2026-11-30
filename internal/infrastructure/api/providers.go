package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

var ErrProvidersUnsupported = errors.New("provider API unavailable on this core")

type providerResponse struct {
	Vehicle   string    `json:"vehicleType"`
	UpdatedAt time.Time `json:"updatedAt"`
	Proxies   []struct {
		Name string `json:"name"`
	} `json:"proxies"`
	RuleCount int `json:"ruleCount"`
}

func (c *Client) GetProviders(kind model.ProviderKind) ([]model.Provider, error) {
	providers, err := c.getProviders(context.Background(), kind)
	if err != nil {
		return nil, err
	}
	items := make([]model.Provider, 0, len(providers))
	for name, p := range providers {
		count := p.RuleCount
		if kind == model.ProxyProvider {
			count = len(p.Proxies)
		}
		items = append(items, model.Provider{Name: name, Vehicle: p.Vehicle, Count: count, UpdatedAt: p.UpdatedAt})
	}
	slices.SortFunc(items, func(a, b model.Provider) int { return strings.Compare(a.Name, b.Name) })
	return items, nil
}

func (c *Client) GetProxyProviderNodes(ctx context.Context) (map[string][]string, error) {
	providers, err := c.getProviders(ctx, model.ProxyProvider)
	if err != nil {
		return nil, err
	}
	nodes := make(map[string][]string, len(providers))
	for name, p := range providers {
		if strings.EqualFold(p.Vehicle, "Compatible") {
			continue
		}
		for _, proxy := range p.Proxies {
			nodes[name] = append(nodes[name], proxy.Name)
		}
	}
	return nodes, nil
}

func (c *Client) getProviders(ctx context.Context, kind model.ProviderKind) (map[string]providerResponse, error) {
	path, err := providersPath(kind)
	if err != nil {
		return nil, err
	}
	data, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		var status *APIError
		if errors.As(err, &status) && (status.StatusCode == http.StatusNotFound || status.StatusCode == http.StatusNotImplemented) {
			return nil, ErrProvidersUnsupported
		}
		return nil, err
	}
	var payload struct {
		Providers *map[string]providerResponse `json:"providers"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	if payload.Providers == nil {
		return nil, errors.New("missing provider list")
	}
	return *payload.Providers, nil
}

func (c *Client) RefreshProvider(kind model.ProviderKind, name string) error {
	path, err := providersPath(kind)
	if err != nil {
		return err
	}
	if !validProviderName(name) {
		return errors.New("invalid provider name")
	}
	_, err = c.DoRequest(http.MethodPut, path+"/"+url.PathEscape(name), nil)
	return err
}

func (c *Client) CheckProxyProvider(name string) error {
	if !validProviderName(name) {
		return errors.New("invalid provider name")
	}
	_, err := c.DoRequest(http.MethodGet, "/providers/proxies/"+url.PathEscape(name)+"/healthcheck", nil)
	return err
}

func validProviderName(name string) bool { return name != "" && name != "." && name != ".." }

func providersPath(kind model.ProviderKind) (string, error) {
	switch kind {
	case model.ProxyProvider, model.RuleProvider:
		return "/providers/" + string(kind), nil
	default:
		return "", fmt.Errorf("unknown provider kind: %q", kind)
	}
}
