package sync

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"gopkg.in/yaml.v3"
)

// RedactedPlaceholder replaces sensitive credentials during backup/sync export.
const RedactedPlaceholder = profile.RedactedPlaceholder

var (
	uuidPattern        = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	hexTokenPattern    = regexp.MustCompile(`(?i)^[0-9a-f]{16,}$`)
	opaqueTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{24,}$`)
	dsnKVPassword      = regexp.MustCompile(`(?i)(\b(?:ssl)?password\s*=\s*)('(?:\\'|[^'])*'|"(?:\\"|[^"])*"|\S+)`)
	embeddedURL        = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s,'"<>]+`)
)

var sensitiveQueryKeys = []string{
	"token", "key", "secret", "password", "passwd", "pwd", "auth",
	"sig", "signature", "access_token", "api_key", "apikey",
	"credential", "session", "cookie", "jwt", "uuid", "sub_token", "subscribe_token",
}

var sensitiveYAMLKeys = []string{
	"secret", "password", "passwd", "token", "auth", "authentication",
	"uuid", "private-key", "pre-shared-key", "psk", "username",
	"api-key", "access-key", "secret-key", "client-secret",
	"authorization", "proxy-authorization", "dsn",
}

// ContainsRedacted reports whether s contains the redacted placeholder.
func ContainsRedacted(s string) bool {
	return strings.Contains(s, RedactedPlaceholder)
}

// RedactSubscriptionURL retains only the HTTP origin. Any part of the remaining
// URL may act as a subscription credential, including short path or query values.
func RedactSubscriptionURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return RedactedPlaceholder
	}
	return u.Scheme + "://" + u.Host + "/" + RedactedPlaceholder
}

// MatchesRedactedSubscriptionURL also recognizes archives using the old redactor.
func MatchesRedactedSubscriptionURL(local, incoming string) bool {
	if local == "" || !ContainsRedacted(incoming) || ContainsRedacted(local) {
		return false
	}
	current := RedactSubscriptionURL(local)
	if current != RedactedPlaceholder && incoming == current {
		return true
	}
	legacy, changed := RedactURL(local)
	return changed && incoming == legacy
}

// RedactURL strips credentials from URL userinfo, sensitive query params, and opaque token path segments.
func RedactURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.Contains(trimmed, "://") {
		return raw, false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return raw, false
	}

	redacted := false

	// 1. Userinfo (user:pass@host)
	if u.User != nil {
		u.User = url.User(RedactedPlaceholder)
		redacted = true
	}

	// 2. Path segments looking like UUIDs or long opaque tokens
	if u.Path != "" {
		segments := strings.Split(u.Path, "/")
		for i, seg := range segments {
			if seg == "" || seg == RedactedPlaceholder {
				continue
			}
			if looksLikePathToken(seg) {
				segments[i] = RedactedPlaceholder
				redacted = true
			}
		}
		if redacted {
			u.Path = strings.Join(segments, "/")
			u.RawPath = ""
		}
	}

	// 3. Query parameters with sensitive names or token-like values
	if u.RawQuery != "" {
		q := u.Query()
		queryChanged := false
		for k, vals := range q {
			keySensitive := isSensitiveQueryKey(k)
			for i, v := range vals {
				if v == "" || v == RedactedPlaceholder {
					continue
				}
				if keySensitive || looksLikeSecretValue(v) {
					vals[i] = RedactedPlaceholder
					queryChanged = true
					redacted = true
				}
			}
			q[k] = vals
		}
		if queryChanged {
			u.RawQuery = encodeQueryPreservingPlaceholder(q)
		}
	}

	if !redacted {
		return raw, false
	}
	out := u.String()
	// Restore readable [REDACTED] instead of percent-encoded %5BREDACTED%5D.
	out = strings.ReplaceAll(out, "%5BREDACTED%5D", RedactedPlaceholder)
	out = strings.ReplaceAll(out, "%5bREDACTED%5d", RedactedPlaceholder)
	return out, true
}

func encodeQueryPreservingPlaceholder(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		ek := url.QueryEscape(k)
		for _, v := range q[k] {
			if v == RedactedPlaceholder {
				parts = append(parts, ek+"="+RedactedPlaceholder)
			} else {
				parts = append(parts, ek+"="+url.QueryEscape(v))
			}
		}
	}
	return strings.Join(parts, "&")
}

func isSensitiveQueryKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	for _, s := range sensitiveQueryKeys {
		if lower == s || strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

func looksLikePathToken(seg string) bool {
	switch ext := path.Ext(seg); strings.ToLower(ext) {
	case ".yaml", ".yml", ".json", ".txt", ".conf", ".list":
		seg = strings.TrimSuffix(seg, ext)
	}
	return looksLikeSecretValue(seg)
}

func looksLikeSecretValue(val string) bool {
	if uuidPattern.MatchString(val) || hexTokenPattern.MatchString(val) {
		return true
	}
	return opaqueTokenPattern.MatchString(val) && hasMixedTokenChars(val)
}

func hasMixedTokenChars(s string) bool {
	hasLetter := false
	hasDigit := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			hasLetter = true
		case r >= '0' && r <= '9':
			hasDigit = true
		}
	}
	return hasLetter && hasDigit
}

