package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ControllerTransportKind identifies how Mihosh dials a Mihomo controller endpoint.
type ControllerTransportKind uint8

const (
	TransportHTTP ControllerTransportKind = iota
	TransportUnix
	TransportSSH
)

// ControllerAddress holds the parsed endpoint and transport parameters for HTTP/HTTPS,
// Unix domain sockets (unix://...), and SSH stdio tunnels (ssh://...).
type ControllerAddress struct {
	Kind      ControllerTransportKind
	Raw       string
	UnixPath  string
	SSHUser   string
	SSHHost   string
	SSHPort   string
	SSHTarget string
}

var sshCommandBuilder = func(ctx context.Context, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, "ssh", args...)
}

// ParseControllerAddress parses http(s)://, host:port, unix:///path, or ssh://[user@]host[:port]/target:port.
func ParseControllerAddress(raw string) (ControllerAddress, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsFunc(trimmed, unicode.IsControl) {
		return ControllerAddress{}, errors.New("controller address cannot be empty")
	}

	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "unix:"):
		return parseUnixControllerAddress(trimmed)
	case strings.HasPrefix(lower, "ssh://"):
		return parseSSHControllerAddress(trimmed)
	default:
		if !strings.Contains(trimmed, "://") {
			trimmed = "http://" + trimmed
		}
		u, err := url.Parse(trimmed)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.ForceQuery || u.RawQuery != "" ||
			(u.Scheme != "http" && u.Scheme != "https") {
			return ControllerAddress{}, errors.New("invalid HTTP(S) controller address")
		}
		return ControllerAddress{Kind: TransportHTTP, Raw: trimmed}, nil
	}
}

func parseUnixControllerAddress(raw string) (ControllerAddress, error) {
	var socketPath string
	if strings.HasPrefix(strings.ToLower(raw), "unix://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return ControllerAddress{}, errors.New("invalid unix controller address")
		}
		socketPath = u.Path
	} else {
		socketPath = raw[len("unix:"):]
	}
	socketPath = strings.TrimSpace(socketPath)
	if socketPath == "" || !filepath.IsAbs(socketPath) || strings.ContainsFunc(socketPath, unicode.IsSpace) {
		return ControllerAddress{}, errors.New("unix controller socket path must be an absolute path")
	}
	cleaned := filepath.Clean(socketPath)
	return ControllerAddress{
		Kind:     TransportUnix,
		Raw:      "unix://" + cleaned,
		UnixPath: cleaned,
	}, nil
}

func parseSSHControllerAddress(raw string) (ControllerAddress, error) {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || u.Fragment != "" {
		return ControllerAddress{}, errors.New("invalid SSH controller address")
	}
	sshHost := strings.TrimSpace(u.Hostname())
	if sshHost == "" || strings.HasPrefix(sshHost, "-") || strings.ContainsFunc(sshHost, unicode.IsSpace) {
		return ControllerAddress{}, errors.New("invalid SSH host")
	}
	sshUser := ""
	if u.User != nil {
		sshUser = strings.TrimSpace(u.User.Username())
		if sshUser == "" || strings.HasPrefix(sshUser, "-") || strings.ContainsFunc(sshUser, unicode.IsSpace) {
			return ControllerAddress{}, errors.New("invalid SSH username")
		}
		if _, hasPass := u.User.Password(); hasPass {
			return ControllerAddress{}, errors.New("SSH passwords in URLs are not permitted")
		}
	}
	sshPort := strings.TrimSpace(u.Port())
	if sshPort != "" {
		n, err := strconv.Atoi(sshPort)
		if err != nil || n <= 0 || n > 65535 {
			return ControllerAddress{}, errors.New("invalid SSH port")
		}
	}
	target := strings.TrimSpace(strings.TrimPrefix(u.Path, "/"))
	if target == "" {
		return ControllerAddress{}, errors.New("SSH controller address must include remote target host:port")
	}
	tHost, tPort, err := net.SplitHostPort(target)
	if err != nil || strings.TrimSpace(tHost) == "" || strings.HasPrefix(tHost, "-") {
		return ControllerAddress{}, errors.New("invalid SSH forward target host:port")
	}
	portNum, err := strconv.Atoi(tPort)
	if err != nil || portNum <= 0 || portNum > 65535 {
		return ControllerAddress{}, errors.New("invalid SSH forward target port")
	}
	normalized := "ssh://"
	if sshUser != "" {
		normalized += sshUser + "@"
	}
	if sshPort != "" {
		normalized += net.JoinHostPort(sshHost, sshPort)
	} else {
		normalized += sshHost
	}
	normalized += "/" + net.JoinHostPort(tHost, tPort)
	return ControllerAddress{
		Kind:      TransportSSH,
		Raw:       normalized,
		SSHUser:   sshUser,
		SSHHost:   sshHost,
		SSHPort:   sshPort,
		SSHTarget: net.JoinHostPort(tHost, tPort),
	}, nil
}

