package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

// APIError represents an HTTP non-success response returned by the Mihomo controller.
type APIError struct {
	StatusCode int
	Status     string
	Body       string
	bodyErr    error
}

func (e *APIError) Error() string {
	if e.bodyErr != nil {
		return i18n.Tf("api.client.err_request_failed", e.Status, e.bodyErr.Error())
	}
	return i18n.Tf("api.client.err_request_failed", e.Status, e.Body)
}

func (e *APIError) Unwrap() error { return e.bodyErr }

var ErrResponseTooLarge = errors.New("controller response exceeds size limit")

const (
	maxControllerResponse = 1 << 20
	maxControllerSnapshot = 16 << 20
	maxControllerError    = 64 << 10
	maxControllerMemory   = 16 << 10
)

func controllerResponseLimit(path string) int64 {
	endpoint, _, _ := strings.Cut(path, "?")
	switch endpoint {
	case "/connections", "/proxies", "/rules", "/providers/proxies", "/providers/rules":
		return maxControllerSnapshot
	}
	return maxControllerResponse
}

func readControllerBody(resp *http.Response, limit int64) ([]byte, error) {
	var buf bytes.Buffer
	// Content-Length 仅用于预分配，实际读取仍由 limit 限制（包括分块传输）。
	if n := resp.ContentLength; n > 0 && n <= limit {
		buf.Grow(int(n) + bytes.MinRead)
	}
	n, err := buf.ReadFrom(io.LimitReader(resp.Body, limit+1))
	if n > limit {
		return nil, ErrResponseTooLarge
	}
	return buf.Bytes(), err
}

// ControllerAccess controls which Mihomo REST API operations a client may invoke.
type ControllerAccess string

const (
	ControllerAccessFull           ControllerAccess = "full"
	ControllerAccessReadOnly       ControllerAccess = "read-only"
	ControllerAccessRuntimeControl ControllerAccess = "runtime-control"
)

// Client mihomo API 客户端
//
// baseURL/secret 支持运行时热更新（UpdateEndpoint），用 mu 保护，
// 使得用户在设置页改完 external-controller/secret 后无需重启 mihosh 即可生效。
// baseURL 存原值（无 scheme，与 mihomo 配置文件一致）；仅 HTTP 层补 scheme。
type Client struct {
	mu         sync.RWMutex
	baseURL    string
	secret     string
	httpClient *http.Client
	generation uint64
	access     ControllerAccess
}

var (
	ErrReadOnlyController      = errors.New("controller instance is read-only")
	ErrControllerActionBlocked = errors.New("controller instance does not allow this operation")
)

// noProxyTransport 屏蔽系统环境变量代理（如 http_proxy/https_proxy），
// 确保与 mihomo 本地 API 的通信不受终端代理污染。
var noProxyTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}()

// NewClient 创建新的 API 客户端。
// endpoint.ExternalController 存原值（无 scheme），由 doRawRequest 在请求时补 http://。
func NewClient(endpoint config.MihomoEndpoint, timeout int) *Client {
	return &Client{
		baseURL: endpoint.ExternalController,
		secret:  endpoint.Secret,
		access:  ControllerAccessFull,
		httpClient: &http.Client{
			Timeout:   time.Duration(timeout) * time.Millisecond,
			Transport: controllerTransportFor(endpoint.ExternalController),
		},
	}
}

// UpdateEndpoint 原子更新 baseURL 与 secret。
// 后续 DoRequest 会使用新值；httpClient 的 timeout 等保持不变。
func (c *Client) UpdateEndpoint(baseURL, secret string) {
	c.UpdateAccess(baseURL, secret, ControllerAccessFull)
}

func (c *Client) UpdateTarget(baseURL, secret string, readOnly bool) {
	access := ControllerAccessFull
	if readOnly {
		access = ControllerAccessReadOnly
	}
	c.UpdateAccess(baseURL, secret, access)
}

func (c *Client) UpdateAccess(baseURL, secret string, access ControllerAccess) {
	if access == "" {
		access = ControllerAccessFull
	}
	c.mu.Lock()
	c.baseURL = baseURL
	c.secret = secret
	c.access = access
	c.generation++
	var timeout time.Duration
	if c.httpClient != nil {
		timeout = c.httpClient.Timeout
	}
	c.httpClient = &http.Client{
		Timeout:   timeout,
		Transport: controllerTransportFor(baseURL),
	}
	c.mu.Unlock()
}

// Snapshot binds a logical operation to one controller without duplicating its transport.
func (c *Client) Snapshot() *Client {
	c.mu.RLock()
	defer c.mu.RUnlock()
	access := c.access
	if access == "" {
		access = ControllerAccessFull
	}
	return &Client{baseURL: c.baseURL, secret: c.secret, httpClient: c.httpClient, generation: c.generation, access: access}
}

func (c *Client) Access() ControllerAccess {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.access == "" {
		return ControllerAccessFull
	}
	return c.access
}

func (c *Client) ReadOnly() bool {
	return c.Access() == ControllerAccessReadOnly
}

func (c *Client) AllowsRuntimeControl() bool {
	return c.Access() != ControllerAccessReadOnly
}

func (c *Client) Generation() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.generation
}

