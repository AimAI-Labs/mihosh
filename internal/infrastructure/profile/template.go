package profile

// StarterProfileTemplate returns a valid, comment-annotated Mihomo starter YAML configuration
// suitable for creating a new local subscription profile without creating a file on disk first.
func StarterProfileTemplate() []byte {
	return []byte(`# Mihosh local starter profile
mixed-port: 7890
allow-lan: false
mode: rule
log-level: info

proxies:
  # Add your proxy nodes here, or paste vmess/vless/trojan/ss/hysteria2/tuic URIs in Mihosh.

proxy-groups:
  - name: Proxy
    type: select
    proxies:
      - DIRECT

rules:
  - GEOIP,LAN,DIRECT,no-resolve
  - MATCH,Proxy
`)
}
