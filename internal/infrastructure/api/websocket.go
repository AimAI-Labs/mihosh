package api

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/gorilla/websocket"
)

// MemoryData 内存数据
type MemoryData struct {
	Generation uint64 `json:"-"`
	Inuse      int64  `json:"inuse"`
	OSLimit    int64  `json:"oslimit"`
}

// TrafficData 流量数据
type TrafficData struct {
	Generation uint64 `json:"-"`
	Up         int64  `json:"up"`
	Down       int64  `json:"down"`
}

// ConnectionsData 连接数据（与ConnectionsResponse结构相同）
type ConnectionsData struct {
	Generation    uint64           `json:"-"`
	DownloadTotal int64            `json:"downloadTotal"`
	UploadTotal   int64            `json:"uploadTotal"`
	Connections   []ConnectionData `json:"connections"`
}

// HTTP and WebSocket snapshots use the same wire fields.
type ConnectionData = model.Connection
type ConnectionMeta = model.Metadata

// LogData 日志数据
type LogData struct {
	Generation uint64 `json:"-"`
	Type       string `json:"type"`    // debug, info, warning, error, silent
	Payload    string `json:"payload"` // 日志内容
}

type WSStream uint8

const (
	WSMemory WSStream = iota
	WSTraffic
	WSConnections
	WSLogs
	WSStreamCount
)

var (
	ErrStreamDisconnected = errors.New("controller stream disconnected")
	ErrStreamStalled      = errors.New("controller stream stopped sending updates")
)

type WSStatus struct {
	Generation uint64
	Stream     WSStream
	Err        error
}

// WSClient WebSocket客户端
//
// baseURL/secret 支持运行时热更新（UpdateEndpoint）：调用后主动关闭所有
// 现有连接，让 connectStream 在下一轮用新端点重连，无需重启 mihosh。
type WSClient struct {
	mu         sync.RWMutex
	baseURL    string
	secret     string
	generation uint64

	memoryHandler      func(MemoryData)
	trafficHandler     func(TrafficData)
	connectionsHandler func(ConnectionsData)
	logsHandler        func(LogData)
	statusHandler      func(WSStatus)

	logLevel     string
	periodicIdle time.Duration
	run          *wsRun
}

type wsRun struct {
	ctx          context.Context
	cancel       context.CancelFunc
	target       context.Context
	cancelTarget context.CancelFunc
	done         chan struct{}
}

// NewWSClient 创建WebSocket客户端
func NewWSClient(baseURL, secret string) *WSClient {
	return &WSClient{baseURL: baseURL, secret: secret, periodicIdle: 12 * time.Second}
}

// UpdateEndpoint cancels the previous target's dials and sockets. The same
// workers then connect to the new target.
func (c *WSClient) UpdateEndpoint(baseURL, secret string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.baseURL = baseURL
	c.secret = secret
	c.generation++
	if c.run != nil {
		c.run.cancelTarget()
		c.run.target, c.run.cancelTarget = context.WithCancel(c.run.ctx)
	}
}

// SetMemoryHandler 设置内存数据处理器
func (c *WSClient) SetMemoryHandler(handler func(MemoryData)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.memoryHandler = handler
}

// SetTrafficHandler 设置流量数据处理器
func (c *WSClient) SetTrafficHandler(handler func(TrafficData)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.trafficHandler = handler
}

// SetConnectionsHandler 设置连接数据处理器
func (c *WSClient) SetConnectionsHandler(handler func(ConnectionsData)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connectionsHandler = handler
}

// SetLogsHandler 设置日志数据处理器
func (c *WSClient) SetLogsHandler(handler func(LogData)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.logsHandler = handler
}

func (c *WSClient) SetStatusHandler(handler func(WSStatus)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.statusHandler = handler
}

