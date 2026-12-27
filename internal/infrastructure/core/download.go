// Package core implements installation and lifecycle primitives for managed Mihomo.
package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const MaxAssetBytes int64 = 256 << 20

// Accelerator describes a prefix gateway's supported resources.
type Accelerator struct {
	URL      string `mapstructure:"url" yaml:"url" json:"url"`
	Metadata bool   `mapstructure:"metadata" yaml:"metadata" json:"metadata"`
	Asset    bool   `mapstructure:"asset" yaml:"asset" json:"asset"`
}

func DefaultAccelerators() []Accelerator {
	return []Accelerator{{"https://gh-proxy.org/", true, true}}
}

// Progress is a snapshot; consumers should retain only the latest value.
type Progress struct {
	BytesPerSecond int64  `json:"bytes_per_second"`
	Route          string `json:"route"`
	Downloaded     int64  `json:"downloaded"`
	Total          int64  `json:"total"`
}

type Route struct {
	Name    string
	Gateway string
	Proxy   *url.URL
}

func (r Route) Trusted() bool { return r.Gateway == "" }

// Fetcher never uses environment proxy settings during the direct or gateway stage.
// Its settings are immutable while a request is running.
type Fetcher struct {
	DownloadTimeout time.Duration
	PreferredRoute  string
	Proxy           string
	Accelerators    []Accelerator
	RunningProxy    string
	Notify          func(Progress)
	clientFor       func(Route, bool) *http.Client
	envProxy        func(*http.Request) (*url.URL, error)
}

func NewFetcher() *Fetcher {
	return &Fetcher{Accelerators: DefaultAccelerators(), envProxy: http.ProxyFromEnvironment}
}

// ParseDownloadProxy parses an HTTP(S) proxy used for downloads.
func ParseDownloadProxy(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid HTTP(S) download proxy")
	}
	return u, nil
}

// Only canonical URLs belonging to the official repository may enter the gateway chain.
const MihoshReleaseAPI = "https://api.github.com/repos/AimAI-Labs/mihosh/releases/latest"

func validateSource(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return errors.New("invalid official Mihomo URL")
	}
	if raw == MihoshReleaseAPI || raw == geoDataAPI || strings.HasPrefix(raw, geoDataURL) && IsGeoDataAsset(strings.TrimPrefix(raw, geoDataURL)) {
		return nil
	}
	switch u.Hostname() {
	case "api.github.com":
		if u.Path == "/repos/MetaCubeX/mihomo/releases" {
			q, err := url.ParseQuery(u.RawQuery)
			page, pageErr := strconv.Atoi(q.Get("page"))
			if err == nil && len(q) == 2 && len(q["page"]) == 1 && len(q["per_page"]) == 1 &&
				q.Get("per_page") == strconv.Itoa(ReleasePageSize) && pageErr == nil && page >= 1 {
				return nil
			}
			return errors.New("invalid release list query")
		}
		if u.RawQuery != "" {
			return errors.New("unexpected release query")
		}
		if strings.HasPrefix(u.Path, "/repos/MetaCubeX/mihomo/releases/") {
			return nil
		}
	case "github.com":
		if u.RawQuery != "" {
			return errors.New("unexpected asset query")
		}
		if strings.HasPrefix(u.Path, "/MetaCubeX/mihomo/releases/download/") {
			return nil
		}
	}
	return errors.New("URL does not belong to official Mihomo releases")
}

