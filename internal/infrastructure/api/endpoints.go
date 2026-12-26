package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
)

// GetProxies 获取所有代理信息
func (c *Client) GetProxies() (map[string]model.Proxy, error) {
	return c.GetProxiesContext(context.Background())
}

func (c *Client) GetProxiesContext(ctx context.Context) (map[string]model.Proxy, error) {
	data, err := c.doRequest(ctx, "GET", "/proxies", nil)
	if err != nil {
		return nil, err
	}

	var resp model.ProxiesResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}

	return resp.Proxies, nil
}

// GetProxy 获取指定代理信息
func (c *Client) GetProxy(name string) (*model.Proxy, error) {
	data, err := c.DoRequest("GET", "/proxies/"+url.PathEscape(name), nil)
	if err != nil {
		return nil, err
	}

	var proxy model.Proxy
	if err := json.Unmarshal(data, &proxy); err != nil {
		return nil, err
	}

	return &proxy, nil
}

// ErrUnfixUnsupported indicates the connected controller does not expose DELETE /proxies/{group}.
var ErrUnfixUnsupported = errors.New("controller does not support DELETE /proxies/{group}")

// SelectProxy 选择代理节点
func (c *Client) SelectProxy(group, proxy string) error {
	req := model.SelectProxyRequest{Name: proxy}
	_, err := c.DoRequest("PUT", "/proxies/"+url.PathEscape(group), req)
	return err
}

// UnfixProxy clears a fixed node selection on an automatic policy group via DELETE /proxies/{group}.
func (c *Client) UnfixProxy(group string) error {
	if strings.TrimSpace(group) == "" {
		return fmt.Errorf("group name is required")
	}
	_, err := c.DoRequest(http.MethodDelete, "/proxies/"+url.PathEscape(group), nil)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusMethodNotAllowed) {
			return fmt.Errorf("%w: %s", ErrUnfixUnsupported, apiErr.Status)
		}
		return err
	}
	return nil
}

// TestProxyDelay 测试单个代理延迟
func (c *Client) TestProxyDelay(name, testURL string, timeout int) (int, error) {
	return c.TestProxyDelayContext(context.Background(), name, testURL, timeout)
}

func (c *Client) TestProxyDelayContext(ctx context.Context, name, testURL string, timeout int) (int, error) {
	path := fmt.Sprintf("/proxies/%s/delay?url=%s&timeout=%d",
		url.PathEscape(name), url.QueryEscape(testURL), timeout)
	data, err := c.requestDelay(ctx, path, timeout)
	if err != nil {
		return 0, err
	}

	var resp model.DelayTestResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return 0, err
	}

	return resp.Delay, nil
}

// TestGroupDelay 测试策略组内所有节点延迟
func (c *Client) TestGroupDelay(group, testURL string, timeout int) error {
	path := fmt.Sprintf("/group/%s/delay?url=%s&timeout=%d",
		url.PathEscape(group), url.QueryEscape(testURL), timeout)
	_, err := c.requestDelay(context.Background(), path, timeout)
	return err
}

func (c *Client) requestDelay(ctx context.Context, path string, timeout int) ([]byte, error) {
	snapshot := c.Snapshot()
	client := *snapshot.httpClient
	budget := time.Duration(timeout)*time.Millisecond + 2*time.Second
	if client.Timeout > 0 && client.Timeout < budget {
		client.Timeout = budget
	}
	snapshot.httpClient = &client
	return snapshot.doRequest(ctx, "GET", path, nil)
}

// GetGroups 获取所有策略组，返回策略组map和按配置文件顺序排列的组名列表
func (c *Client) GetGroups() (map[string]model.Group, []string, error) {
	proxies, err := c.GetProxies()
	if err != nil {
		return nil, nil, err
	}

	groups, orderedNames := model.ProxySnapshot(proxies).Groups()
	return groups, orderedNames, nil
}

