package config

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/core"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

type persistedCoreConfig struct {
	Runtime                string              `yaml:"runtime"`
	SystemProxy            bool                `yaml:"system_proxy"`
	TUN                    bool                `yaml:"tun"`
	DownloadTimeoutSeconds int                 `yaml:"download_timeout_seconds"`
	DownloadRoute          string              `yaml:"download_route,omitempty"`
	ExternalController     string              `yaml:"external_controller"`
	ExternalSecret         string              `yaml:"external_secret"`
	ExternalMixedPort      int                 `yaml:"external_mixed_port"`
	Mode                   string              `yaml:"mode"`
	Version                string              `yaml:"version"`
	PendingVersion         string              `yaml:"pending_version"`
	PreviousVersion        string              `yaml:"previous_version"`
	Proxy                  string              `yaml:"proxy"`
	Accelerators           *[]core.Accelerator `yaml:"accelerators,omitempty"`
}

func persistedCoreConfigFrom(c CoreConfig) persistedCoreConfig {
	out := persistedCoreConfig{
		Runtime:                c.Runtime,
		SystemProxy:            c.SystemProxy,
		TUN:                    c.TUN,
		DownloadTimeoutSeconds: c.DownloadTimeoutSeconds,
		DownloadRoute:          c.DownloadRoute,
		ExternalController:     c.ExternalController,
		ExternalSecret:         c.ExternalSecret,
		ExternalMixedPort:      c.ExternalMixedPort,
		Mode:                   c.Mode,
		Version:                c.Version,
		PendingVersion:         c.PendingVersion,
		PreviousVersion:        c.PreviousVersion,
		Proxy:                  c.Proxy,
	}
	if c.Accelerators != nil {
		list := append([]core.Accelerator{}, c.Accelerators...)
		out.Accelerators = &list
	}
	return out
}

// Save 保存配置文件
func Save(cfg *Config) error {
	mu.Lock()
	defer mu.Unlock()
	unlock, err := lockAppConfig()
	if err != nil {
		return err
	}
	defer unlock()
	return saveLocked(cfg)
}

func saveLocked(cfg *Config) error {
	configDir, err := GetConfigDir()
	if err != nil {
		return err
	}

	return writeConfigFile(cfg, configDir, filepath.Join(configDir, "config.yaml"))
}