func (f *Fetcher) routes(raw string, metadata bool) ([]Route, error) {
	if f.DownloadTimeout != 0 && (f.DownloadTimeout < 30*time.Second || f.DownloadTimeout > time.Hour) {
		return nil, errors.New("download timeout must be between 30 and 3600 seconds")
	}
	if err := validateSource(raw); err != nil {
		return nil, err
	}
	var proxies []Route
	seen := map[string]bool{}
	addProxy := func(p *url.URL) {
		if p == nil || seen[p.String()] {
			return
		}
		seen[p.String()] = true
		proxies = append(proxies, Route{Name: "proxy:" + p.Host, Proxy: p})
	}
	if f.Proxy != "" {
		p, err := ParseDownloadProxy(f.Proxy)
		if err != nil {
			return nil, err
		}
		addProxy(p)
	}
	if f.envProxy != nil {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		p, err := f.envProxy(req)
		if err == nil && p != nil {
			if p, err = ParseDownloadProxy(p.String()); err == nil {
				addProxy(p)
			}
		}
	}
	if f.RunningProxy != "" {
		p, err := ParseDownloadProxy(f.RunningProxy)
		if err == nil {
			addProxy(p)
		}
	}
	var accelerators []Route
	for _, a := range f.Accelerators {
		useMetadata, useAsset := a.Metadata, a.Asset
		if !useMetadata && !useAsset {
			useMetadata, useAsset = true, true
		}
		if metadata && !useMetadata || !metadata && !useAsset {
			continue
		}
		route, err := acceleratorRoute(a.URL)
		if err != nil {
			return nil, err
		}
		if seen[route.Gateway] {
			continue
		}
		seen[route.Gateway] = true
		accelerators = append(accelerators, route)
	}
	direct := Route{Name: "direct"}
	routes := make([]Route, 0, len(proxies)+len(accelerators)+1)
	if f.PreferredRoute == "direct" {
		routes = append(routes, direct)
		routes = append(routes, proxies...)
		return append(routes, accelerators...), nil
	}
	if f.PreferredRoute == "accelerator" && !metadata {
		routes = append(routes, accelerators...)
		routes = append(routes, proxies...)
		return append(routes, direct), nil
	}
	routes = append(routes, proxies...)
	if metadata {
		// Metadata digests are only trusted from official proxy/direct routes;
		// keep direct ahead of accelerators so trusted digests are not bypassed.
		routes = append(routes, direct)
		routes = append(routes, accelerators...)
	} else {
		// Asset downloads verify an independently trusted SHA-256 digest;
		// prefer available proxy, then accelerators, then direct fallback.
		routes = append(routes, accelerators...)
		routes = append(routes, direct)
	}
	return routes, nil
}

func acceleratorRoute(raw string) (Route, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Port() != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return Route{}, errors.New("invalid HTTPS accelerator address")
	}
	return Route{Name: "accelerator:" + u.Host, Gateway: strings.TrimRight(u.String(), "/") + "/"}, nil
}

// ProbeAccelerator measures the time to read a gzip header through one gateway.
func (f *Fetcher) ProbeAccelerator(ctx context.Context, address string) (time.Duration, error) {
	route, err := acceleratorRoute(address)
	if err != nil {
		return 0, err
	}
	asset, err := PinnedRelease().SelectAsset("linux", "amd64")
	if err != nil {
		return 0, err
	}
	if err := validateSource(asset.URL); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, route.Gateway+asset.URL, nil)
	if err != nil {
		return 0, errors.New("invalid accelerator probe URL")
	}
	req.Header.Set("Range", "bytes=0-2")
	req.Header.Set("User-Agent", "mihosh-core-installer")
	req.Header.Set("Accept", "application/octet-stream")
	client := f.client(route, false)
	defer client.CloseIdleConnections()
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, errors.New("accelerator probe request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var header [3]byte
	if _, err := io.ReadFull(resp.Body, header[:]); err != nil || header != [3]byte{0x1f, 0x8b, 0x08} {
		return 0, errors.New("accelerator did not return a gzip asset")
	}
	return time.Since(start), nil
}

func allowedRedirect(u *url.URL, route Route) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "github.com", "api.github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	if route.Gateway != "" {
		base, err := url.Parse(route.Gateway)
		if err != nil {
			return false
		}
		baseHost := strings.ToLower(base.Hostname())
		if host == baseHost {
			return true
		}
		if (baseHost == "gh-proxy.org" || baseHost == "gh-proxy.com") && (host == "gh-proxy.org" || host == "gh-proxy.com") {
			return true
		}
	}
	return false
}

func (f *Fetcher) client(route Route, metadata bool) *http.Client {
	if f.clientFor != nil {
		return f.clientFor(route, metadata)
	}
	client := newDownloadClient(route, metadata)
	if !metadata && f.DownloadTimeout > 0 {
		client.Timeout = client.Timeout * (f.DownloadTimeout / time.Second) / 600
	}
	return client
}

func newDownloadClient(route Route, metadata bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if route.Proxy != nil {
		transport.Proxy = http.ProxyURL(route.Proxy)
	}
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 5 * time.Second
	transport.ResponseHeaderTimeout = 15 * time.Second
	timeout := 3 * time.Minute
	if route.Gateway == "" {
		timeout = 60 * time.Second
		if route.Proxy != nil {
			timeout = 90 * time.Second
		}
	}
	if metadata {
		timeout = 15 * time.Second
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !allowedRedirect(req.URL, route) {
			return errors.New("unapproved download redirect")
		}
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		return nil
	}}
}