// NormalizeControllerAddress validates and canonicalizes HTTP, Unix, or SSH controller URLs.
func NormalizeControllerAddress(raw string) (string, error) {
	parsed, err := ParseControllerAddress(raw)
	if err != nil {
		return "", err
	}
	if parsed.Kind == TransportHTTP {
		return ControllerHTTPURL(parsed.Raw), nil
	}
	return parsed.Raw, nil
}

func controllerTransportFor(baseURL string) *http.Transport {
	spec, err := ParseControllerAddress(baseURL)
	if err != nil || spec.Kind == TransportHTTP {
		return noProxyTransport
	}
	tr := noProxyTransport.Clone()
	if spec.Kind == TransportSSH {
		tr.DisableKeepAlives = true
	}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return dialControllerContext(ctx, baseURL, network, addr)
	}
	return tr
}

func dialControllerContext(ctx context.Context, baseURL, network, addr string) (net.Conn, error) {
	spec, err := ParseControllerAddress(baseURL)
	if err == nil {
		switch spec.Kind {
		case TransportUnix:
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", spec.UnixPath)
		case TransportSSH:
			return dialSSHController(ctx, spec)
		}
	}
	return (&net.Dialer{
		KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 15 * time.Second, Interval: 5 * time.Second, Count: 3},
	}).DialContext(ctx, network, addr)
}

func sshArgs(spec ControllerAddress) []string {
	args := []string{
		"-W", spec.SSHTarget,
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ConnectTimeout=5",
	}
	if spec.SSHPort != "" {
		args = append(args, "-p", spec.SSHPort)
	}
	dest := spec.SSHHost
	if spec.SSHUser != "" {
		dest = spec.SSHUser + "@" + dest
	}
	return append(args, "--", dest)
}

func dialSSHController(ctx context.Context, spec ControllerAddress) (net.Conn, error) {
	cmd := sshCommandBuilder(ctx, sshArgs(spec))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start ssh tunnel: %w", err)
	}
	return &sshStdioConn{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		local:  dummyAddr("ssh-local"),
		remote: dummyAddr(spec.Raw),
	}, nil
}

type dummyAddr string

func (a dummyAddr) Network() string { return "ssh" }
func (a dummyAddr) String() string  { return string(a) }

type sshStdioConn struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	local     net.Addr
	remote    net.Addr
	closeOnce sync.Once
}

func (c *sshStdioConn) Read(b []byte) (int, error)  { return c.stdout.Read(b) }
func (c *sshStdioConn) Write(b []byte) (int, error) { return c.stdin.Write(b) }
func (c *sshStdioConn) LocalAddr() net.Addr         { return c.local }
func (c *sshStdioConn) RemoteAddr() net.Addr        { return c.remote }
func (c *sshStdioConn) SetDeadline(time.Time) error { return nil }
func (c *sshStdioConn) SetReadDeadline(t time.Time) error {
	return nil
}
func (c *sshStdioConn) SetWriteDeadline(t time.Time) error {
	return nil
}

func (c *sshStdioConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		err = errors.Join(c.stdin.Close(), c.stdout.Close())
		if c.cmd != nil {
			if c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
			_ = c.cmd.Wait()
		}
	})
	return err
}
