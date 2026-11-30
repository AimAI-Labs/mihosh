package api

import (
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

func (c *Client) GetProviders(kind model.ProviderKind) ([]model.Provider, error) {
	path, err := providersPath(kind)
	if err != nil {
		return nil, err
	}
	data, err := c.DoRequest(http.MethodGet, path, nil)
	if err != nil {
		var status *APIError
		if errors.As(err, &status) && (status.StatusCode == http.StatusNotFound || status.StatusCode == http.StatusNotImplemented) {
			return nil, ErrProvidersUnsupported
		}
		return nil, err
	}
	var payload struct {
		Providers *map[string]struct {
			Vehicle   string     `json:"vehicleType"`
			UpdatedAt time.Time  `json:"updatedAt"`
			Proxies   []struct{} `json:"proxies"`
			RuleCount int        `json:"ruleCount"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	if payload.Providers == nil {
		return nil, errors.New("missing provider list")
	}
	items := make([]model.Provider, 0, len(*payload.Providers))
	for name, p := range *payload.Providers {
		count := p.RuleCount
		if kind == model.ProxyProvider {
			count = len(p.Proxies)
		}
		items = append(items, model.Provider{Name: name, Vehicle: p.Vehicle, Count: count, UpdatedAt: p.UpdatedAt})
	}
	slices.SortFunc(items, func(a, b model.Provider) int { return strings.Compare(a.Name, b.Name) })
	return items, nil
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
