package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/spf13/cobra"
)

func newTraceCommand() *cobra.Command {
	var recordType string
	var port string
	var process string
	var probe bool
	var outputRaw string

	cmd := &cobra.Command{
		Use:  "trace <target>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(outputRaw)
			if err != nil {
				return wrapParameterError(err)
			}
			target := strings.TrimSpace(args[0])
			if target == "" {
				return wrapParameterError(fmt.Errorf("%s", i18n.T("cli.trace.err_empty_target")))
			}
			cfg, err := loadConfigOrDefault()
			if err != nil {
				return wrapConfigError(err)
			}
			client, err := loadClientWithError(cfg)
			if err != nil {
				return wrapParameterError(err)
			}
			ep, err := resolveCommandEndpoint(cfg, client)
			if err != nil {
				return err
			}
			var chains []profile.ProxyChain
			if strings.TrimSpace(controllerFlag) == "" {
				if edits, err := service.ReadChainEdits(); err == nil {
					chains = edits.Chains
				}
			}
			report, err := service.TraceRoute(cmd.Context(), client, service.EndpointProxyURL(ep), chains, service.TraceRequest{
				Target:     target,
				RecordType: recordType,
				Port:       port,
				Process:    process,
				Probe:      probe,
				Timeout:    cfg.Timeout,
			})
			if err != nil {
				return wrapNetworkError(err)
			}
			out := cmd.OutOrStdout()
			if out == nil {
				out = os.Stdout
			}
			return renderTraceReport(out, report, format)
		},
	}

	cmd.Flags().StringVar(&recordType, "type", "A", "")
	cmd.Flags().StringVar(&port, "port", "", "")
	cmd.Flags().StringVar(&process, "process", "", "")
	cmd.Flags().BoolVar(&probe, "probe", false, "")
	cmd.Flags().StringVarP(&outputRaw, "output", "o", string(outputFormatPlain), "")
	return cmd
}

func renderTraceReport(w io.Writer, report *service.TraceReport, format outputFormat) error {
	switch format {
	case outputFormatJSON:
		return writeJSON(w, report)
	case outputFormatTable:
		return renderTraceTable(w, report)
	default:
		return renderTracePlain(w, report)
	}
}

func renderTracePlain(w io.Writer, r *service.TraceReport) error {
	_, _ = fmt.Fprintf(w, "TARGET: %s\n", r.Target)
	if r.Host != "" {
		_, _ = fmt.Fprintf(w, "  Host: %s\n", r.Host)
	}
	if r.IP != "" {
		_, _ = fmt.Fprintf(w, "  IP:   %s\n", r.IP)
	}
	if r.Port != "" {
		_, _ = fmt.Fprintf(w, "  Port: %s\n", r.Port)
	}

	_, _ = fmt.Fprintln(w, "DNS:")
	switch {
	case r.DNSErr != "":
		_, _ = fmt.Fprintf(w, "  error: %s\n", r.DNSErr)
	case r.DNS == nil:
		_, _ = fmt.Fprintln(w, "  skipped (no domain)")
	case len(r.DNS.Answer) == 0:
		_, _ = fmt.Fprintf(w, "  status=%s (no answers)\n", model.DNSStatusName(r.DNS.Status))
	default:
		for _, ans := range r.DNS.Answer {
			tag := ""
			if cls := model.ClassifyDNSIP(ans.Data); cls != "" {
				tag = " [" + cls + "]"
			}
			_, _ = fmt.Fprintf(w, "  %s %s (TTL %ds)%s\n", model.DNSRecordTypeName(ans.Type), ans.Data, ans.TTL, tag)
		}
	}

	_, _ = fmt.Fprintln(w, "RULE:")
	switch {
	case r.RulesErr != "":
		_, _ = fmt.Fprintf(w, "  error: %s\n", r.RulesErr)
	case r.Match.Matched:
		_, _ = fmt.Fprintf(w, "  #%d %s,%s -> %s\n", r.Match.Index+1, r.Match.Rule.Type, r.Match.Rule.Payload, r.Match.Rule.Proxy)
	default:
		_, _ = fmt.Fprintln(w, "  no static rule matched")
	}
	if len(r.Match.SkippedDynamic) > 0 {
		_, _ = fmt.Fprintf(w, "  warning: unexpanded dynamic rules precede result: %s\n", strings.Join(r.Match.SkippedDynamic, ", "))
	}

	_, _ = fmt.Fprintln(w, "CHAIN:")
	if len(r.Chain) == 0 {
		_, _ = fmt.Fprintln(w, "  unavailable")
	} else {
		for i, hop := range r.Chain {
			prefix := "  -> "
			if i == 0 {
				prefix = "  "
			}
			extra := hop.Type
			if hop.Fixed != "" {
				extra += " [FIXED=" + hop.Fixed + "]"
			}
			if hop.Dialer != "" {
				extra += " dialer=" + hop.Dialer
			}
			_, _ = fmt.Fprintf(w, "%s%s (%s)\n", prefix, hop.Name, extra)
		}
	}
	if len(r.DialerChain) > 1 {
		_, _ = fmt.Fprintf(w, "  dialer-chain: %s\n", strings.Join(r.DialerChain, " -> "))
	}
	if r.Cyclic {
		_, _ = fmt.Fprintln(w, "  warning: cycle detected in policy/dialer chain")
	}
	if r.LeafLatency != nil {
		if r.LeafLatency.Samples > 0 {
			_, _ = fmt.Fprintf(w, "LATENCY: latest=%dms min=%dms avg=%dms max=%dms samples=%d timeouts=%d\n",
				r.LeafLatency.Latest, r.LeafLatency.Min, r.LeafLatency.Avg, r.LeafLatency.Max, r.LeafLatency.Samples, r.LeafLatency.Timeouts)
		} else {
			_, _ = fmt.Fprintf(w, "LATENCY: timeouts=%d (%s)\n", r.LeafLatency.Timeouts, r.LeafLatency.LastErr)
		}
	}
	if r.Probe != nil {
		_, _ = fmt.Fprintln(w, "PROBE:")
		if r.Probe.Err != "" {
			_, _ = fmt.Fprintf(w, "  url=%s error=%s (%dms)\n", r.Probe.URL, r.Probe.Err, r.Probe.DurationMs)
		} else {
			_, _ = fmt.Fprintf(w, "  url=%s status=%d tls=%s duration=%dms\n", r.Probe.URL, r.Probe.StatusCode, r.Probe.TLSVersion, r.Probe.DurationMs)
			if r.Probe.ExitIP != "" {
				_, _ = fmt.Fprintf(w, "  exit=%s %s %s %s\n", r.Probe.ExitIP, r.Probe.Country, r.Probe.City, r.Probe.Org)
			}
		}
	}
	return nil
}