// request validates the complete response within each route before accepting success.
// A rejected response is discarded before the next route, including interrupted files.
func (f *Fetcher) request(ctx context.Context, raw string, metadata bool, consume func(*http.Response, Route, context.CancelFunc) error) (Route, error) {
	routes, err := f.routes(raw, metadata)
	if err != nil {
		return Route{}, err
	}
	budget := 10 * time.Minute
	if f.DownloadTimeout > 0 {
		budget = f.DownloadTimeout
	}
	if metadata {
		budget = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var failures []string
	attemptedGateways := map[string]bool{}
	allLimited := true
	var nextRoute Route
	var retryAt time.Time
	for _, route := range routes {
		if route.Gateway != "" && attemptedGateways[route.Gateway] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return Route{}, err
		}
		result := f.requestRoute(ctx, raw, metadata, route, consume)
		if result.gateway != "" {
			attemptedGateways[result.gateway] = true
		}
		if result.err == nil {
			return route, nil
		}
		if err := ctx.Err(); err != nil {
			return Route{}, err
		}
		failures = append(failures, route.Name+": "+result.detail)
		allLimited = allLimited && !result.retryAt.IsZero()
		if !result.retryAt.IsZero() && (retryAt.IsZero() || result.retryAt.Before(retryAt)) {
			retryAt, nextRoute = result.retryAt, route
		}
		if result.fatal {
			break
		}
	}
	if allLimited && !retryAt.IsZero() {
		if err := waitDownloadRetry(ctx, time.Until(retryAt)); err != nil {
			return Route{}, err
		}
		result := f.requestRoute(ctx, raw, metadata, nextRoute, consume)
		if result.err == nil {
			return nextRoute, nil
		}
		if err := ctx.Err(); err != nil {
			return Route{}, err
		}
		failures = append(failures, nextRoute.Name+": "+result.detail)
	}
	return Route{}, errors.New(strings.Join(failures, "; "))
}

type routeResponse struct {
	err     error
	detail  string
	gateway string
	retryAt time.Time
	fatal   bool
}

func (f *Fetcher) requestRoute(ctx context.Context, raw string, metadata bool, route Route, consume func(*http.Response, Route, context.CancelFunc) error) routeResponse {
	if f.Notify != nil {
		f.Notify(Progress{Route: route.Name, Total: -1})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, route.Gateway+raw, nil)
	if err != nil {
		return routeResponse{err: err, detail: "invalid download route"}
	}
	req.Header.Set("User-Agent", "mihosh-core-installer")
	req.Header.Set("Accept", "application/octet-stream")
	if metadata {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	client := f.client(route, metadata)
	defer client.CloseIdleConnections()
	if client.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, client.Timeout)
		defer cancel()
	}

	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()
	resp, err := client.Do(req.Clone(attemptCtx))
	retry := err != nil
	if resp != nil && err == nil {
		retry = !downloadRateLimited(resp) && (resp.StatusCode == 408 || resp.StatusCode >= 500 ||
			resp.StatusCode == 403 && route.Gateway != "")
	}
	if retry && ctx.Err() == nil {
		wait := time.Second
		if resp != nil {
			wait = max(wait, retryDelay(resp.Header.Get("Retry-After")))
			_ = resp.Body.Close()
			resp = nil
		}
		cancelAttempt()
		if err = waitDownloadRetry(ctx, wait); err == nil {
			retryCtx, cancelRetry := context.WithCancel(ctx)
			defer cancelRetry()
			cancelAttempt = cancelRetry
			resp, err = client.Do(req.Clone(retryCtx))
		}
	}
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	}
	if err != nil {
		// Transport errors can include proxy credentials or signed URLs.
		return routeResponse{err: err, detail: "network request failed"}
	}
	result := routeResponse{}
	if route.Gateway != "" && resp.Request != nil {
		uri := resp.Request.URL
		result.gateway = uri.Scheme + "://" + uri.Host + "/"
	}
	if resp.StatusCode == http.StatusOK {
		result.err = consume(resp, route, cancelAttempt)
		if result.err != nil {
			result.detail = result.err.Error()
		}
		return result
	}

	result.detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
	result.err = errors.New(result.detail)
	result.fatal = route.Trusted() && (resp.StatusCode == 404 || resp.StatusCode == 401 ||
		resp.StatusCode == 400 || resp.StatusCode == 422)
	if downloadRateLimited(resp) {
		wait := max(time.Second, retryDelay(resp.Header.Get("Retry-After")))
		result.retryAt = time.Now().Add(wait)
	}
	return result
}

