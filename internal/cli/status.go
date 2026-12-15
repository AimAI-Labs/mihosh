package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/spf13/cobra"
)

var (
	statusOutput   string
	statusFormat   string
	statusCompact  bool
	statusCacheTTL time.Duration
)

type statusWidgetFormat string

const (
	statusWidgetNone     statusWidgetFormat = ""
	statusWidgetTmux     statusWidgetFormat = "tmux"
	statusWidgetStarship statusWidgetFormat = "starship"
	statusWidgetWaybar   statusWidgetFormat = "waybar"
)

func parseStatusWidgetFormat(raw string) (statusWidgetFormat, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return statusWidgetNone, nil
	case "tmux":
		return statusWidgetTmux, nil
	case "starship":
		return statusWidgetStarship, nil
	case "waybar":
		return statusWidgetWaybar, nil
	default:
		return "", fmt.Errorf("%s", i18n.Tf("cli.status.unsupported_widget", raw))
	}
}

var statusCmd = &cobra.Command{
	Use:  "status [--output json|table|plain] [--format tmux|starship|waybar]",
	Args: cobra.NoArgs,
	Example: `  mihosh status
  mihosh status --output json
  mihosh status --format tmux --cache-ttl 2s
  mihosh status --format waybar`,
	RunE: func(cmd *cobra.Command, args []string) error {
		widget, err := parseStatusWidgetFormat(statusFormat)
		if err != nil {
			return wrapParameterError(err)
		}
		format, err := parseOutputFormat(statusOutput)
		if err != nil {
			return wrapParameterError(err)
		}

		cfg, err := loadConfigOrDefault()
		if err != nil {
			return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.status.err_load_config"), err))
		}

		client, err := loadClientWithError(cfg)
		if err != nil {
			return wrapParameterError(err)
		}

		cacheKey := statusCacheKey(controllerFlag, client.EndpointSnapshot().ExternalController)
		if statusCacheTTL > 0 {
			if cached, ok := readStatusCache(cacheKey, statusCacheTTL, time.Now()); ok {
				if widget != statusWidgetNone {
					return renderStatusWidget(cmdOut(cmd), cached, widget, statusCompact)
				}
				return renderStatus(cmdOut(cmd), cached, format)
			}
		}

		configs, err := client.GetConfigs()
		if err != nil {
			return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.status.err_get_configs"), err))
		}

		conns, err := client.GetConnections()
		if err != nil {
			return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.status.err_get_conns"), err))
		}

		mem, err := client.GetMemory()
		if err != nil {
			return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.status.err_get_memory"), err))
		}

		proxies, err := client.GetProxies()
		if err != nil {
			return wrapNetworkError(fmt.Errorf("%s: %w", i18n.T("cli.status.err_get_proxies"), err))
		}

		snapshot := buildStatusSnapshot(configs.Mode, *conns, *mem, proxies)
		if statusCacheTTL > 0 {
			_ = writeStatusCache(cacheKey, snapshot, time.Now())
		}
		if widget != statusWidgetNone {
			if err := renderStatusWidget(cmdOut(cmd), snapshot, widget, statusCompact); err != nil {
				return fmt.Errorf("%s: %w", i18n.T("cli.status.err_render"), err)
			}
			return nil
		}
		if err := renderStatus(cmdOut(cmd), snapshot, format); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.status.err_render"), err)
		}
		return nil
	},
}

func init() {
	statusCmd.Flags().StringVarP(&statusOutput, "output", "o", string(outputFormatPlain), "")
	statusCmd.Flags().StringVar(&statusFormat, "format", "", "")
	statusCmd.Flags().BoolVar(&statusCompact, "compact", false, "")
	statusCmd.Flags().DurationVar(&statusCacheTTL, "cache-ttl", 0, "")
}

type statusSelectedGroup struct {
	Name    string `json:"name"`
	Current string `json:"current"`
	Leaf    string `json:"leaf,omitempty"`
}

type statusSnapshot struct {
	Mode              string                `json:"mode"`
	ActiveConnections int                   `json:"active_connections"`
	UploadSpeed       int64                 `json:"upload_speed"`
	DownloadSpeed     int64                 `json:"download_speed"`
	MemoryInuse       int64                 `json:"memory_inuse"`
	MemoryOSLimit     int64                 `json:"memory_oslimit"`
	ActiveGroup       string                `json:"active_group,omitempty"`
	ActiveNode        string                `json:"active_node,omitempty"`
	ActiveDelay       int                   `json:"active_delay,omitempty"`
	SelectedGroups    []statusSelectedGroup `json:"selected_groups"`
}

