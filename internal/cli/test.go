package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
)

type testAction string

const (
	actionCurrent testAction = "current"
	actionNode    testAction = "node"
	actionGroup   testAction = "group"
)

var (
	testOutput      string
	testGroupOutput string
)

var testCmd = &cobra.Command{
	Use: "test [node <node-name> | group <group-name>] [--output json|table|plain]",
	Example: `  mihosh test
  mihosh test --output json
  mihosh test node HK --output table
  mihosh test group Auto --output json`,
	Args: func(cmd *cobra.Command, args []string) error {
		_, _, err := resolveTestAction(args)
		if err != nil {
			return wrapParameterError(err)
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := parseOutputFormat(testOutput)
		if err != nil {
			return wrapParameterError(err)
		}

		cfg, err := loadConfigOrDefault()
		if err != nil {
			return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.test.err_load_config"), err))
		}

		client, err := loadClientWithError(cfg)
		if err != nil {
			return wrapParameterError(err)
		}
		action, target, err := resolveTestAction(args)
		if err != nil {
			return wrapParameterError(err)
		}
		effectiveTestURL := cfg.TestURL
		if action == actionGroup && cfg.GroupTestURLs != nil {
			if custom := strings.TrimSpace(cfg.GroupTestURLs[target]); custom != "" {
				effectiveTestURL = custom
			}
		}
		proxySvc := service.NewProxyService(client, effectiveTestURL, cfg.Timeout)

		ep, err := resolveCommandEndpoint(cfg, client)
		if err != nil {
			return err
		}
		proxyURL := service.EndpointProxyURL(ep)
		if err := runTestAction(os.Stdout, proxySvc, proxyURL, action, target, format); err != nil {
			return wrapNetworkError(err)
		}
		return nil
	},
}

var testGroupCmd = &cobra.Command{
	Use:    "test-group <group> [--output json|table|plain]",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := parseOutputFormat(testGroupOutput)
		if err != nil {
			return wrapParameterError(err)
		}

		cfg, err := loadConfigOrDefault()
		if err != nil {
			return wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.test.err_load_config"), err))
		}

		client, err := loadClientWithError(cfg)
		if err != nil {
			return wrapParameterError(err)
		}
		effectiveTestURL := cfg.TestURL
		if cfg.GroupTestURLs != nil {
			if custom := strings.TrimSpace(cfg.GroupTestURLs[args[0]]); custom != "" {
				effectiveTestURL = custom
			}
		}
		proxySvc := service.NewProxyService(client, effectiveTestURL, cfg.Timeout)

		ep, err := resolveCommandEndpoint(cfg, client)
		if err != nil {
			return err
		}
		proxyURL := service.EndpointProxyURL(ep)
		if err := runTestAction(os.Stdout, proxySvc, proxyURL, actionGroup, args[0], format); err != nil {
			return wrapNetworkError(err)
		}
		return nil
	},
}

func init() {
	testCmd.Flags().StringVarP(&testOutput, "output", "o", string(outputFormatPlain), "")
	testGroupCmd.Flags().StringVarP(&testGroupOutput, "output", "o", string(outputFormatPlain), "")
}

func resolveTestAction(args []string) (testAction, string, error) {
	if len(args) == 0 {
		return actionCurrent, "", nil
	}

	if len(args) == 2 {
		switch args[0] {
		case string(actionNode):
			return actionNode, args[1], nil
		case string(actionGroup):
			return actionGroup, args[1], nil
		}
	}

	return "", "", fmt.Errorf("%s", i18n.T("cli.test.err_args"))
}

func runTestAction(w io.Writer, proxySvc *service.ProxyService, proxyAddress string, action testAction, target string, format outputFormat) error {
	switch action {
	case actionCurrent:
		proxies, err := proxySvc.GetProxies()
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.test.err_get_current"), err)
		}
		node, chain, found := resolveCurrentSelectedNode(proxies)
		if !found {
			return renderNoCurrentTestOutput(w, format)
		}

		// 先验证当前选中节点可测速，再保留原本的链路/IP信息输出格式。
		_, err = proxySvc.TestProxyDelay(node)
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.test.err_test_delay"), err)
		}

		ipInfo, err := proxySvc.GetIPInfo(proxyAddress)
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.test.err_get_ip"), err)
		}

		return renderCurrentTestOutput(w, node, chain, ipInfo, format)

	case actionNode:
		delay, err := proxySvc.TestProxyDelay(target)
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.test.err_test_delay"), err)
		}
		return renderNodeTestOutput(w, target, delay, format)

	case actionGroup:
		if err := proxySvc.TestGroupDelay(target); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.test.err_group_delay"), err)
		}
		return renderGroupTestOutput(w, target, format)
	}

	return fmt.Errorf("%s", i18n.Tf("cli.test.unsupported_action", action))
}

func renderNoCurrentTestOutput(w io.Writer, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(w, map[string]interface{}{
			"action": "current",
			"found":  false,
		})
	case outputFormatTable:
		tw := newTabWriter(w)
		if _, err := fmt.Fprintln(tw, "KEY\tVALUE"); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(tw, "ACTION\tcurrent"); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(tw, "FOUND\tfalse"); err != nil {
			return err
		}
		return tw.Flush()
	case outputFormatPlain:
		if _, err := fmt.Fprintln(w, i18n.T("cli.test.no_current_node")); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.test.unsupported_format", format))
	}
}

