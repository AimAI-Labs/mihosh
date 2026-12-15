package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

// noProxyBypass 是设置代理时排除的本地地址，避免本地请求走代理。
const noProxyBypass = "localhost,127.0.0.1,::1"

// proxyEnvVars 是开/关代理需要操作的变量名集合（大写 + 小写）。
// 大写为多数 CLI 工具约定，小写为 curl 等工具识别的写法，两者都设保证兼容。
var proxyEnvVars = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY",
	"http_proxy", "https_proxy", "all_proxy",
}

// noProxyEnvVars 是开/关时需要操作的 no_proxy 变量名。
var noProxyEnvVars = []string{"NO_PROXY", "no_proxy"}

// osLookupEnv 暴露为 package var，便于测试中替换 env 读取行为。
var osLookupEnv = os.LookupEnv

// proxyState 描述当前终端的代理状态。
type proxyState int

const (
	proxyStateNone    proxyState = iota // 无任何代理变量
	proxyStateFull                      // HTTP/HTTPS/ALL 全部设置且一致
	proxyStatePartial                   // 部分设置或值不一致
)

// detectProxyState 检查当前进程的代理环境变量，推断终端的代理状态。
// only 大写变量用于状态判定（小写与大写在 Windows 下等价，避免重复计数）。
func detectProxyState() (proxyState, string) {
	httpProxy, hasHTTP := osLookupEnv("HTTP_PROXY")
	httpsProxy, hasHTTPS := osLookupEnv("HTTPS_PROXY")
	allProxy, hasAll := osLookupEnv("ALL_PROXY")

	if !hasHTTP && !hasHTTPS && !hasAll {
		return proxyStateNone, ""
	}
	if httpProxy == "" && httpsProxy == "" && allProxy == "" {
		return proxyStateNone, ""
	}

	// 全部设置且非空且值一致 → Full；否则 Partial。
	if hasHTTP && hasHTTPS && hasAll && httpProxy != "" && httpProxy == httpsProxy && httpsProxy == allProxy {
		return proxyStateFull, httpProxy
	}

	// 取首个非空值作为展示用。
	first := httpProxy
	if first == "" {
		if httpsProxy != "" {
			first = httpsProxy
		} else {
			first = allProxy
		}
	}
	return proxyStatePartial, first
}

// proxySuccessStyle / proxyHintStyle 复用 errors.go 的 lipgloss 配色思路：
// 成功用绿色，提示用灰色，与项目既有错误渲染风格一致。
func proxySuccessStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Bold(true)
}

func proxyHintStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
}

var proxyOnCmd = &cobra.Command{
	Use:     "on",
	Args:    cobra.NoArgs,
	Example: `  eval "$(mihosh on)"`,
	RunE:    runProxyOn,
}

var proxyOffCmd = &cobra.Command{
	Use:     "off",
	Args:    cobra.NoArgs,
	Example: `  eval "$(mihosh off)"`,
	RunE:    runProxyOff,
}

func configuredProxyAddress() (string, error) {
	// 代理地址由 mihomo 配置文件的 mixed-port 派生；自动发现失败回退默认端口。
	// 先确保配置目录存在（首次运行）：on 是"开关"型命令，不应因缺配置卡住。
	if _, err := config.Load(); err != nil {
		if !errors.Is(err, config.ErrConfigNotFound) {
			return "", wrapConfigError(fmt.Errorf("%s: %w", i18n.T("cli.proxy.err_load_config"), err))
		}
	}

	addr := service.EndpointProxyURL(config.ResolveMihomoEndpoint())

	// 复用 doctor.go 的代理地址规范化：自动补 scheme、校验端口与协议。
	parsed, err := service.NormalizeProxyURL(addr)
	if err != nil {
		if strings.TrimSpace(addr) == "" {
			return "", wrapParameterError(fmt.Errorf("%s", i18n.T("cli.proxy.empty_address")))
		}
		return "", wrapParameterError(fmt.Errorf("%s", i18n.Tf("cli.proxy.invalid_address", addr)))
	}
	return parsed.String(), nil
}

func runProxyOn(cmd *cobra.Command, _ []string) error {
	addr, err := configuredProxyAddress()
	if err != nil {
		return err
	}
	writeProxyOn(cmd.OutOrStdout(), cmd.ErrOrStderr(), addr)
	return nil
}

func runProxyOff(cmd *cobra.Command, _ []string) error {
	writeProxyOff(cmd.OutOrStdout(), cmd.ErrOrStderr())
	return nil
}

// configuredProxyBypass resolves custom NO_PROXY destinations from Mihosh config with safe local fallback.
func configuredProxyBypass() string {
	cfg, err := config.Load()
	if err != nil {
		return noProxyBypass
	}
	return service.EffectiveProxyBypassString(cfg)
}

func writeProxyOnForShell(stdout, stderr io.Writer, addr, shell string) {
	bypass := configuredProxyBypass()
	if shell == "fish" {
		for _, name := range proxyEnvVars {
			_, _ = fmt.Fprintf(stdout, "set -gx %s %s\n", name, shellQuote(addr))
		}
		for _, name := range noProxyEnvVars {
			_, _ = fmt.Fprintf(stdout, "set -gx %s %s\n", name, shellQuote(bypass))
		}
		return
	}
	writeProxyOnWithBypass(stdout, stderr, addr, bypass)
}