func buildWSURL(baseURL, secret, endpoint string) string {
	// external-controller 原值无 scheme：先补 http:// 再转换为 ws scheme。
	wsURL := ControllerHTTPURL(baseURL)
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)

	u, err := url.Parse(wsURL + "/" + endpoint)
	if err != nil {
		return ""
	}

	if secret != "" {
		q := u.Query()
		q.Set("token", secret)
		u.RawQuery = q.Encode()
	}

	return u.String()
}

// Start 启动WebSocket连接。取消中的上一次启动退出后才能再次启动。
func (c *WSClient) Start(ctx context.Context) error {
	return c.StartStreams(ctx, WSMemory, WSTraffic, WSConnections, WSLogs)
}

// StartStreams 启动指定的 WebSocket 流。未指定时启动全部流。
func (c *WSClient) StartStreams(ctx context.Context, selected ...WSStream) error {
	c.mu.Lock()
	for c.run != nil {
		run := c.run
		if run.ctx.Err() == nil {
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-run.done:
		}
		c.mu.Lock()
	}
	if ctx.Err() != nil {
		c.mu.Unlock()
		return nil
	}
	run := &wsRun{done: make(chan struct{})}
	run.ctx, run.cancel = context.WithCancel(ctx)
	run.target, run.cancelTarget = context.WithCancel(run.ctx)
	c.run = run
	level := c.logLevel
	c.mu.Unlock()
	if level == "" {
		level = "debug"
	}

	if len(selected) == 0 {
		selected = []WSStream{WSMemory, WSTraffic, WSConnections, WSLogs}
	}
	seen := make(map[WSStream]struct{}, len(selected))
	var streams sync.WaitGroup
	for _, stream := range selected {
		if _, dup := seen[stream]; dup {
			continue
		}
		seen[stream] = struct{}{}
		switch stream {
		case WSMemory:
			streams.Go(func() {
				connectStream(c, run, WSMemory, "memory", func(d MemoryData, generation uint64) {
					d.Generation = generation
					deliverWS(c, &c.memoryHandler, d)
				})
			})
		case WSTraffic:
			streams.Go(func() {
				connectStream(c, run, WSTraffic, "traffic", func(d TrafficData, generation uint64) {
					d.Generation = generation
					deliverWS(c, &c.trafficHandler, d)
				})
			})
		case WSConnections:
			streams.Go(func() {
				connectStream(c, run, WSConnections, "connections", func(d ConnectionsData, generation uint64) {
					d.Generation = generation
					deliverWS(c, &c.connectionsHandler, d)
				})
			})
		case WSLogs:
			streams.Go(func() {
				connectStream(c, run, WSLogs, "logs?level="+url.QueryEscape(level), func(d LogData, generation uint64) {
					d.Generation = generation
					deliverWS(c, &c.logsHandler, d)
				})
			})
		}
	}
	go func() {
		streams.Wait()
		run.cancel()
		c.mu.Lock()
		c.run = nil
		close(run.done)
		c.mu.Unlock()
	}()
	return nil
}

func deliverWS[T any](c *WSClient, handler *func(T), data T) {
	c.mu.RLock()
	fn := *handler
	c.mu.RUnlock()
	if fn != nil {
		fn(data)
	}
}

// Stop cancels this run and waits for all four workers to release their sockets.
func (c *WSClient) Stop() {
	c.mu.RLock()
	run := c.run
	c.mu.RUnlock()
	if run != nil {
		run.cancel()
		<-run.done
	}
}

func (c *WSClient) IsRunning() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.run != nil && c.run.ctx.Err() == nil
}

