package connections

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
)

func FetchConnections(client *service.Client) tea.Cmd {
	return fetchConnectionsContext(context.Background(), client)
}

func fetchConnectionsContext(ctx context.Context, client *service.Client) tea.Cmd {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		return nil
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		conns, err := client.GetConnectionsContext(ctx)
		if err != nil {
			return messages.ErrMsg{Err: err}
		}
		return messages.ConnectionsMsg{Resp: conns}
	})
}

// CloseConnection 关闭单个连接
func CloseConnection(client *service.Client, id string) tea.Cmd {
	if client == nil {
		return nil
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		if err := client.CloseConnection(id); err != nil {
			return messages.ErrMsg{Err: err}
		}
		return messages.ConnectionClosedMsg{ID: id}
	})
}

// CloseAllConnections 关闭所有连接
func CloseAllConnections(client *service.Client) tea.Cmd {
	if client == nil {
		return nil
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		if err := client.CloseAllConnections(); err != nil {
			return messages.ErrMsg{Err: err}
		}
		return messages.AllConnectionsClosedMsg{}
	})
}

// CloseConnectionsByIDs 按活跃连接 ID 批量关闭筛选命中的连接（限制并发为 model.TestConcurrency）
func CloseConnectionsByIDs(client *service.Client, ids []string) tea.Cmd {
	return closeConnectionsContext(context.Background(), client, ids)
}

func closeConnectionsContext(ctx context.Context, client *service.Client, ids []string) tea.Cmd {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		return nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	return messages.CoreRequest(client, func(client *service.Client) tea.Msg {
		if len(unique) == 0 {
			return messages.FilteredConnectionsClosedMsg{}
		}
		sem := make(chan struct{}, model.TestConcurrency)
		var (
			wg     sync.WaitGroup
			mu     sync.Mutex
			closed int
			failed int
		)
	dispatch:
		for _, id := range unique {
			select {
			case <-ctx.Done():
				break dispatch
			case sem <- struct{}{}:
			}
			if ctx.Err() != nil {
				<-sem
				break
			}
			wg.Add(1)
			go func(connID string) {
				defer wg.Done()
				defer func() { <-sem }()
				if ctx.Err() != nil {
					return
				}
				err := client.CloseConnectionContext(ctx, connID)
				mu.Lock()
				if err != nil {
					failed++
				} else {
					closed++
				}
				mu.Unlock()
			}(id)
		}
		wg.Wait()
		return messages.FilteredConnectionsClosedMsg{Closed: closed, Failed: failed, Skipped: len(unique) - closed - failed}
	})
}

func fetchIPInfoWithID(requestID uint64, ip string) tea.Cmd {
	if ip == "" {
		return nil
	}
	return func() tea.Msg {
		info, err := service.FetchIPInfoForAddress(context.Background(), ip)
		return messages.IPInfoMsg{RequestID: requestID, Info: info, Err: err}
	}
}

// TestSiteDelay 测试单个网站延迟（通过代理）
func TestSiteDelay(ctx context.Context, proxyAddr string, siteName string, siteURL string, timeout int) tea.Cmd {
	return func() tea.Msg {
		// 创建带代理的HTTP客户端
		client := &http.Client{
			Timeout: time.Duration(timeout) * time.Millisecond,
		}

		// 如果配置了代理地址，使用代理
		if proxyAddr != "" {
			proxyURL, err := ParseProxyURL(proxyAddr)
			if err == nil {
				transport := http.DefaultTransport.(*http.Transport).Clone()
				transport.Proxy = http.ProxyURL(proxyURL)
				client.Transport = transport
				defer transport.CloseIdleConnections()
			}
		}

		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, "GET", siteURL, nil)
		if err != nil {
			return messages.SiteTestMsg{Name: siteName, Delay: 0, Err: err}
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

		resp, err := client.Do(req)
		if err != nil {
			return messages.SiteTestMsg{Name: siteName, Delay: 0, Err: err}
		}
		defer func() { _ = resp.Body.Close() }()

		delay := int(time.Since(start).Milliseconds())
		return messages.SiteTestMsg{Name: siteName, Delay: delay, Err: nil}
	}
}

// ParseProxyURL 解析代理地址
func ParseProxyURL(addr string) (*url.URL, error) {
	// 确保有协议前缀
	if !hasScheme(addr) {
		addr = "http://" + addr
	}
	return url.Parse(addr)
}

// hasScheme 检查地址是否有协议前缀
func hasScheme(addr string) bool {
	return (len(addr) >= 7 && addr[:7] == "http://") ||
		(len(addr) >= 8 && addr[:8] == "https://") ||
		(len(addr) >= 9 && addr[:9] == "socks5://")
}
