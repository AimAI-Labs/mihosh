package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/spf13/cobra"
)

var statusOutput string

var statusCmd = &cobra.Command{
	Use:  "status [--output json|table|plain]",
	Args: cobra.NoArgs,
	Example: `  mihosh status
  mihosh status --output json`,
	RunE: func(cmd *cobra.Command, args []string) error {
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
		if err := renderStatus(os.Stdout, snapshot, format); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.status.err_render"), err)
		}
		return nil
	},
}

func init() {
	statusCmd.Flags().StringVarP(&statusOutput, "output", "o", string(outputFormatPlain), "")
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
	SelectedGroups    []statusSelectedGroup `json:"selected_groups"`
}

func buildStatusSnapshot(mode string, conns model.ConnectionsResponse, mem model.MemoryResponse, proxies map[string]model.Proxy) statusSnapshot {
	var uploadSpeed int64
	var downloadSpeed int64
	for _, conn := range conns.Connections {
		uploadSpeed += conn.UploadSpeed
		downloadSpeed += conn.DownloadSpeed
	}

	return statusSnapshot{
		Mode:              mode,
		ActiveConnections: len(conns.Connections),
		UploadSpeed:       uploadSpeed,
		DownloadSpeed:     downloadSpeed,
		MemoryInuse:       mem.Inuse,
		MemoryOSLimit:     mem.OSLimit,
		SelectedGroups:    resolveSelectedGroups(proxies),
	}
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
