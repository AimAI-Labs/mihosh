package profile

// convert.go — 代理分享 URI / v2ray base64 订阅 → Mihomo YAML 转换器。
//
// 支持协议：vmess://、vless://、trojan://、ss://（SIP002 / plain / legacy base64）、
// hysteria2:// / hy2://、tuic://。
// 同时支持外层 base64 编码订阅与直接粘贴的明文单行/多行 URI。
//
// TryConvertV2Ray 为唯一入口：
//   - 非 URI 订阅格式 → (nil, false, nil)；
//   - 是 URI 订阅格式但全部解析失败 → (nil, true, err)；
//   - 成功 → (yamlBytes, true, nil)。

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	prefixVmess     = "vmess://"
	prefixVless     = "vless://"
	prefixTrojan    = "trojan://"
	prefixSS        = "ss://"
	prefixHysteria2 = "hysteria2://"
	prefixHy2       = "hy2://"
	prefixTuic      = "tuic://"
)

var supportedURIPrefixes = []string{
	prefixVmess,
	prefixVless,
	prefixTrojan,
	prefixSS,
	prefixHysteria2,
	prefixHy2,
	prefixTuic,
}

// HasSupportedProxyURI reports whether raw text contains one or more plaintext supported proxy share URIs.
func HasSupportedProxyURI(raw string) bool {
	lines := splitLines(raw)
	return len(lines) > 0 && hasKnownProtocol(lines)
}

// TryConvertV2Ray 尝试将 data 识别为明文多行代理 URI 或 v2ray base64 订阅并转换为 Mihomo YAML。
// 返回值：
//   - yamlData: 转换后的 Mihomo YAML 字节（成功时非 nil）
//   - isV2Ray:  data 是否被识别为受支持的代理 URI 订阅格式
//   - err:      转换过程中的错误（仅 isV2Ray==true 时有意义）
func TryConvertV2Ray(data []byte) ([]byte, bool, error) {
	// 1. 先检查明文单行/多行代理 URI
	var lines []string
	if rawLines := splitLines(string(data)); len(rawLines) > 0 && hasKnownProtocol(rawLines) {
		lines = rawLines
	} else {
		// 2. 回退到 base64 解码
		decoded, ok := tryBase64Decode(data)
		if !ok {
			return nil, false, nil
		}
		lines = splitLines(decoded)
		if len(lines) == 0 || !hasKnownProtocol(lines) {
			return nil, false, nil
		}
	}

	// 3. 逐行解析（单行失败不阻断其余有效节点）
	var proxies []map[string]any
	for _, line := range lines {
		proxy, err := parseLine(line)
		if err != nil {
			continue
		}
		if proxy != nil {
			proxies = append(proxies, proxy)
		}
	}

	if len(proxies) == 0 {
		return nil, true, fmt.Errorf("所有节点解析失败（共 %d 行）", len(lines))
	}

	// 4. 组装为 Mihomo YAML（含重名去重）
	yamlData, err := buildMihomoYAML(proxies)
	if err != nil {
		return nil, true, fmt.Errorf("生成 Mihomo 配置失败: %w", err)
	}

	return yamlData, true, nil
}

// tryBase64Decode 尝试标准 base64 和无 padding base64 解码。
// 真实订阅响应的 base64 字符串常包含换行符（76 字符折行），需先剥离所有空白。
func tryBase64Decode(data []byte) (string, bool) {
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, string(data))
	if cleaned == "" {
		return "", false
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if decoded, err := enc.DecodeString(cleaned); err == nil && len(decoded) > 0 {
			return string(decoded), true
		}
	}
	return "", false
}