func writeConfigFile(cfg *Config, configDir, destination string) error {
	configFile := filepath.Join(configDir, "config.yaml")
	writer := viper.New()
	writer.SetConfigType("yaml")
	existing, err := os.ReadFile(configFile)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err = writer.ReadConfig(bytes.NewReader(existing)); err != nil {
			return err
		}
	}

	writer.Set("test_url", cfg.TestURL)
	writer.Set("timeout", cfg.Timeout)
	writer.Set("language", cfg.Language)
	writer.Set("auto_refresh_interval", cfg.AutoRefreshInterval)
	writer.Set("show_top_nav_brand", cfg.ShowTopNavBrand)
	writer.Set("theme", cfg.Theme)
	writer.Set("border_style", cfg.BorderStyle)
	writer.Set("shell_proxy", cfg.ShellProxy)
	if cfg.StatusBarMetrics != nil {
		writer.Set("status_bar_metrics", cfg.StatusBarMetrics)
	}
	if cfg.FileDiffOptions != nil {
		writer.Set("file_diff_options", *cfg.FileDiffOptions)
	} else if writer.IsSet("file_diff_options") {
		// A typed nil writes YAML null instead of falling back to the old value.
		writer.Set("file_diff_options", cfg.FileDiffOptions)
	}
	// 订阅管理字段：subs 为订阅元数据列表，active_sub 为当前激活 UID
	if cfg.Subs == nil {
		writer.Set("subs", []interface{}{})
	} else {
		writer.Set("subs", cfg.Subs)
	}
	// Older clients replace subs on save, but round-trip unknown top-level keys.
	if records := subscriptionUsageRecords(cfg.Subs); len(records) > 0 || writer.IsSet(subscriptionUsageKey) {
		writer.Set(subscriptionUsageKey, records)
	}
	writer.Set("active_sub", cfg.ActiveSub)
	writer.Set("core", persistedCoreConfigFrom(cfg.Core))
	if cfg.Sync != (SyncConfig{}) || writer.IsSet("sync") {
		writer.Set("sync", cfg.Sync)
	}
	if len(cfg.SyncRevisions) > 0 || writer.IsSet("sync_revisions") {
		writer.Set("sync_revisions", cfg.SyncRevisions)
	}

	return writeConfigAtomically(destination, 0600, func(out io.Writer) error {
		var values bytes.Buffer
		if err := writer.WriteConfigTo(&values); err != nil {
			return err
		}
		var after yaml.Node
		if err := yaml.Unmarshal(values.Bytes(), &after); err != nil {
			return err
		}
		setYAMLTopLevelStringMap(&after, "device_aliases", cfg.DeviceAliases)
		setYAMLTopLevelStringSlice(&after, "pinned_groups", cfg.PinnedGroups)
		setYAMLTopLevelStringSlice(&after, "hidden_groups", cfg.HiddenGroups)
		setYAMLTopLevelValue(&after, "site_tests", cfg.SiteTests, len(cfg.SiteTests) == 0)
		setYAMLTopLevelValue(&after, "custom_unlock_probes", cfg.CustomUnlockProbes, len(cfg.CustomUnlockProbes) == 0)
		setYAMLTopLevelValue(&after, "auto_disconnect_on_switch", cfg.AutoDisconnect, cfg.AutoDisconnect == "" || cfg.AutoDisconnect == "none")
		setYAMLTopLevelStringMap(&after, "group_test_urls", cfg.GroupTestURLs)
		setYAMLTopLevelStringSlice(&after, "proxy_bypass", cfg.ProxyBypass)

		if len(bytes.TrimSpace(existing)) > 0 {
			var before yaml.Node
			if err := yaml.Unmarshal(existing, &before); err != nil {
				return err
			}
			if len(before.Content) == 0 {
				if _, err := out.Write(append(bytes.TrimSpace(existing), '\n')); err != nil {
					return err
				}
			} else if len(before.Content) == 1 && len(after.Content) == 1 {
				preserveConfigNode(before.Content[0], after.Content[0], "")
				after.HeadComment, after.FootComment = before.HeadComment, before.FootComment
			}
		}
		encoder := yaml.NewEncoder(out)
		encoder.SetIndent(2)
		if err := encoder.Encode(&after); err != nil {
			return err
		}
		return encoder.Close()
	})
}

func isCaseSensitiveMapField(field string) bool {
	switch field {
	case "device_aliases", "group_test_urls", "sync_revisions":
		return true
	default:
		return false
	}
}

// preserveConfigNode keeps comments and mapping order while using the newly
// serialized values. Subscription comments follow their UID when rows move.
func preserveConfigNode(before, after *yaml.Node, field string) {
	after.HeadComment, after.LineComment, after.FootComment = before.HeadComment, before.LineComment, before.FootComment
	if before.Kind == after.Kind && before.ShortTag() == after.ShortTag() {
		after.Style = before.Style
	}
	switch {
	case before.Kind == yaml.MappingNode && after.Kind == yaml.MappingNode:
		caseSensitive := isCaseSensitiveMapField(field)
		normKey := func(s string) string {
			if caseSensitive {
				return s
			}
			return strings.ToLower(s)
		}
		values := make(map[string]int, len(after.Content)/2)
		for i := 0; i < len(after.Content); i += 2 {
			k := normKey(after.Content[i].Value)
			if _, exists := values[k]; !exists {
				values[k] = i
			}
		}
		matched := make([]bool, len(after.Content))
		ordered := make([]*yaml.Node, 0, len(after.Content))
		for i := 0; i < len(before.Content); i += 2 {
			key := before.Content[i]
			name := normKey(key.Value)
			j, ok := values[name]
			if !ok {
				continue
			}
			matched[j] = true
			preserveConfigNode(before.Content[i+1], after.Content[j+1], strings.ToLower(key.Value))
			outKey := key
			if caseSensitive {
				outKey = after.Content[j]
			}
			ordered = append(ordered, outKey, after.Content[j+1])
		}
		for i := 0; i < len(after.Content); i += 2 {
			if !matched[i] {
				ordered = append(ordered, after.Content[i], after.Content[i+1])
			}
		}
		after.Content = ordered
	case field == "subs" && before.Kind == yaml.SequenceNode && after.Kind == yaml.SequenceNode:
		byUID := make(map[string]*yaml.Node, len(before.Content))
		for _, entry := range before.Content {
			if uid := subscriptionNodeUID(entry); uid != "" {
				byUID[uid] = entry
			}
		}
		for _, entry := range after.Content {
			if previous := byUID[subscriptionNodeUID(entry)]; previous != nil {
				preserveConfigNode(previous, entry, "")
			}
		}
	case before.Kind == yaml.SequenceNode && after.Kind == yaml.SequenceNode:
		for i := range min(len(before.Content), len(after.Content)) {
			var oldValue, newValue any
			if before.Content[i].Decode(&oldValue) == nil && after.Content[i].Decode(&newValue) == nil &&
				reflect.DeepEqual(oldValue, newValue) {
				preserveConfigNode(before.Content[i], after.Content[i], "")
			}
		}
	}
}