func writeProxyOffForShell(stdout, stderr io.Writer, shell string) {
	if shell == "fish" {
		for _, name := range append(append([]string(nil), proxyEnvVars...), noProxyEnvVars...) {
			_, _ = fmt.Fprintf(stdout, "set -e %s\n", name)
		}
		return
	}
	writeProxyOff(stdout, stderr)
}

// writeProxyOn 写出 on 命令的全部输出：eval 语句到 stdout（供 eval 使用），
// 状态检测的友好提示到 stderr（供用户阅读，不污染 stdout）。
func writeProxyOn(stdout, stderr io.Writer, addr string) {
	writeProxyOnWithBypass(stdout, stderr, addr, configuredProxyBypass())
}

func writeProxyOnWithBypass(stdout, stderr io.Writer, addr, bypass string) {
	// 状态检测 → 友好提示写到 stderr。
	state, current := detectProxyState()
	switch state {
	case proxyStateFull:
		_, _ = fmt.Fprintln(stderr, proxySuccessStyle().Render(i18n.Tf("cli.proxy.already_on", current)))
	case proxyStatePartial:
		_, _ = fmt.Fprintln(stderr, proxyHintStyle().Render(i18n.Tf("cli.proxy.partial_on", addr)))
	}

	// eval 语句 → stdout。
	renderProxyOnStatements(stdout, addr, bypass)
}

// writeProxyOff 写出 off 命令的全部输出。
func writeProxyOff(stdout, stderr io.Writer) {
	// 状态检测 → 友好提示。
	state, current := detectProxyState()
	switch state {
	case proxyStateNone:
		_, _ = fmt.Fprintln(stderr, proxySuccessStyle().Render(i18n.T("cli.proxy.not_on")))
	default: // Full 或 Partial 都提示"即将关闭"。
		_, _ = fmt.Fprintln(stderr, proxyHintStyle().Render(i18n.Tf("cli.proxy.will_off", current)))
	}

	// 总是输出 unset 语句（幂等：未设置时 unset 也无副作用）。
	renderProxyOffStatements(stdout)
}

// renderProxyOnStatements 写出 bash/zsh 下设置代理环境变量的语句。
// bash 与 zsh 的 export/unset 语法完全兼容，输出统一。
func renderProxyOnStatements(w io.Writer, addr, noProxy string) {
	for _, name := range proxyEnvVars {
		_, _ = fmt.Fprintf(w, "export %s=%s\n", name, shellQuote(addr))
	}
	for i, name := range noProxyEnvVars {
		// Track each spelling separately, including the difference between empty and unset.
		prefix := "_mihosh_" + name
		_, _ = fmt.Fprintf(w, "if [ \"${%s_applied+x}\" != x ] || [ \"${%s-}\" != \"$%s_applied\" ]; then\n", prefix, name, prefix)
		_, _ = fmt.Fprintf(w, "  %s_set=${%s+x}\n  %s_old=${%s-}\n", prefix, name, prefix, name)
		_, _ = fmt.Fprintf(w, "  %s_base=${%s:-${%s-}}\n", prefix, name, noProxyEnvVars[1-i])
		_, _ = fmt.Fprintf(w, "  %s_applied=${%s:+\"$%s,\"}%s\nfi\n", prefix, prefix+"_base", prefix+"_base", shellQuote(noProxy))
	}
	for _, name := range noProxyEnvVars {
		_, _ = fmt.Fprintf(w, "export %s=\"$_mihosh_%s_applied\"\nunset _mihosh_%s_base\n", name, name, name)
	}
}

// renderProxyOffStatements 写出 bash/zsh 下清除代理环境变量的语句。
func renderProxyOffStatements(w io.Writer) {
	for _, name := range proxyEnvVars {
		_, _ = fmt.Fprintf(w, "unset %s\n", name)
	}
	for _, name := range noProxyEnvVars {
		prefix := "_mihosh_" + name
		_, _ = fmt.Fprintf(w, "if [ \"${%s_applied+x}\" = x ] && [ \"${%s+x}\" = x ] && [ \"$%s\" = \"$%s_applied\" ]; then\n", prefix, name, name, prefix)
		_, _ = fmt.Fprintf(w, "  if [ \"$%s_set\" = x ]; then export %s=\"$%s_old\"; else unset %s; fi\nfi\n", prefix, name, prefix, name)
		_, _ = fmt.Fprintf(w, "unset %s_set %s_old %s_applied\n", prefix, prefix, prefix)
	}
}

// shellQuote 用单引号包裹值并转义内部单引号。
// 单引号比双引号更安全：避免 $、` 等被 shell 解释。
// POSIX sh 单引号转义：' → '\”（关闭单引号、转义单引号、重开单引号）。
func shellQuote(s string) string {
	escaped := strings.ReplaceAll(s, "'", "'\\''")
	return "'" + escaped + "'"
}