// connectStream owns one endpoint through dials, reads and reconnections.
func connectStream[T any](c *WSClient, run *wsRun, stream WSStream, endpoint string, handler func(T, uint64)) {
	var readLimit int64 = 16 << 10
	idle := c.periodicIdle
	switch stream {
	case WSConnections:
		readLimit = maxControllerSnapshot
	case WSLogs:
		readLimit, idle = 128<<10, 0
	}
	const minBackoff = 2 * time.Second
	backoff := minBackoff
	var previousTarget context.Context
	var lastStatus error
	statusSent := false
	for run.ctx.Err() == nil {
		c.mu.RLock()
		ctx, generation := run.target, c.generation
		baseURL, secret := c.baseURL, c.secret
		c.mu.RUnlock()

		if ctx != previousTarget {
			backoff, previousTarget = minBackoff, ctx
			statusSent = false
		}
		report := func(err error) {
			if ctx.Err() == nil && (!statusSent || err != lastStatus) {
				deliverWS(c, &c.statusHandler, WSStatus{Generation: generation, Stream: stream, Err: err})
				lastStatus, statusSent = err, true
			}
		}
		wait := time.Second
		healthy, err := readWSStream(ctx, baseURL, buildWSURL(baseURL, secret, endpoint), generation, readLimit, idle, func() { report(nil) }, handler)
		report(err)
		if healthy {
			backoff = minBackoff
		} else {
			wait = backoff/2 + rand.N(backoff/2)
			backoff = min(2*backoff, 30*time.Second)
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
}

func readWSStream[T any](ctx context.Context, baseURL, wsURL string, generation uint64, readLimit int64, idle time.Duration, ready func(), handler func(T, uint64)) (bool, error) {
	if wsURL == "" || ctx.Err() != nil {
		return false, ErrStreamDisconnected
	}
	// Closing the TCP connection on cancellation also interrupts a handshake
	// blocked after dialing and an established stream blocked in NextReader.
	var stopClose func() bool
	// Mihomo's log feed can be silent indefinitely and does not read WebSocket
	// pings. Probe that connection at the TCP layer and use data deadlines for
	// streams that publish periodic updates.
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		NetDialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialControllerContext(dialCtx, baseURL, network, addr)
			if err == nil {
				stopClose = context.AfterFunc(ctx, func() { _ = conn.Close() })
			}
			return conn, err
		},
	}
	conn, resp, err := dialer.DialContext(ctx, wsURL, nil)
	if stopClose != nil {
		defer stopClose()
	}
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil {
		return false, ErrStreamDisconnected
	}
	defer func() { _ = conn.Close() }()
	conn.SetReadLimit(readLimit)
	healthy := idle == 0
	if healthy {
		ready()
	} else {
		_ = conn.SetReadDeadline(time.Now().Add(idle))
	}
	// 只复用本流的读缓冲区。解码结果交给收件箱后仍由消费者独占。
	var message bytes.Buffer
	var nextSize int
	for ctx.Err() == nil {
		_, reader, err := conn.NextReader()
		if err == nil {
			message.Reset()
			if nextSize > 0 {
				message.Grow(nextSize)
				nextSize = 0
			}
			_, err = message.ReadFrom(reader)
		}
		if err != nil {
			if errors.Is(err, websocket.ErrReadLimit) {
				return healthy, ErrResponseTooLarge
			}
			var networkErr net.Error
			if idle > 0 && errors.As(err, &networkErr) && networkErr.Timeout() {
				return healthy, ErrStreamStalled
			}
			return healthy, ErrStreamDisconnected
		}
		var data T
		err = decodeSnapshot(message.Bytes(), &data)
		// 大快照只保留下一次扩容的提示。空闲时释放缓冲区，连续大帧也无需反复扩容。
		if message.Cap() > 1<<20 || message.Cap() > 64<<10 && message.Len() < message.Cap()/4 {
			if message.Len() > 512<<10 {
				nextSize = min(int(readLimit), message.Len()+message.Len()/16) + bytes.MinRead
			}
			message = bytes.Buffer{}
		}
		if err == nil && ctx.Err() == nil {
			if idle > 0 {
				_ = conn.SetReadDeadline(time.Now().Add(idle))
			}
			if !healthy {
				healthy = true
				ready()
			}
			handler(data, generation)
		}
	}
	return healthy, ErrStreamDisconnected
}

// Generation identifies the controller snapshot that produced stream messages.
func (c *WSClient) Generation() uint64 { c.mu.RLock(); defer c.mu.RUnlock(); return c.generation }