// 大快照中反复扩容会复制整条元数据。字段出现次数仅作容量提示，
// 解析和校验仍由 encoding/json 完成，缺失、null 和空数组保持各自语义。
func decodeSnapshot(data []byte, dest any) error {
	switch v := dest.(type) {
	case *model.ConnectionsResponse:
		return decodeList(data, v, &v.Connections, `"id":`, 128, maxControllerSnapshot/512)
	case *ConnectionsData:
		return decodeList(data, v, &v.Connections, `"id":`, 128, maxControllerSnapshot/512)
	case *model.RulesResponse:
		return decodeList(data, v, &v.Rules, `"payload":`, 32, maxControllerSnapshot/64)
	default:
		return json.Unmarshal(data, dest)
	}
}

func decodeList[T any](data []byte, dest any, rows *[]T, key string, minBytes, maxRows int) error {
	// 不信任重复或嵌套字段，预分配同时受消息长度与总行数约束。
	if len(data) >= 4096 {
		if n := min(bytes.Count(data, []byte(key)), len(data)/minBytes, maxRows); n > 0 {
			*rows = make([]T, 0, n)
		}
	}
	err := json.Unmarshal(data, dest)
	// 显式 [] 会由 json.Unmarshal 替换为容量为零的非 nil 切片。
	if len(*rows) == 0 && cap(*rows) > 0 {
		*rows = nil
	} else if cap(*rows) > max(64, 4*len(*rows)) {
		// 丢弃嵌套同名字段造成的过大估计，防止小快照长期持有大数组。
		*rows = slices.Clone(*rows)
	}
	return err
}

// GetConnections 获取连接信息
func (c *Client) GetConnections() (*model.ConnectionsResponse, error) {
	return c.GetConnectionsContext(context.Background())
}

func (c *Client) GetConnectionsContext(ctx context.Context) (*model.ConnectionsResponse, error) {
	data, err := c.doRequest(ctx, "GET", "/connections", nil)
	if err != nil {
		return nil, err
	}

	var resp model.ConnectionsResponse
	if err := decodeSnapshot(data, &resp); err != nil {
		return nil, err
	}

	return &resp, nil
}

// CloseConnection 关闭指定连接
func (c *Client) CloseConnection(id string) error {
	return c.CloseConnectionContext(context.Background(), id)
}

func (c *Client) CloseConnectionContext(ctx context.Context, id string) error {
	_, err := c.doRequest(ctx, "DELETE", "/connections/"+url.PathEscape(id), nil)
	return err
}

// CloseAllConnections 关闭所有连接
func (c *Client) CloseAllConnections() error {
	_, err := c.DoRequest("DELETE", "/connections", nil)
	return err
}

// GetMemory 获取内存使用信息
func (c *Client) GetMemory() (*model.MemoryResponse, error) {
	httpResp, err := c.doRawRequest(context.Background(), "GET", "/memory", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = httpResp.Body.Close() }()

	var mem model.MemoryResponse
	bounded := &io.LimitedReader{R: httpResp.Body, N: maxControllerMemory + 1}
	err = json.NewDecoder(bounded).Decode(&mem)
	if bounded.N == 0 {
		return nil, ErrResponseTooLarge
	}
	if err != nil {
		return nil, err
	}

	return &mem, nil
}

// GetRules 获取规则列表
func (c *Client) GetRules() (*model.RulesResponse, error) {
	data, err := c.DoRequest("GET", "/rules", nil)
	if err != nil {
		return nil, err
	}

	var resp model.RulesResponse
	if err := decodeSnapshot(data, &resp); err != nil {
		return nil, err
	}

	return &resp, nil
}

// ErrRuleDisableUnsupported indicates the connected controller does not expose PATCH /rules/disable.
var ErrRuleDisableUnsupported = errors.New("controller does not support PATCH /rules/disable")