func renderTraceTable(w io.Writer, r *service.TraceReport) error {
	rows := [][]string{
		{"STAGE", "VALUE"},
		{"Target", r.Target},
	}
	if r.DNS != nil && len(r.DNS.Answer) > 0 {
		answers := make([]string, 0, len(r.DNS.Answer))
		for _, ans := range r.DNS.Answer {
			answers = append(answers, ans.Data)
		}
		rows = append(rows, []string{"DNS", strings.Join(answers, ", ")})
	} else if r.DNSErr != "" {
		rows = append(rows, []string{"DNS", "ERR: " + r.DNSErr})
	}
	if r.Match.Matched {
		rows = append(rows, []string{"Rule", fmt.Sprintf("#%d %s,%s -> %s", r.Match.Index+1, r.Match.Rule.Type, r.Match.Rule.Payload, r.Match.Rule.Proxy)})
	} else {
		rows = append(rows, []string{"Rule", "unmatched"})
	}
	if len(r.Match.SkippedDynamic) > 0 {
		rows = append(rows, []string{"DynamicWarn", strings.Join(r.Match.SkippedDynamic, ", ")})
	}
	if len(r.Chain) > 0 {
		names := make([]string, 0, len(r.Chain))
		for _, h := range r.Chain {
			n := h.Name
			if h.Fixed != "" {
				n += "[FIXED]"
			}
			names = append(names, n)
		}
		rows = append(rows, []string{"Chain", strings.Join(names, " -> ")})
	}
	if r.LeafLatency != nil && r.LeafLatency.Samples > 0 {
		rows = append(rows, []string{"Latency", fmt.Sprintf("latest %dms (min %d / avg %d / max %d)", r.LeafLatency.Latest, r.LeafLatency.Min, r.LeafLatency.Avg, r.LeafLatency.Max)})
	}
	if r.Probe != nil {
		if r.Probe.Err != "" {
			rows = append(rows, []string{"Probe", "ERR: " + r.Probe.Err})
		} else {
			rows = append(rows, []string{"Probe", fmt.Sprintf("HTTP %d %s %dms", r.Probe.StatusCode, r.Probe.TLSVersion, r.Probe.DurationMs)})
		}
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(w, "%-14s %s\n", row[0], row[1]); err != nil {
			return err
		}
	}
	return nil
}