func renderCurrentTestOutput(w io.Writer, node string, chain []string, ipInfo *model.IPInfo, format outputFormat) error {
	group := ""
	if len(chain) > 0 {
		group = chain[0]
	}
	switch format {
	case outputFormatJSON:
		return writeJSON(w, map[string]interface{}{
			"action":          "current",
			"found":           true,
			"selection_group": group,
			"node":            node,
			"chain":           chain,
			"ip_info":         ipInfo,
			"ip_scope":        "mixed_port",
		})
	case outputFormatTable:
		tw := newTabWriter(w)
		if _, err := fmt.Fprintln(tw, "KEY\tVALUE"); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "ACTION\t%s\n", actionCurrent); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "SELECTION_GROUP\t%s\n", group); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "NODE\t%s\n", node); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "CHAIN\t%s\n", strings.Join(chain, " -> ")); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "IP\t%s\nIP_SCOPE\tmixed_port\n", ipInfo.IP); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "COUNTRY\t%s (%s)\n", ipInfo.Country, ipInfo.CountryCode); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "CITY\t%s\n", ipInfo.City); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "ASN\t%s\n", ipInfo.AS); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "ORG\t%s\n", ipInfo.Org); err != nil {
			return err
		}
		return tw.Flush()
	case outputFormatPlain:
		const contentWidth = 50
		labels := []string{i18n.T("cli.test.label_selection_group"), i18n.T("cli.test.label_node"), i18n.T("cli.test.label_chain"), i18n.T("cli.test.label_ip"), i18n.T("cli.test.label_country"), i18n.T("cli.test.label_city"), i18n.T("cli.test.label_asn"), i18n.T("cli.test.label_org")}
		labelWidth := maxDisplayWidth(labels)
		if labelWidth < 8 {
			labelWidth = 8
		}

		if _, err := fmt.Fprintln(w, "┌"+strings.Repeat("─", contentWidth+2)+"┐"); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_selection_group"), group, labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_node"), node, labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_chain"), strings.Join(chain, " -> "), labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_ip"), ipInfo.IP, labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_country"), fmt.Sprintf("%s (%s)", ipInfo.Country, ipInfo.CountryCode), labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_city"), ipInfo.City, labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_asn"), ipInfo.AS, labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, boxLine(i18n.T("cli.test.label_org"), ipInfo.Org, labelWidth, contentWidth)); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "└"+strings.Repeat("─", contentWidth+2)+"┘"); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.test.unsupported_format", format))
	}
}

func renderNodeTestOutput(w io.Writer, node string, delay int, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(w, map[string]interface{}{
			"action":   "node",
			"node":     node,
			"delay_ms": delay,
		})
	case outputFormatTable:
		tw := newTabWriter(w)
		if _, err := fmt.Fprintln(tw, "KEY\tVALUE"); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "ACTION\t%s\n", actionNode); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "NODE\t%s\n", node); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "DELAY_MS\t%d\n", delay); err != nil {
			return err
		}
		return tw.Flush()
	case outputFormatPlain:
		if _, err := fmt.Fprintln(w, i18n.Tf("cli.test.node_delay", node, delay)); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.test.unsupported_format", format))
	}
}

func renderGroupTestOutput(w io.Writer, group string, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(w, map[string]interface{}{
			"action": "group",
			"group":  group,
			"status": "completed",
		})
	case outputFormatTable:
		tw := newTabWriter(w)
		if _, err := fmt.Fprintln(tw, "KEY\tVALUE"); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "ACTION\t%s\n", actionGroup); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(tw, "GROUP\t%s\n", group); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(tw, "STATUS\tcompleted"); err != nil {
			return err
		}
		return tw.Flush()
	case outputFormatPlain:
		if _, err := fmt.Fprintln(w, i18n.Tf("cli.test.group_done", group)); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%s", i18n.Tf("cli.test.unsupported_format", format))
	}
}

func resolveCurrentSelectedNode(proxies map[string]model.Proxy) (string, []string, bool) {
	for _, root := range []string{"GLOBAL", "Proxy"} {
		if chain, found := model.ProxySnapshot(proxies).Chain(root); found {
			return chain[len(chain)-1], chain, true
		}
	}
	return "", nil, false
}

func boxLine(label, value string, labelWidth, width int) string {
	left := padDisplayRight(label, labelWidth) + ": "
	leftWidth := runewidth.StringWidth(left)
	valueWidth := width - leftWidth
	if valueWidth < 0 {
		valueWidth = 0
	}

	value = fitText(value, valueWidth)
	padding := width - leftWidth - runewidth.StringWidth(value)
	if padding < 0 {
		padding = 0
	}

	return fmt.Sprintf("│ %s%s%s │", left, value, strings.Repeat(" ", padding))
}

func padDisplayRight(s string, width int) string {
	current := runewidth.StringWidth(s)
	if current >= width {
		return s
	}
	return s + strings.Repeat(" ", width-current)
}

func maxDisplayWidth(items []string) int {
	max := 0
	for _, item := range items {
		w := runewidth.StringWidth(item)
		if w > max {
			max = w
		}
	}
	return max
}

func fitText(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}

	current := 0
	var out []rune
	for _, r := range s {
		w := runewidth.RuneWidth(r)
		if current+w > maxWidth-1 {
			break
		}
		out = append(out, r)
		current += w
	}
	return string(out) + "…"
}
