package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"gopkg.in/yaml.v3"
)

const MaxUnlockBatchNodes = 32

var errUnlockProxy = errors.New("could not start isolated Mihomo proxy listeners")

// StartUnlockProxies copies only outbound configuration and creates private,
// authenticated listeners on ephemeral ports. The child and its files live until ctx ends.
func StartUnlockProxies(ctx context.Context, binary, sourceDir string, active map[string]any, nodes []model.UnlockNode) ([]string, error) {
	if len(nodes) == 0 || len(nodes) > MaxUnlockBatchNodes {
		return nil, errUnlockProxy
	}
	dir, err := os.MkdirTemp("", "mihosh-unlock-")
	if err != nil {
		return nil, errUnlockProxy
	}
	owned := false
	defer func() {
		if !owned {
			_ = os.RemoveAll(dir)
		}
	}()
	password := rand.Text()
	prefix := "mihosh-" + rand.Text() + "-"
	targets := append(slices.Clone(nodes), model.UnlockNode{Name: "DIRECT"})
	contents, err := unlockConfig(ctx, active, sourceDir, dir, targets, prefix, password)
	if err != nil {
		return nil, errUnlockProxy
	}
	runCtx, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(runCtx, binary, "-d", dir, "-f", "-")
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(contents)
	cmd.Env = []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if !strings.HasPrefix(key, "CLASH_") && key != "SKIP_SAFE_PATH_CHECK" && key != "SAFE_PATHS" {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	ConfigureProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		return nil, errUnlockProxy
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		stop()
		return nil, errUnlockProxy
	}
	release, err := AttachProcess(cmd)
	if err != nil {
		stop()
		_ = cmd.Wait()
		return nil, errUnlockProxy
	}
	owned = true
	ready := make(chan []string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stop()
		defer release()
		defer func() { _ = os.RemoveAll(dir) }()
		addresses := make([]string, len(targets))
		count := 0
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			index, address := unlockListenerAddress(scanner.Text(), prefix, len(targets))
			if index < 0 || addresses[index] != "" {
				continue
			}
			addresses[index] = (&url.URL{Scheme: "http", Host: address, User: url.UserPassword("mihosh", password)}).String()
			count++
			if count == len(addresses) {
				ready <- addresses
				break
			}
		}
		_, _ = io.Copy(io.Discard, stdout)
		_ = cmd.Wait()
	}()
	startup, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case proxies := <-ready:
		if unlockProxyReady(startup, proxies[len(nodes)]) {
			return proxies[:len(nodes)], nil
		}
	case <-done:
		return nil, errUnlockProxy
	case <-startup.Done():
	}
	stop()
	<-done
	return nil, errUnlockProxy
}

// Mihomo binds its listeners before loading providers and enabling the tunnel.
func unlockProxyReady(ctx context.Context, proxy string) bool {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return false
	}
	server := http.Server{
		ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	proxyURL, _ := url.Parse(proxy)
	transport := &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 250 * time.Millisecond}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+listener.Addr().String(), nil)
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

func unlockListenerAddress(line, prefix string, count int) (int, string) {
	_, rest, ok := strings.Cut(line, "HTTP["+prefix)
	if !ok {
		return -1, ""
	}
	id, address, ok := strings.Cut(rest, "] proxy listening at: ")
	index, err := strconv.Atoi(id)
	if !ok || err != nil || index < 0 || index >= count {
		return -1, ""
	}
	address, _, _ = strings.Cut(address, `"`)
	addr, err := netip.ParseAddrPort(address)
	if err != nil || addr.Addr().String() != "127.0.0.1" || addr.Port() == 0 {
		return -1, ""
	}
	return index, address
}

func unlockConfig(ctx context.Context, active map[string]any, sourceDir, dir string, nodes []model.UnlockNode, prefix, password string) ([]byte, error) {
	providers, _ := active["proxy-providers"].(map[string]any)
	for i, name := range slices.Sorted(maps.Keys(providers)) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		provider, ok := providers[name].(map[string]any)
		if !ok {
			return nil, errUnlockProxy
		}
		if err := copyUnlockProvider(provider, sourceDir, dir, i); err != nil {
			return nil, err
		}
	}
	groups, _ := active["proxy-groups"].([]any)
	for _, value := range groups {
		if group, ok := value.(map[string]any); ok {
			delete(group, "url")
			delete(group, "interval")
		}
	}
	listeners := make([]map[string]any, 0, len(nodes))
	for i, node := range nodes {
		name := prefix + strconv.Itoa(i)
		target := node.Name
		if node.Provider != "" {
			target = name
			filter := strings.ReplaceAll(regexp.QuoteMeta(node.Name), "`", `\x60`)
			groups = append(groups, map[string]any{
				"name": name, "type": "select", "use": []string{node.Provider},
				"filter": `\A` + filter + `\z`, "empty-fallback": "REJECT",
			})
		}
		listeners = append(listeners, map[string]any{
			"name": name, "listen": "127.0.0.1", "port": 0, "type": "http", "proxy": target,
			"users": []map[string]string{{"username": "mihosh", "password": password}},
		})
	}
	return yaml.Marshal(map[string]any{
		"mode": "rule", "log-level": "info", "rules": []string{"MATCH,REJECT"},
		"proxies": active["proxies"], "proxy-groups": groups, "proxy-providers": providers, "listeners": listeners,
	})
}

func copyUnlockProvider(provider map[string]any, sourceDir, dir string, index int) error {
	delete(provider, "health-check")
	delete(provider, "interval")
	if provider["type"] == "inline" {
		return nil
	}
	path, _ := provider["path"].(string)
	if path == "" {
		endpoint, _ := provider["url"].(string)
		// Mihomo uses the MD5 of the URL as the default provider cache name.
		path = fmt.Sprintf("proxies/%x", md5.Sum([]byte(endpoint)))
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(sourceDir, path)
	}
	delete(provider, "url")
	delete(provider, "header")
	delete(provider, "proxy")
	delete(provider, "path")
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		provider["type"] = "inline"
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return errUnlockProxy
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("provider-%d", index)
	if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
		return err
	}
	provider["type"], provider["path"] = "file", name
	return nil
}