func downloadRateLimited(resp *http.Response) bool {
	return resp.StatusCode == 429 || resp.StatusCode == 403 &&
		(resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "") ||
		resp.StatusCode == 503 && resp.Header.Get("Retry-After") != ""
}

func waitDownloadRetry(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func retryDelay(value string) time.Duration {
	if n, err := strconv.Atoi(value); err == nil && n > 0 {
		return time.Duration(min(n, 600)) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil && date.After(time.Now()) {
		return min(time.Until(date), 10*time.Minute)
	}
	return 0
}

func (f *Fetcher) Metadata(ctx context.Context, raw string, validate func([]byte) error) ([]byte, Route, error) {
	var data []byte
	route, err := f.request(ctx, raw, true, func(resp *http.Response, _ Route, _ context.CancelFunc) error {
		b, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		if err != nil {
			return errors.New("metadata transfer interrupted")
		}
		if len(b) > 4<<20 {
			return errors.New("metadata exceeds size limit")
		}
		if err = validate(b); err != nil {
			return err
		}
		data = b
		return nil
	})
	return data, route, err
}

// Download requires a SHA-256 independently trusted by the caller. Each route starts
// from zero; only a fully checked file is renamed to destination.
func (f *Fetcher) Download(ctx context.Context, raw, destination, expected string) (Route, error) {
	digest, err := hex.DecodeString(strings.TrimPrefix(expected, "sha256:"))
	if err != nil || len(digest) != sha256.Size {
		return Route{}, errors.New("a trusted SHA-256 digest is required")
	}
	part := destination + ".part"
	defer func() { _ = os.Remove(part) }() // The verified file is renamed on success; failed transfers are best-effort cleanup.
	route, err := f.request(ctx, raw, false, func(resp *http.Response, route Route, cancelAttempt context.CancelFunc) error {
		if resp.ContentLength > MaxAssetBytes {
			return errors.New("asset exceeds size limit")
		}
		file, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return errors.New("cannot create download file")
		}
		hash := sha256.New()
		var done int64
		started := time.Now()
		reader := io.LimitReader(resp.Body, MaxAssetBytes+1)
		buf := make([]byte, 64<<10)
		// Cancel a stalled body via the request context rather than closing resp.Body concurrently.
		idle := time.AfterFunc(30*time.Second, cancelAttempt)
		defer idle.Stop()
		for {
			if err := ctx.Err(); err != nil {
				_ = file.Close()
				return err
			}
			n, readErr := reader.Read(buf)
			if n > 0 {
				idle.Reset(30 * time.Second)
				if _, err = file.Write(buf[:n]); err != nil {
					_ = file.Close()
					return errors.New("cannot write download file")
				}
				hash.Write(buf[:n])
				done += int64(n)
				if f.Notify != nil {
					f.Notify(Progress{Route: route.Name, Downloaded: done, Total: resp.ContentLength, BytesPerSecond: int64(float64(done) / max(time.Since(started).Seconds(), 0.001))})
				}
			}
			if readErr != nil {
				if readErr != io.EOF {
					_ = file.Close()
					return errors.New("asset transfer interrupted")
				}
				break
			}
		}
		if err = file.Close(); err != nil {
			return errors.New("cannot close download file")
		}
		if done > MaxAssetBytes {
			return errors.New("asset exceeds size limit")
		}
		if hex.EncodeToString(hash.Sum(nil)) != hex.EncodeToString(digest) {
			return errors.New("asset SHA-256 mismatch")
		}
		return nil
	})
	if err != nil {
		return Route{}, err
	}
	if err := ctx.Err(); err != nil {
		return Route{}, err
	}
	if err = os.Rename(part, destination); err != nil {
		return Route{}, errors.New("cannot commit verified download")
	}
	return route, nil
}

// ValidateSettings checks syntax without accessing the network.
func (f *Fetcher) ValidateSettings() error {
	_, err := f.routes(releaseAPI+"latest", true)
	if err != nil {
		return err
	}
	_, err = f.routes(testSettingsAssetURL, false)
	return err
}

const testSettingsAssetURL = "https://github.com/MetaCubeX/mihomo/releases/download/v1.0.0/asset.gz"
