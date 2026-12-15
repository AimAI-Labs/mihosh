package controllers

import (
	"fmt"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type StatusSnapshot struct {
	Instance       string
	Address        string
	Version        string
	Mode           string
	ActiveGroup    string
	ActiveNode     string
	ActiveDelay    int
	Connections    int
	HasConns       bool
	Memory         int64
	HasMemory      bool
	Connected      bool
	Connecting     bool
	RuntimeControl bool
}

func RenderStatusPage(status StatusSnapshot, width, height int) string {
	t := theme.Current()
	muted := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted))
	accent := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Bold(true)
	success := lipgloss.NewStyle().Foreground(theme.Resolve(t.Success))
	warn := lipgloss.NewStyle().Foreground(theme.Resolve(t.Warning))

	connLabel := warn.Render(i18n.T("statusbar.disconnected"))
	if status.Connecting {
		connLabel = accent.Render(i18n.T("statusbar.connecting"))
	} else if status.Connected {
		connLabel = success.Render(i18n.T("controllers.status_connected"))
	}

	version := "--"
	if status.Version != "" {
		version = label(status.Version)
	}
	mode := "--"
	if status.Mode != "" {
		mode = label(status.Mode)
	}
	proxy := "--"
	if status.ActiveNode != "" {
		proxy = label(status.ActiveNode)
		if status.ActiveGroup != "" {
			proxy = label(status.ActiveGroup) + " · " + proxy
		}
		if status.ActiveDelay > 0 {
			proxy += fmt.Sprintf(" (%dms)", status.ActiveDelay)
		}
	}
	conns := "--"
	if status.HasConns {
		conns = fmt.Sprint(status.Connections)
	}
	memory := "--"
	if status.HasMemory {
		memory = utils.FormatBytes(status.Memory)
	}

	contentWidth := max(12, width-4)
	row := func(key, value string) string {
		line := muted.Render(i18n.T(key)+": ") + value
		return ansi.Truncate(line, contentWidth, "…")
	}

	badge := "[" + i18n.T("controllers.readonly_badge") + "]"
	badgeRendered := warn.Render(badge)
	titleKey := "controllers.status_title"
	scopeKey := "controllers.readonly_scope"
	if status.RuntimeControl {
		badgeRendered = success.Render("[" + i18n.T("controllers.rw_badge") + "]")
		titleKey = "controllers.status_title_rw"
		scopeKey = "controllers.rw_scope"
	}

	rows := []string{
		row("controllers.status_instance", accent.Render(label(status.Instance))+"  "+badgeRendered),
		row("controllers.status_address", label(status.Address)),
		row("controllers.status_connection", connLabel),
		row("controllers.status_version", version),
		row("controllers.status_mode", mode),
		row("controllers.status_active_proxy", proxy),
		row("controllers.status_connections", conns),
		row("controllers.status_memory", memory),
		"",
		ansi.Wrap(muted.Render(i18n.T(scopeKey)), contentWidth, ""),
		ansi.Wrap(muted.Render(i18n.T("controllers.readonly_switch_hint")), contentWidth, ""),
	}

	return renderBoundedPanel(i18n.T(titleKey), strings.Join(rows, "\n"), width, height)
}

func RenderReadOnlySubPage(instance string, width, height int) string {
	t := theme.Current()
	muted := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted))
	accent := lipgloss.NewStyle().Foreground(theme.Resolve(t.Primary)).Bold(true)
	contentWidth := max(12, width-4)

	rows := []string{
		accent.Render(ansi.Truncate(label(instance), contentWidth, "…")),
		"",
		ansi.Wrap(i18n.T("controllers.sub_readonly_body"), contentWidth, ""),
		"",
		ansi.Wrap(muted.Render(i18n.T("controllers.readonly_switch_hint")), contentWidth, ""),
	}

	return renderBoundedPanel(i18n.T("controllers.sub_readonly_title"), strings.Join(rows, "\n"), width, height)
}

func renderBoundedPanel(title, body string, width, height int) string {
	panelWidth := max(24, width)
	rendered := common.RenderTokyoPanel(title, body, panelWidth)
	lines := strings.Split(rendered, "\n")
	if height > 0 && len(lines) > height {
		lines = lines[:height]
	}
	if width > 0 && width < panelWidth {
		for i, line := range lines {
			lines[i] = ansi.Truncate(line, width, "")
		}
	}
	return strings.Join(lines, "\n")
}
