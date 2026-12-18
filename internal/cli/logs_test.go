package cli

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

func TestCLILogsUnreachableReturnsNetworkExitCode(t *testing.T) {
	i18n.Init()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())

	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	_, err = service.SaveControllerEntry("", service.SavedController{
		Name:    "dead-logs",
		Address: "http://" + addr,
	})
	require.NoError(t, err)
	controllerFlag = "dead-logs"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	var out bytes.Buffer
	cmd := newLogsCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--lines", "1"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Equal(t, exitCodeNetwork, exitCodeForError(err))
}

func TestCLILogsConnectsOnlyLogsStreamAndStopsAtLines(t *testing.T) {
	i18n.Init()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var extraStreams atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/logs" {
			extraStreams.Add(1)
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.WriteJSON(api.LogData{Type: "info", Payload: "hello-log"})
		_, _, _ = conn.ReadMessage()
	}))
	defer srv.Close()

	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	_, err := service.SaveControllerEntry("", service.SavedController{
		Name:    "live-logs",
		Address: srv.URL,
	})
	require.NoError(t, err)
	controllerFlag = "live-logs"
	t.Cleanup(func() {
		controllerFlag = ""
		rootCmd.SetArgs(nil)
	})

	var out bytes.Buffer
	cmd := newLogsCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--lines", "1"})
	require.NoError(t, cmd.Execute())
	require.True(t, strings.Contains(out.String(), "[INFO] hello-log"))
	require.Zero(t, extraStreams.Load())
}