// DisableRules temporarily enables or disables indexed rules in Mihomo runtime memory.
func (c *Client) DisableRules(disabled map[int]bool) error {
	if len(disabled) == 0 {
		return fmt.Errorf("at least one rule index is required")
	}
	payload := make(map[string]bool, len(disabled))
	for idx, off := range disabled {
		if idx < 0 {
			return fmt.Errorf("invalid negative rule index: %d", idx)
		}
		payload[strconv.Itoa(idx)] = off
	}
	_, err := c.DoRequest(http.MethodPatch, "/rules/disable", payload)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusMethodNotAllowed) {
			return fmt.Errorf("%w: %s", ErrRuleDisableUnsupported, apiErr.Status)
		}
		return err
	}
	return nil
}

// ReloadConfig 通知 mihomo 核心重新加载配置文件
func (c *Client) ReloadConfig(configPath string) error {
	// 无论 configPath 是什么，传递 path: "" 让 mihomo 重新加载其启动时的配置文件。
	// 这避免了 Windows 下绝对路径可能导致的 400 Bad Request（路径无法解析或不匹配）问题。
	return c.reloadConfig(map[string]string{"path": ""})
}

// ReloadConfigPayload applies the supplied configuration through the controller API.
func (c *Client) ReloadConfigPayload(payload []byte) error {
	return c.reloadConfig(map[string]string{"payload": string(payload)})
}

func (c *Client) reloadConfig(body map[string]string) error {
	_, err := c.DoRequest("PUT", "/configs?force=true", body)
	return err
}

// GetConfigs 获取代理配置
func (c *Client) GetConfigs() (*model.ConfigsResponse, error) {
	return c.GetConfigsContext(context.Background())
}

func (c *Client) GetConfigsContext(ctx context.Context) (*model.ConfigsResponse, error) {
	data, err := c.doRequest(ctx, "GET", "/configs", nil)
	if err != nil {
		return nil, err
	}

	var resp model.ConfigsResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}

	return &resp, nil
}

// UpdateConfig 更新代理配置
func (c *Client) UpdateConfig(reqBody model.UpdateConfigRequest) error {
	_, err := c.DoRequest("PATCH", "/configs", reqBody)
	return err
}

// PatchConfig patches individual runtime configuration fields via PATCH /configs.
func (c *Client) PatchConfig(patch map[string]any) error {
	_, err := c.DoRequest("PATCH", "/configs", patch)
	return err
}

// UpgradeCore 升级核心
func (c *Client) UpgradeCore(channel string) error {
	path := "/upgrade"
	if channel != "" {
		path += "?channel=" + url.QueryEscape(channel)
	}
	_, err := c.DoRequest("POST", path, nil)
	return err
}

// RestartCore 重启核心
func (c *Client) RestartCore() error {
	_, err := c.DoRequest("POST", "/restart", nil)
	return err
}

// ReloadConfigsAPI 重载配置
func (c *Client) ReloadConfigsAPI() error {
	payload := map[string]string{"path": "", "payload": ""}
	_, err := c.DoRequest("PUT", "/configs?reload=true", payload)
	return err
}

// UpdateGeoData 更新 GEO 数据
func (c *Client) UpdateGeoData() error {
	_, err := c.DoRequest("POST", "/configs/geo", nil)
	return err
}

// FlushDNSCache 清空 DNS 缓存
func (c *Client) FlushDNSCache() error {
	_, err := c.DoRequest("POST", "/cache/dns/flush", nil)
	return err
}

// FlushFakeIP 清空 Fake IP
func (c *Client) FlushFakeIP() error {
	_, err := c.DoRequest("POST", "/cache/fakeip/flush", nil)
	return err
}

// QueryDNS 通过 Mihomo /dns/query 接口查询指定域名和记录类型
func (c *Client) QueryDNS(name, recordType string) (*model.DNSQueryResponse, error) {
	domain := strings.TrimSpace(name)
	if domain == "" {
		return nil, fmt.Errorf("domain name is required")
	}
	qtype := strings.ToUpper(strings.TrimSpace(recordType))
	if qtype == "" {
		qtype = "A"
	}
	path := fmt.Sprintf("/dns/query?name=%s&type=%s", url.QueryEscape(domain), url.QueryEscape(qtype))
	data, err := c.DoRequest("GET", path, nil)
	if err != nil {
		return nil, err
	}
	var resp model.DNSQueryResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