// RedactDSN masks passwords in PostgreSQL URI or keyword/value DSN strings for safe display.
func RedactDSN(dsn string) string {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return ""
	}
	scheme, _, uri := strings.Cut(trimmed, "://")
	if !uri || strings.ContainsAny(scheme, "= \t\r\n") {
		return dsnKVPassword.ReplaceAllString(trimmed, "${1}"+RedactedPlaceholder)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return RedactedPlaceholder
	}
	// An unescaped slash can place part of the password in the parsed path.
	if u.User == nil && u.Port() != "" && strings.Contains(u.EscapedPath(), "@") {
		return RedactedPlaceholder
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return RedactedPlaceholder
	}
	changed := false
	if u.User != nil {
		if _, hasPass := u.User.Password(); hasPass {
			if username := u.User.Username(); username != "" {
				u.User = url.UserPassword(username, RedactedPlaceholder)
			} else {
				u.User = url.User(RedactedPlaceholder)
			}
			changed = true
		}
	}
	for key := range query {
		if strings.EqualFold(key, "password") || strings.EqualFold(key, "sslpassword") {
			query.Set(key, RedactedPlaceholder)
			changed = true
		}
	}
	if !changed {
		return trimmed
	}
	u.RawQuery = query.Encode()
	return strings.ReplaceAll(u.String(), "%5BREDACTED%5D", RedactedPlaceholder)
}

func isSensitiveYAMLKey(key string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", "-"))
	if norm == "skip-auth-prefixes" {
		return false
	}
	for _, s := range sensitiveYAMLKeys {
		if norm == s || strings.Contains(norm, s) {
			return true
		}
	}
	return false
}

// RedactYAML parses a YAML document and replaces sensitive credential values with RedactedPlaceholder.
func RedactYAML(data []byte) ([]byte, int, error) {
	return redactYAML(data, false)
}

func redactYAML(data []byte, editFields bool) ([]byte, int, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, 0, nil
	}
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&doc); errors.Is(err, io.EOF) {
		return nil, 0, nil // A comments-only overlay has no portable fields.
	} else if err != nil {
		return nil, 0, err
	}
	if err := decoder.Decode(&yaml.Node{}); err == nil {
		return nil, 0, errors.New("expected a single YAML document")
	} else if !errors.Is(err, io.EOF) {
		return nil, 0, err
	}
	sensitive := make(map[*yaml.Node]bool)
	markSensitiveYAML(&doc, false, make(map[*yaml.Node]bool), sensitive)
	count := redactYAMLNode(&doc, sensitive, editFields)
	encoded, err := encodeYAMLNode(&doc)
	if err != nil {
		return nil, 0, err
	}
	return encoded, count, nil
}

func markSensitiveYAML(node *yaml.Node, inherited bool, visited, sensitive map[*yaml.Node]bool) {
	if node == nil {
		return
	}
	if visited[node] && (!inherited || sensitive[node]) {
		return
	}
	visited[node] = true
	sensitive[node] = inherited
	switch node.Kind {
	case yaml.AliasNode:
		markSensitiveYAML(node.Alias, inherited, visited, sensitive)
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := yamlAliasTarget(node.Content[i])
			credential := key != nil && key.Kind == yaml.ScalarNode && isSensitiveYAMLKey(key.Value)
			markSensitiveYAML(node.Content[i+1], inherited || credential, visited, sensitive)
		}
	default:
		for _, child := range node.Content {
			markSensitiveYAML(child, inherited, visited, sensitive)
		}
	}
}

func redactYAMLNode(node *yaml.Node, sensitive map[*yaml.Node]bool, editFields bool) int {
	node.HeadComment, node.LineComment, node.FootComment = "", "", ""
	if node.Kind == yaml.ScalarNode && node.ShortTag() != "!!null" && strings.TrimSpace(node.Value) != "" {
		value := node.Value
		switch {
		case sensitive[node]:
			value = RedactedPlaceholder
		case editFields:
			value = redactEditURLs(value)
		default:
			value, _ = RedactURL(value)
		}
		if value != node.Value {
			node.Tag = "!!str"
			node.Value = value
			return 1
		}
	}
	count := 0
	for _, child := range node.Content {
		count += redactYAMLNode(child, sensitive, editFields)
	}
	return count
}

