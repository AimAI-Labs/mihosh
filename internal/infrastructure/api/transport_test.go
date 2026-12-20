package api

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseAndNormalizeControllerAddress(t *testing.T) {
	u, err := NormalizeControllerAddress("unix:///run/mihomo/../mihomo/api.sock")
	require.NoError(t, err)
	assert.Equal(t, "unix:///run/mihomo/api.sock", u)

	u, err = NormalizeControllerAddress("unix:/var/run/mihomo.sock")
	require.NoError(t, err)
	assert.Equal(t, "unix:///var/run/mihomo.sock", u)

	s, err := NormalizeControllerAddress("ssh://ops@router.lan:2222/127.0.0.1:9090")
	require.NoError(t, err)
	assert.Equal(t, "ssh://ops@router.lan:2222/127.0.0.1:9090", s)

	// Reject relative unix paths and SSH flag injection attempts.
	_, err = ParseControllerAddress("unix://relative.sock")
	assert.Error(t, err)
	_, err = ParseControllerAddress("ssh://-oProxyCommand=id/127.0.0.1:9090")
	assert.Error(t, err)
	_, err = ParseControllerAddress("ssh://-oEvil@host/127.0.0.1:9090")
	assert.Error(t, err)
	_, err = ParseControllerAddress("ssh://user:pass@host/127.0.0.1:9090")
	assert.Error(t, err)
	_, err = ParseControllerAddress("ssh://host/notaport")
	assert.Error(t, err)
}

func TestUnixSocketHTTPAndWSClient(t *testing.T) {
	// Avoid the test name in t.TempDir(): macOS runners already have a long
	// TMPDIR and Unix socket paths must fit in sockaddr_un.sun_path.
	dir, err := os.MkdirTemp("", "ms-")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, os.RemoveAll(dir)) })
	sockPath := filepath.Join(dir, "mihomo.sock")
	ln, err := net.Listen("unix", sockPath)
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()

	upgrader := websocket.Upgrader{}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/version":
				_, _ = w.Write([]byte(`{"version":"v1.19.0","meta":true}`))
			case "/traffic":
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				_ = conn.WriteJSON(TrafficData{Up: 123, Down: 456})
				<-r.Context().Done()
			default:
				http.NotFound(w, r)
			}
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	client := NewClient(config.MihomoEndpoint{ExternalController: "unix://" + sockPath}, 2000)
	ver, err := client.GetVersion()
	require.NoError(t, err)
	assert.Equal(t, "v1.19.0", ver.Version)

	ws := NewWSClient("unix://"+sockPath, "")
	received := make(chan TrafficData, 1)
	ws.SetTrafficHandler(func(d TrafficData) {
		select {
		case received <- d:
		default:
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	require.NoError(t, ws.Start(ctx))
	defer ws.Stop()

	select {
	case msg := <-received:
		assert.Equal(t, int64(123), msg.Up)
		assert.Equal(t, int64(456), msg.Down)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for traffic message over unix socket")
	}
}

func TestSSHTunnelTransportWithMockRelay(t *testing.T) {
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"v1.19.2","meta":true}`))
	}))
	defer httpSrv.Close()

	origBuilder := sshCommandBuilder
	defer func() { sshCommandBuilder = origBuilder }()

	var capturedArgs []string
	const body = `{"version":"ssh-ok","meta":true}`
	sshCommandBuilder = func(ctx context.Context, args []string) *exec.Cmd {
		capturedArgs = append([]string(nil), args...)
		script := fmt.Sprintf("printf 'HTTP/1.1 200 OK\\r\\nContent-Length: %d\\r\\nConnection: close\\r\\n\\r\\n%s'", len(body), body)
		return exec.CommandContext(ctx, "sh", "-c", script)
	}

	client := NewClient(config.MihomoEndpoint{ExternalController: "ssh://ops@bastion.lan:2222/127.0.0.1:9090"}, 2000)
	ver, err := client.GetVersion()
	require.NoError(t, err)
	assert.Equal(t, "ssh-ok", ver.Version)
	assert.Contains(t, capturedArgs, "127.0.0.1:9090")
	assert.Contains(t, capturedArgs, "ops@bastion.lan")
}

func TestSSHRelayHelperProcess(t *testing.T) {
	target := os.Getenv("MIHOSH_TEST_SSH_RELAY_TARGET")
	if target == "" {
		return
	}
	conn, err := net.Dial("tcp", target)
	if err != nil {
		os.Exit(2)
	}
	defer func() { _ = conn.Close() }()
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(conn, os.Stdin)
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(os.Stdout, conn)
		done <- struct{}{}
	}()
	<-done
	os.Exit(0)
}

func TestSSHTunnelWebSocketStaysAliveAndDetectsStall(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var trafficCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if r.URL.Path == "/traffic" {
			if trafficCount.Add(1) == 1 {
				_ = conn.WriteJSON(TrafficData{Up: 321, Down: 654})
			}
		}
		_, _, _ = conn.ReadMessage()
	}))
	defer srv.Close()

	target := strings.TrimPrefix(srv.URL, "http://")
	origBuilder := sshCommandBuilder
	defer func() { sshCommandBuilder = origBuilder }()
	sshCommandBuilder = func(ctx context.Context, _ []string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSSHRelayHelperProcess$")
		cmd.Env = append(os.Environ(), "MIHOSH_TEST_SSH_RELAY_TARGET="+target)
		return cmd
	}

	ws := NewWSClient("ssh://ops@bastion.lan:2222/"+target, "")
	ws.periodicIdle = 200 * time.Millisecond

	received := make(chan TrafficData, 2)
	statuses := make(chan WSStatus, 8)
	ws.SetTrafficHandler(func(d TrafficData) {
		select {
		case received <- d:
		default:
		}
	})
	ws.SetStatusHandler(func(st WSStatus) {
		statuses <- st
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	require.NoError(t, ws.StartStreams(ctx, WSTraffic))
	defer ws.Stop()

	select {
	case msg := <-received:
		assert.Equal(t, int64(321), msg.Up)
		assert.Equal(t, int64(654), msg.Down)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for traffic message over SSH tunnel")
	}

	deadline := time.After(3 * time.Second)
	for {
		select {
		case st := <-statuses:
			if st.Err == ErrStreamStalled {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for ErrStreamStalled over SSH tunnel")
		}
	}
}