func buildStatusSnapshot(mode string, conns model.ConnectionsResponse, mem model.MemoryResponse, proxies map[string]model.Proxy) statusSnapshot {
	var uploadSpeed int64
	var downloadSpeed int64
	for _, conn := range conns.Connections {
		uploadSpeed += conn.UploadSpeed
		downloadSpeed += conn.DownloadSpeed
	}
	selected := resolveSelectedGroups(proxies)
	activeGroup, activeNode, activeDelay := resolveActiveWidgetTarget(mode, selected, proxies)

	return statusSnapshot{
		Mode:              mode,
		ActiveConnections: len(conns.Connections),
		UploadSpeed:       uploadSpeed,
		DownloadSpeed:     downloadSpeed,
		MemoryInuse:       mem.Inuse,
		MemoryOSLimit:     mem.OSLimit,
		ActiveGroup:       activeGroup,
		ActiveNode:        activeNode,
		ActiveDelay:       activeDelay,
		SelectedGroups:    selected,
	}
}

func resolveActiveWidgetTarget(mode string, selected []statusSelectedGroup, proxies map[string]model.Proxy) (group, node string, delay int) {
	if strings.EqualFold(mode, "direct") {
		return "", "DIRECT", 0
	}
	preferredOrder := []string{"Proxy", "GLOBAL"}
	if strings.EqualFold(mode, "global") {
		preferredOrder = []string{"GLOBAL", "Proxy"}
	}
	for _, want := range preferredOrder {
		for _, g := range selected {
			if g.Name == want {
				node = g.Leaf
				if node == "" {
					node = g.Current
				}
				if p, ok := proxies[node]; ok && len(p.History) > 0 {
					for i := len(p.History) - 1; i >= 0; i-- {
						if p.History[i].Delay > 0 {
							delay = p.History[i].Delay
							break
						}
					}
				}
				return g.Name, node, delay
			}
		}
	}
	return "", "", 0
}

func resolveSelectedGroups(proxies map[string]model.Proxy) []statusSelectedGroup {
	groups := make([]statusSelectedGroup, 0, 2)
	for _, name := range []string{"GLOBAL", "Proxy"} {
		proxy, ok := proxies[name]
		if !ok {
			continue
		}

		group := statusSelectedGroup{
			Name:    name,
			Current: proxy.Now,
		}
		if chain, found := model.ProxySnapshot(proxies).Chain(name); found {
			group.Leaf = chain[len(chain)-1]
		}
		groups = append(groups, group)
	}
	return groups
}

func renderStatus(w io.Writer, snapshot statusSnapshot, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(w, snapshot)
	case outputFormatTable:
		return renderStatusTable(w, snapshot)
	case outputFormatPlain:
		renderStatusPlain(w, snapshot)
		return nil
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.status.unsupported_format", format))
	}
}

func renderStatusTable(w io.Writer, snapshot statusSnapshot) error {
	tw := newTabWriter(w)
	if _, err := fmt.Fprintln(tw, "KEY\tVALUE"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "MODE\t%s\n", snapshot.Mode); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "ACTIVE_CONNECTIONS\t%d\n", snapshot.ActiveConnections); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "UPLOAD_SPEED\t%s/s\n", utils.FormatBytes(snapshot.UploadSpeed)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "DOWNLOAD_SPEED\t%s/s\n", utils.FormatBytes(snapshot.DownloadSpeed)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "MEMORY\t%s / %s\n", utils.FormatBytes(snapshot.MemoryInuse), utils.FormatBytes(snapshot.MemoryOSLimit)); err != nil {
		return err
	}
	for _, group := range snapshot.SelectedGroups {
		if _, err := fmt.Fprintf(tw, "GROUP_%s\t%s\n", group.Name, formatSelectedGroupValue(group)); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func renderStatusPlain(w io.Writer, snapshot statusSnapshot) {
	_, _ = fmt.Fprintf(w, "%s: %s\n", i18n.T("cli.status.label_mode"), snapshot.Mode)
	_, _ = fmt.Fprintf(w, "%s: %d\n", i18n.T("cli.status.label_active_conns"), snapshot.ActiveConnections)
	_, _ = fmt.Fprintf(w, "%s: %s/s\n", i18n.T("cli.status.label_upload_speed"), utils.FormatBytes(snapshot.UploadSpeed))
	_, _ = fmt.Fprintf(w, "%s: %s/s\n", i18n.T("cli.status.label_download_speed"), utils.FormatBytes(snapshot.DownloadSpeed))
	_, _ = fmt.Fprintf(w, "%s: %s / %s\n", i18n.T("cli.status.label_memory"), utils.FormatBytes(snapshot.MemoryInuse), utils.FormatBytes(snapshot.MemoryOSLimit))
	if len(snapshot.SelectedGroups) == 0 {
		return
	}

	_, _ = fmt.Fprintln(w, i18n.T("cli.status.label_selected_groups"))
	for _, group := range snapshot.SelectedGroups {
		_, _ = fmt.Fprintf(w, "  %s: %s\n", group.Name, formatSelectedGroupValue(group))
	}
}

func formatSelectedGroupValue(group statusSelectedGroup) string {
	if group.Leaf == "" || group.Leaf == group.Current {
		return group.Current
	}
	return fmt.Sprintf("%s -> %s", group.Current, group.Leaf)
}

func widgetModeTitle(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "global":
		return "Global"
	case "direct":
		return "Direct"
	case "rule":
		return "Rule"
	default:
		if strings.TrimSpace(mode) == "" {
			return "Unknown"
		}
		return mode
	}
}