// splitLines 按换行符分割并过滤空行。
func splitLines(s string) []string {
	raw := strings.Split(s, "\n")
	var out []string
	for _, l := range raw {
		l = strings.TrimSpace(l)
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func hasKnownProtocol(lines []string) bool {
	for _, l := range lines {
		lower := strings.ToLower(l)
		for _, prefix := range supportedURIPrefixes {
			if strings.HasPrefix(lower, prefix) {
				return true
			}
		}
	}
	return false
}

func parseLine(line string) (map[string]any, error) {
	lower := strings.ToLower(line)
	switch {
	case strings.HasPrefix(lower, prefixVmess):
		return parseVmess(line)
	case strings.HasPrefix(lower, prefixVless):
		return parseVless(line)
	case strings.HasPrefix(lower, prefixTrojan):
		return parseTrojan(line)
	case strings.HasPrefix(lower, prefixSS):
		return parseSS(line)
	case strings.HasPrefix(lower, prefixHysteria2), strings.HasPrefix(lower, prefixHy2):
		return parseHysteria2(line)
	case strings.HasPrefix(lower, prefixTuic):
		return parseTUIC(line)
	default:
		return nil, fmt.Errorf("不支持的协议: %s", line[:min(20, len(line))])
	}
}

func decodeFragmentName(raw, fallbackHost string, port int) string {
	name := strings.TrimSpace(raw)
	if name != "" {
		if decoded, err := url.PathUnescape(name); err == nil && strings.TrimSpace(decoded) != "" {
			return strings.TrimSpace(decoded)
		}
		return name
	}
	return fmt.Sprintf("%s:%d", fallbackHost, port)
}

func isTruthyParam(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// vmessJSON vmess:// URI 中 base64 解码后的 JSON 结构。
type vmessJSON struct {
	V    any    `json:"v"`
	PS   string `json:"ps"`
	Add  string `json:"add"`
	Port any    `json:"port"`
	ID   string `json:"id"`
	Aid  any    `json:"aid"`
	Scy  string `json:"scy"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	ALPN string `json:"alpn"`
}

func parseVmess(uri string) (map[string]any, error) {
	payload := strings.TrimSpace(uri[len(prefixVmess):])
	decoded, ok := tryBase64Decode([]byte(payload))
	if !ok {
		return nil, fmt.Errorf("vmess payload base64 解码失败")
	}

	var v vmessJSON
	if err := json.Unmarshal([]byte(decoded), &v); err != nil {
		return nil, fmt.Errorf("vmess JSON 解析失败: %w", err)
	}
	if v.Add == "" || v.ID == "" {
		return nil, fmt.Errorf("vmess 缺少必要字段 (add/id)")
	}
	port := toInt(v.Port)
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("vmess 端口无效: %v", v.Port)
	}

	alterId := toInt(v.Aid)
	cipher := v.Scy
	if cipher == "" {
		cipher = "auto"
	}
	name := strings.TrimSpace(v.PS)
	if name == "" {
		name = fmt.Sprintf("%s:%d", v.Add, port)
	}

	proxy := map[string]any{
		"name":    name,
		"type":    "vmess",
		"server":  v.Add,
		"port":    port,
		"uuid":    v.ID,
		"alterId": alterId,
		"cipher":  cipher,
		"udp":     true,
	}

	if strings.EqualFold(v.TLS, "tls") {
		proxy["tls"] = true
		if v.SNI != "" {
			proxy["servername"] = v.SNI
		}
		if v.ALPN != "" {
			proxy["alpn"] = strings.Split(v.ALPN, ",")
		}
	}

	network := v.Net
	if network == "" {
		network = "tcp"
	}
	proxy["network"] = network
	switch network {
	case "ws":
		wsOpts := map[string]any{}
		if v.Path != "" {
			wsOpts["path"] = v.Path
		}
		if v.Host != "" {
			wsOpts["headers"] = map[string]any{"Host": v.Host}
		}
		if len(wsOpts) > 0 {
			proxy["ws-opts"] = wsOpts
		}
	case "grpc":
		grpcOpts := map[string]any{}
		if v.Path != "" {
			grpcOpts["grpc-service-name"] = v.Path
		}
		if len(grpcOpts) > 0 {
			proxy["grpc-opts"] = grpcOpts
		}
	case "h2":
		h2Opts := map[string]any{}
		if v.Path != "" {
			h2Opts["path"] = v.Path
		}
		if v.Host != "" {
			h2Opts["host"] = []string{v.Host}
		}
		if len(h2Opts) > 0 {
			proxy["h2-opts"] = h2Opts
		}
	case "tcp":
		if v.Type == "http" {
			proxy["network"] = "http"
			httpOpts := map[string]any{}
			if v.Path != "" {
				httpOpts["path"] = []string{v.Path}
			}
			if v.Host != "" {
				httpOpts["headers"] = map[string]any{"Host": []string{v.Host}}
			}
			if len(httpOpts) > 0 {
				proxy["http-opts"] = httpOpts
			}
		}
	}
	return proxy, nil
}

func toInt(v any) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case string:
		n, _ := strconv.Atoi(val)
		return n
	case json.Number:
		n, _ := val.Int64()
		return int(n)
	default:
		return 0
	}
}

func deduplicateProxyNames(proxies []map[string]any) []string {
	counts := make(map[string]int, len(proxies))
	names := make([]string, 0, len(proxies))
	for _, p := range proxies {
		base, _ := p["name"].(string)
		if strings.TrimSpace(base) == "" {
			base = "node"
		}
		if counts[base] == 0 {
			counts[base] = 1
			p["name"] = base
			names = append(names, base)
			continue
		}
		n := counts[base] + 1
		candidate := fmt.Sprintf("%s-%d", base, n)
		for counts[candidate] > 0 {
			n++
			candidate = fmt.Sprintf("%s-%d", base, n)
		}
		counts[base] = n
		counts[candidate] = 1
		p["name"] = candidate
		names = append(names, candidate)
	}
	return names
}

func buildMihomoYAML(proxies []map[string]any) ([]byte, error) {
	names := deduplicateProxyNames(proxies)

	proxyGroups := []map[string]any{
		{
			"name":     "auto",
			"type":     "url-test",
			"proxies":  names,
			"url":      "https://www.gstatic.com/generate_204",
			"interval": 300,
		},
		{
			"name":    "select",
			"type":    "select",
			"proxies": append([]string{"auto"}, names...),
		},
	}

	config := map[string]any{
		"proxies":      proxies,
		"proxy-groups": proxyGroups,
		"rules":        []string{"MATCH,select"},
	}

	return marshalYAML2Spaces(config)
}

func parseVless(uri string) (map[string]any, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, fmt.Errorf("解析 vless URI 失败: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "vless") {
		return nil, fmt.Errorf("非 vless 协议")
	}
	uuid := u.User.Username()
	if uuid == "" {
		return nil, fmt.Errorf("vless 缺少 uuid")
	}
	server := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("vless 端口无效: %s", u.Port())
	}

	name := decodeFragmentName(u.Fragment, server, port)
	q := u.Query()
	network := q.Get("type")
	if network == "" {
		network = "tcp"
	}

	proxy := map[string]any{
		"name":   name,
		"type":   "vless",
		"server": server,
		"port":   port,
		"uuid":   uuid,
		"udp":    true,
	}

	security := q.Get("security")
	if security == "tls" || security == "reality" {
		proxy["tls"] = true
		if sni := q.Get("sni"); sni != "" {
			proxy["servername"] = sni
		}
		if fp := q.Get("fp"); fp != "" {
			proxy["client-fingerprint"] = fp
		}
		if alpn := q.Get("alpn"); alpn != "" {
			proxy["alpn"] = strings.Split(alpn, ",")
		}
		if security == "reality" {
			realityOpts := map[string]any{}
			if pbk := q.Get("pbk"); pbk != "" {
				realityOpts["public-key"] = pbk
			}
			if sid := q.Get("sid"); sid != "" {
				realityOpts["short-id"] = sid
			}
			if len(realityOpts) > 0 {
				proxy["reality-opts"] = realityOpts
			}
		}
	}

	if flow := q.Get("flow"); flow != "" {
		proxy["flow"] = flow
	}
	applyURLTransport(proxy, network, q)
	return proxy, nil
}

func parseTrojan(uri string) (map[string]any, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, fmt.Errorf("解析 trojan URI 失败: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "trojan") {
		return nil, fmt.Errorf("非 trojan 协议")
	}
	password := u.User.Username()
	if password == "" {
		return nil, fmt.Errorf("trojan 缺少密码")
	}
	server := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("trojan 端口无效: %s", u.Port())
	}

	q := u.Query()
	proxy := map[string]any{
		"name":     decodeFragmentName(u.Fragment, server, port),
		"type":     "trojan",
		"server":   server,
		"port":     port,
		"password": password,
		"udp":      true,
	}
	if sni := firstNonEmpty(q.Get("sni"), q.Get("peer")); sni != "" {
		proxy["sni"] = sni
	}
	if isTruthyParam(q.Get("allowInsecure")) || isTruthyParam(q.Get("insecure")) {
		proxy["skip-cert-verify"] = true
	}
	if alpn := q.Get("alpn"); alpn != "" {
		proxy["alpn"] = strings.Split(alpn, ",")
	}
	if fp := q.Get("fp"); fp != "" {
		proxy["client-fingerprint"] = fp
	}
	if network := q.Get("type"); network != "" && network != "tcp" {
		applyURLTransport(proxy, network, q)
	}
	return proxy, nil
}

func parseSS(uri string) (map[string]any, error) {
	raw := strings.TrimSpace(uri[len(prefixSS):])
	fragment := ""
	if hash := strings.IndexByte(raw, '#'); hash >= 0 {
		fragment = raw[hash+1:]
		raw = raw[:hash]
	}

	// Legacy full-base64 form: ss://base64(method:password@host:port)#name
	if !strings.Contains(raw, "@") {
		decoded, ok := tryBase64Decode([]byte(raw))
		if !ok {
			return nil, fmt.Errorf("ss base64 解码失败")
		}
		raw = strings.TrimSpace(decoded)
	}

	u, err := url.Parse("ss://" + raw)
	if err != nil {
		return nil, fmt.Errorf("解析 ss URI 失败: %w", err)
	}
	server := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if server == "" || err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("ss 地址或端口无效")
	}

	var method, password string
	user := u.User.Username()
	if pass, hasPass := u.User.Password(); hasPass {
		method, password = user, pass
	} else {
		// SIP002: base64(method:password)@host:port
		decoded, ok := tryBase64Decode([]byte(user))
		if !ok {
			return nil, fmt.Errorf("ss userinfo base64 解码失败")
		}
		m, p, ok := strings.Cut(decoded, ":")
		if !ok || m == "" || p == "" {
			return nil, fmt.Errorf("ss 缺少加密方式或密码")
		}
		method, password = m, p
	}

	proxy := map[string]any{
		"name":     decodeFragmentName(fragment, server, port),
		"type":     "ss",
		"server":   server,
		"port":     port,
		"cipher":   method,
		"password": password,
		"udp":      true,
	}

	if pluginRaw := u.Query().Get("plugin"); pluginRaw != "" {
		applySSPlugin(proxy, pluginRaw)
	}
	return proxy, nil
}

func applySSPlugin(proxy map[string]any, raw string) {
	parts := strings.Split(raw, ";")
	if len(parts) == 0 {
		return
	}
	pluginName := strings.TrimSpace(parts[0])
	opts := make(map[string]any)
	for _, part := range parts[1:] {
		k, v, ok := strings.Cut(part, "=")
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if !ok {
			opts[k] = true
			continue
		}
		opts[k] = strings.TrimSpace(v)
	}
	switch pluginName {
	case "obfs-local", "simple-obfs":
		proxy["plugin"] = "obfs"
		mapped := make(map[string]any)
		if mode, ok := opts["obfs"]; ok {
			mapped["mode"] = mode
		}
		if host, ok := opts["obfs-host"]; ok {
			mapped["host"] = host
		}
		if len(mapped) > 0 {
			proxy["plugin-opts"] = mapped
		}
	case "v2ray-plugin":
		proxy["plugin"] = "v2ray-plugin"
		if len(opts) > 0 {
			proxy["plugin-opts"] = opts
		}
	}
}

func parseHysteria2(uri string) (map[string]any, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, fmt.Errorf("解析 hysteria2 URI 失败: %w", err)
	}
	server := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if server == "" || err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("hysteria2 地址或端口无效")
	}
	password := u.User.Username()
	if pass, ok := u.User.Password(); ok && pass != "" {
		password = password + ":" + pass
	}
	if password == "" {
		return nil, fmt.Errorf("hysteria2 缺少密码")
	}

	q := u.Query()
	proxy := map[string]any{
		"name":     decodeFragmentName(u.Fragment, server, port),
		"type":     "hysteria2",
		"server":   server,
		"port":     port,
		"password": password,
	}
	if sni := q.Get("sni"); sni != "" {
		proxy["sni"] = sni
	}
	if isTruthyParam(q.Get("insecure")) {
		proxy["skip-cert-verify"] = true
	}
	if obfs := q.Get("obfs"); obfs != "" {
		proxy["obfs"] = obfs
	}
	if obfsPass := q.Get("obfs-password"); obfsPass != "" {
		proxy["obfs-password"] = obfsPass
	}
	if pin := q.Get("pinSHA256"); pin != "" {
		proxy["fingerprint"] = pin
	}
	if mport := q.Get("mport"); mport != "" {
		proxy["ports"] = mport
	}
	if alpn := q.Get("alpn"); alpn != "" {
		proxy["alpn"] = strings.Split(alpn, ",")
	}
	return proxy, nil
}

func parseTUIC(uri string) (map[string]any, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, fmt.Errorf("解析 tuic URI 失败: %w", err)
	}
	server := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if server == "" || err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("tuic 地址或端口无效")
	}
	uuid := u.User.Username()
	password, _ := u.User.Password()
	if uuid == "" {
		return nil, fmt.Errorf("tuic 缺少 uuid")
	}

	q := u.Query()
	proxy := map[string]any{
		"name":     decodeFragmentName(u.Fragment, server, port),
		"type":     "tuic",
		"server":   server,
		"port":     port,
		"uuid":     uuid,
		"password": password,
	}
	if sni := q.Get("sni"); sni != "" {
		proxy["sni"] = sni
	}
	if alpn := q.Get("alpn"); alpn != "" {
		proxy["alpn"] = strings.Split(alpn, ",")
	}
	if cc := q.Get("congestion_control"); cc != "" {
		proxy["congestion-controller"] = cc
	}
	if relay := q.Get("udp_relay_mode"); relay != "" {
		proxy["udp-relay-mode"] = relay
	}
	if isTruthyParam(q.Get("allow_insecure")) || isTruthyParam(q.Get("insecure")) {
		proxy["skip-cert-verify"] = true
	}
	if isTruthyParam(q.Get("disable_sni")) {
		proxy["disable-sni"] = true
	}
	return proxy, nil
}

func applyURLTransport(proxy map[string]any, network string, q url.Values) {
	proxy["network"] = network
	switch network {
	case "ws":
		wsOpts := map[string]any{}
		if path := q.Get("path"); path != "" {
			wsOpts["path"] = path
		}
		if host := q.Get("host"); host != "" {
			wsOpts["headers"] = map[string]any{"Host": host}
		}
		if len(wsOpts) > 0 {
			proxy["ws-opts"] = wsOpts
		}
	case "grpc":
		grpcOpts := map[string]any{}
		if serviceName := q.Get("serviceName"); serviceName != "" {
			grpcOpts["grpc-service-name"] = serviceName
		}
		if len(grpcOpts) > 0 {
			proxy["grpc-opts"] = grpcOpts
		}
	case "h2":
		h2Opts := map[string]any{}
		if path := q.Get("path"); path != "" {
			h2Opts["path"] = path
		}
		if host := q.Get("host"); host != "" {
			h2Opts["host"] = []string{host}
		}
		if len(h2Opts) > 0 {
			proxy["h2-opts"] = h2Opts
		}
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