func subscriptionNodeUID(entry *yaml.Node) string {
	if entry.Kind == yaml.MappingNode {
		for i := 0; i < len(entry.Content); i += 2 {
			if strings.EqualFold(entry.Content[i].Value, "uid") {
				return entry.Content[i+1].Value
			}
		}
	}
	return ""
}

// setYAMLTopLevelStringMap sets or deletes a flat string map at the YAML root
// directly via yaml.Node so keys containing dots (such as IPv4 addresses) are not
// split by Viper's key delimiter.
func setYAMLTopLevelStringMap(doc *yaml.Node, key string, entries map[string]string) {
	if doc == nil {
		return
	}
	if len(doc.Content) == 0 {
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return
	}
	filtered := make([]*yaml.Node, 0, len(root.Content))
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			continue
		}
		filtered = append(filtered, root.Content[i], root.Content[i+1])
	}
	root.Content = filtered
	if len(entries) == 0 {
		return
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	mapNode := &yaml.Node{Kind: yaml.MappingNode}
	for _, k := range keys {
		mapNode.Content = append(mapNode.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: entries[k]},
		)
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		mapNode,
	)
}

func setYAMLTopLevelStringSlice(doc *yaml.Node, key string, items []string) {
	if doc == nil {
		return
	}
	if len(doc.Content) == 0 {
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return
	}
	filtered := make([]*yaml.Node, 0, len(root.Content))
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			continue
		}
		filtered = append(filtered, root.Content[i], root.Content[i+1])
	}
	root.Content = filtered
	if len(items) == 0 {
		return
	}
	seqNode := &yaml.Node{Kind: yaml.SequenceNode}
	for _, item := range items {
		seqNode.Content = append(seqNode.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: item})
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		seqNode,
	)
}

func setYAMLTopLevelValue(doc *yaml.Node, key string, value any, clearWhenEmpty bool) {
	if doc == nil {
		return
	}
	if len(doc.Content) == 0 {
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return
	}
	filtered := make([]*yaml.Node, 0, len(root.Content))
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			continue
		}
		filtered = append(filtered, root.Content[i], root.Content[i+1])
	}
	root.Content = filtered
	if clearWhenEmpty {
		return
	}
	raw, err := yaml.Marshal(value)
	if err != nil {
		return
	}
	var encoded yaml.Node
	if err := yaml.Unmarshal(raw, &encoded); err != nil || len(encoded.Content) == 0 {
		return
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		encoded.Content[0],
	)
}

func writeConfigAtomically(path string, mode os.FileMode, write func(io.Writer) error) error {
	return fsutil.WriteStreamAtomic(path, fsutil.WriteOptions{
		Perm:          mode,
		DirPerm:       0700,
		EnsureDir:     true,
		FollowSymlink: true,
		TempPattern:   ".mihosh-config-*",
	}, write)
}