func redactEditURLs(value string) string {
	if match := embeddedURL.FindStringIndex(value); match != nil && match[0] == 0 && !strings.ContainsAny(value, " \t\r\n") {
		return RedactSubscriptionURL(value)
	}
	return embeddedURL.ReplaceAllStringFunc(value, func(raw string) string {
		url := strings.TrimRight(raw, ")")
		return RedactSubscriptionURL(url) + raw[len(url):]
	})
}

func yamlAliasTarget(n *yaml.Node) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// RestoreRedactedYAML merges incoming YAML with existing local YAML so any field equal to
// RedactedPlaceholder preserves the existing local non-empty credential when present.
func RestoreRedactedYAML(incoming, existing []byte) ([]byte, int, error) {
	return restoreRedactedYAML(incoming, existing, false)
}

// RestoreRedactedEdits keeps a local value only when it matches the exported form.
func RestoreRedactedEdits(incoming, existing []byte) ([]byte, int, error) {
	return restoreRedactedYAML(incoming, existing, true)
}

func restoreRedactedYAML(incoming, existing []byte, editFields bool) ([]byte, int, error) {
	if len(bytes.TrimSpace(incoming)) == 0 || len(bytes.TrimSpace(existing)) == 0 {
		return incoming, 0, nil
	}
	var inDoc, exDoc yaml.Node
	if err := yaml.Unmarshal(incoming, &inDoc); err != nil {
		return nil, 0, err
	}
	if err := yaml.Unmarshal(existing, &exDoc); err != nil {
		// Existing file is unreadable; fall back to incoming verbatim.
		return incoming, 0, nil
	}
	preserved := restoreYAMLNode(&inDoc, &exDoc, editFields, make(map[[2]*yaml.Node]bool))
	if preserved == 0 {
		return incoming, 0, nil
	}
	encoded, err := encodeYAMLNode(&inDoc)
	if err != nil {
		return nil, 0, err
	}
	return encoded, preserved, nil
}

func restoreYAMLNode(in, ex *yaml.Node, editFields bool, seen map[[2]*yaml.Node]bool) int {
	in, ex = yamlAliasTarget(in), yamlAliasTarget(ex)
	if in == nil || ex == nil {
		return 0
	}
	pair := [2]*yaml.Node{in, ex}
	if seen[pair] {
		return 0
	}
	seen[pair] = true
	if in.Kind == yaml.DocumentNode && ex.Kind == yaml.DocumentNode && len(in.Content) > 0 && len(ex.Content) > 0 {
		return restoreYAMLNode(in.Content[0], ex.Content[0], editFields, seen)
	}
	if in.Kind == yaml.ScalarNode && ex.Kind == yaml.ScalarNode {
		if ContainsRedacted(in.Value) && ex.Value != "" && !ContainsRedacted(ex.Value) && (!editFields || redactEditURLs(ex.Value) == in.Value) {
			in.Value = ex.Value
			in.Tag = ex.Tag
			return 1
		}
		return 0
	}
	if in.Kind == yaml.MappingNode && ex.Kind == yaml.MappingNode {
		exMap := make(map[string]*yaml.Node, len(ex.Content)/2)
		for i := 0; i+1 < len(ex.Content); i += 2 {
			if ex.Content[i].Kind == yaml.ScalarNode {
				exMap[ex.Content[i].Value] = ex.Content[i+1]
			}
		}
		preserved := 0
		for i := 0; i+1 < len(in.Content); i += 2 {
			if in.Content[i].Kind != yaml.ScalarNode {
				continue
			}
			if match, ok := exMap[in.Content[i].Value]; ok {
				preserved += restoreYAMLNode(in.Content[i+1], match, editFields, seen)
			}
		}
		return preserved
	}
	if in.Kind == yaml.SequenceNode && ex.Kind == yaml.SequenceNode {
		// Match named mapping entries (such as Mihomo proxies[]) by `name` first.
		exByName := make(map[string]*yaml.Node)
		for _, item := range ex.Content {
			if name := yamlMappingName(item); name != "" {
				exByName[name] = item
			}
		}
		preserved := 0
		for idx, item := range in.Content {
			if name := yamlMappingName(item); name != "" {
				// Named entries must never fall back to positional matching,
				// otherwise a newly inserted proxy would inherit another proxy's credentials.
				if match, ok := exByName[name]; ok {
					preserved += restoreYAMLNode(item, match, editFields, seen)
				}
				continue
			}
			if len(exByName) == 0 && idx < len(ex.Content) {
				preserved += restoreYAMLNode(item, ex.Content[idx], editFields, seen)
			}
		}
		return preserved
	}
	return 0
}

func yamlMappingName(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Kind == yaml.ScalarNode && n.Content[i].Value == "name" && n.Content[i+1].Kind == yaml.ScalarNode {
			return n.Content[i+1].Value
		}
	}
	return ""
}

func encodeYAMLNode(doc *yaml.Node) ([]byte, error) {
	return fsutil.MarshalYAMLIndent2(doc)
}