func renderStatusWidget(w io.Writer, snapshot statusSnapshot, widget statusWidgetFormat, compact bool) error {
	mode := widgetModeTitle(snapshot.Mode)
	node := snapshot.ActiveNode
	if node == "" && len(snapshot.SelectedGroups) > 0 {
		node = snapshot.SelectedGroups[0].Leaf
		if node == "" {
			node = snapshot.SelectedGroups[0].Current
		}
	}
	if node == "" {
		node = "--"
	}
	delayStr := ""
	if snapshot.ActiveDelay > 0 {
		delayStr = fmt.Sprintf(" %dms", snapshot.ActiveDelay)
	}
	speeds := fmt.Sprintf("↑%s/s ↓%s/s", utils.FormatBytes(snapshot.UploadSpeed), utils.FormatBytes(snapshot.DownloadSpeed))

	switch widget {
	case statusWidgetTmux:
		line := fmt.Sprintf("#[fg=cyan]%s#[default] · %s%s", mode, node, delayStr)
		if !compact {
			line += " " + speeds
		}
		_, err := fmt.Fprintln(w, line)
		return err
	case statusWidgetStarship:
		line := mode + "·" + node
		if snapshot.ActiveDelay > 0 {
			line += fmt.Sprintf("(%dms)", snapshot.ActiveDelay)
		}
		if !compact {
			line += " ↓" + utils.FormatBytes(snapshot.DownloadSpeed) + "/s"
		}
		_, err := fmt.Fprintln(w, line)
		return err
	case statusWidgetWaybar:
		text := mode + " · " + node + delayStr
		if !compact {
			text += " " + speeds
		}
		tooltip := fmt.Sprintf("Mode: %s\nNode: %s%s\nConnections: %d\n%s\nMemory: %s",
			mode, node, delayStr, snapshot.ActiveConnections, speeds, utils.FormatBytes(snapshot.MemoryInuse))
		payload := map[string]string{
			"text":    text,
			"tooltip": tooltip,
			"class":   strings.ToLower(mode),
			"alt":     strings.ToLower(mode),
		}
		return writeJSON(w, payload)
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.status.unsupported_widget", widget))
	}
}

type statusCacheFile struct {
	Entries map[string]statusCacheEntry `json:"entries"`
}

type statusCacheEntry struct {
	UpdatedAtUnixNano int64          `json:"updated_at"`
	Snapshot          statusSnapshot `json:"snapshot"`
}

func statusCacheKey(alias, endpoint string) string {
	if a := strings.ToLower(strings.TrimSpace(alias)); a != "" {
		return "alias:" + a
	}
	return "endpoint:" + strings.TrimSpace(endpoint)
}

func statusCachePath() (string, error) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "status-cache.json"), nil
}

func readStatusCache(key string, ttl time.Duration, now time.Time) (statusSnapshot, bool) {
	path, err := statusCachePath()
	if err != nil || ttl <= 0 {
		return statusSnapshot{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return statusSnapshot{}, false
	}
	var cache statusCacheFile
	if err := json.Unmarshal(data, &cache); err != nil {
		return statusSnapshot{}, false
	}
	entry, ok := cache.Entries[key]
	if !ok || entry.UpdatedAtUnixNano <= 0 {
		return statusSnapshot{}, false
	}
	age := now.Sub(time.Unix(0, entry.UpdatedAtUnixNano))
	if age < 0 || age > ttl {
		return statusSnapshot{}, false
	}
	return entry.Snapshot, true
}

func writeStatusCache(key string, snapshot statusSnapshot, now time.Time) error {
	path, err := statusCachePath()
	if err != nil {
		return err
	}
	cache := statusCacheFile{Entries: make(map[string]statusCacheEntry)}
	if data, readErr := os.ReadFile(path); readErr == nil {
		_ = json.Unmarshal(data, &cache)
		if cache.Entries == nil {
			cache.Entries = make(map[string]statusCacheEntry)
		}
	}
	cache.Entries[key] = statusCacheEntry{
		UpdatedAtUnixNano: now.UnixNano(),
		Snapshot:          snapshot,
	}
	encoded, err := json.Marshal(cache)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, encoded, fsutil.WriteOptions{Perm: 0600, DirPerm: 0700, EnsureDir: true})
}