// ControllerHTTPURL 为 baseURL 补 http:// 前缀（若无 http:///https://），去掉末尾斜杠，
// 并将通配监听地址（如 ":9090"、"0.0.0.0:9090"、"[::]:9090"）归一为可拨号的 127.0.0.1。
func ControllerHTTPURL(baseURL string) string {
	raw := strings.TrimSpace(baseURL)
	if spec, err := ParseControllerAddress(raw); err == nil {
		switch spec.Kind {
		case TransportUnix:
			return "http://mihomo.unix"
		case TransportSSH:
			return "http://mihomo.ssh"
		}
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return raw
	}
	host, port := u.Hostname(), u.Port()
	if host == "" || net.ParseIP(host).IsUnspecified() {
		u.Host = "127.0.0.1"
		if port != "" {
			u.Host = net.JoinHostPort(u.Host, port)
		}
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return u.String()
}

// DoRequest 执行 HTTP 请求（导出供 endpoints 使用）
func (c *Client) DoRequest(method, path string, body interface{}) ([]byte, error) {
	return c.doRequest(context.Background(), method, path, body)
}

func (c *Client) doRequest(ctx context.Context, method, path string, body interface{}) ([]byte, error) {
	resp, err := c.doRawRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	return readControllerBody(resp, controllerResponseLimit(path))
}

func (c *Client) doRawRequest(ctx context.Context, method, path string, body interface{}) (*http.Response, error) {
	// 快照当前 baseURL/secret：避免持锁执行 HTTP，且对单次请求保证地址一致。
	c.mu.RLock()
	baseURL := c.baseURL
	secret := c.secret
	access := c.access
	httpClient := c.httpClient
	if access == "" {
		access = ControllerAccessFull
	}
	c.mu.RUnlock()
	switch access {
	case ControllerAccessReadOnly:
		if !isControllerViewRequest(method, path) {
			return nil, ErrReadOnlyController
		}
	case ControllerAccessRuntimeControl:
		if !isControllerRuntimeRequest(method, path) {
			return nil, ErrControllerActionBlocked
		}
	}

	reqURL := ControllerHTTPURL(baseURL) + path

	var reqBody io.Reader
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewBuffer(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL, reqBody)
	if err != nil {
		return nil, err
	}

	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		bodyBytes, bodyErr := readControllerBody(resp, maxControllerError)
		_ = resp.Body.Close()
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Status:     resp.Status,
			Body:       string(bodyBytes),
			bodyErr:    bodyErr,
		}
	}

	return resp, nil
}

func isControllerViewRequest(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	endpoint, _, _ := strings.Cut(path, "?")
	switch endpoint {
	case "/version", "/configs", "/proxies", "/rules", "/connections", "/memory", "/providers/proxies", "/providers/rules":
		return true
	default:
		return false
	}
}

func isControllerRuntimeRequest(method, path string) bool {
	if isControllerViewRequest(method, path) {
		return true
	}
	endpoint, _, _ := strings.Cut(path, "?")
	switch method {
	case http.MethodGet:
		if endpoint == "/dns/query" {
			return true
		}
		if strings.HasPrefix(endpoint, "/proxies/") && strings.HasSuffix(endpoint, "/delay") {
			return true
		}
		if strings.HasPrefix(endpoint, "/group/") && strings.HasSuffix(endpoint, "/delay") {
			return true
		}
		if strings.HasPrefix(endpoint, "/providers/proxies/") && strings.HasSuffix(endpoint, "/healthcheck") {
			return true
		}
		return false
	case http.MethodPut:
		return strings.HasPrefix(endpoint, "/proxies/") ||
			strings.HasPrefix(endpoint, "/providers/proxies/") ||
			strings.HasPrefix(endpoint, "/providers/rules/")
	case http.MethodPatch:
		return endpoint == "/configs" || endpoint == "/rules/disable"
	case http.MethodDelete:
		return endpoint == "/connections" ||
			strings.HasPrefix(endpoint, "/connections/") ||
			strings.HasPrefix(endpoint, "/proxies/")
	case http.MethodPost:
		return endpoint == "/cache/dns/flush" || endpoint == "/cache/fakeip/flush"
	default:
		return false
	}
}

// NewHTTPClientWithProxy 创建一个带代理的 HTTP 客户端
func (c *Client) NewHTTPClientWithProxy(proxyAddr string) (*http.Client, error) {
	c.mu.RLock()
	var timeout time.Duration
	if c.httpClient != nil {
		timeout = c.httpClient.Timeout
	}
	c.mu.RUnlock()

	if proxyAddr == "" {
		return &http.Client{Timeout: timeout}, nil
	}

	// 统一处理协议前缀
	if !strings.HasPrefix(proxyAddr, "http://") && !strings.HasPrefix(proxyAddr, "https://") && !strings.HasPrefix(proxyAddr, "socks5://") {
		proxyAddr = "http://" + proxyAddr
	}

	proxyURL, err := url.Parse(proxyAddr)
	if err != nil {
		return nil, err
	}

	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableKeepAlives = true
	tr.Proxy = http.ProxyURL(proxyURL)

	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}, nil
}

// VersionInfo 表示 Mihomo 的版本信息
type VersionInfo struct {
	Premium bool   `json:"premium"`
	Version string `json:"version"`
	Meta    bool   `json:"meta"`
}

// GetVersion 获取 Mihomo 内核版本信息
func (c *Client) GetVersion() (*VersionInfo, error) {
	return c.GetVersionContext(context.Background())
}

// GetVersionContext 获取 Mihomo 内核版本信息（支持上下文超时与取消）
func (c *Client) GetVersionContext(ctx context.Context) (*VersionInfo, error) {
	data, err := c.doRequest(ctx, http.MethodGet, "/version", nil)
	if err != nil {
		return nil, err
	}

	var info VersionInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// EndpointSnapshot allows consumers to detect controller changes without exposing mutable state.
func (c *Client) EndpointSnapshot() config.MihomoEndpoint {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return config.MihomoEndpoint{ExternalController: c.baseURL, Secret: c.secret}
}
