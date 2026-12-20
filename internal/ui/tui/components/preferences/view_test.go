package preferences

import (
	"slices"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

func TestRenderSettingsPagePreservesLayout(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")

	rendered := stripANSISettings(RenderSettingsPage(PageState{
		Config: &config.Config{
			TestURL: "http://example.com",
			Theme:   "tokyo-night",
		},
	}, 80, 20))

	lines := strings.Split(rendered, "\n")
	if len(MihoshSettingKeys) != 8 || MihoshSettingKeys[5] != "border-style" || MihoshSettingKeys[6] != "proxy-bypass" || MihoshSettingKeys[7] != "device-alias" {
		t.Fatalf("expected eight setting keys ending in border-style/proxy-bypass/device-alias, got %v", MihoshSettingKeys)
	}
	if MihoshSettingKeys[3] != "auto-refresh-interval" {
		t.Fatalf("expected auto-refresh-interval setting key, got %q", MihoshSettingKeys[3])
	}
	if MihoshSettingKeys[4] != "theme" {
		t.Fatalf("expected theme setting key, got %q", MihoshSettingKeys[4])
	}
	if !strings.Contains(lines[4], i18n.T("settings.panel_title")) {
		t.Fatalf("expected settings panel border on fifth line, got %q", lines[4])
	}
	if !strings.Contains(lines[5], i18n.T("settings.label.test_url")) {
		t.Fatalf("expected test-url row on sixth line, got %q", lines[5])
	}
}

func TestSettingsLogoUsesAvailableSpace(t *testing.T) {
	state := PageState{Config: &config.Config{}}
	asciiLastLine := mihoshLogo[strings.LastIndexByte(mihoshLogo, '\n')+1:]
	for _, tc := range []struct {
		name          string
		width, height int
		logoLastLine  string
		githubLabel   string
	}{
		{"wide", 80, 32, asciiLastLine, "https://github.com/AimAI-Labs/mihosh"},
		{"narrow", 36, 32, "mihosh", "github.com/AimAI-Lab~"},
		{"short", 80, 22, "mihosh", "https://github.com/AimAI-Labs/mihosh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := RenderSettingsPage(state, tc.width, tc.height)
			lines := strings.Split(ansi.Strip(view), "\n")
			require.Len(t, lines, tc.height)
			require.Empty(t, strings.TrimSpace(lines[tc.height-1]), "footer must stay clear")

			indent := strings.Repeat(" ", (tc.width-ansi.StringWidth(tc.logoLastLine))/2)
			logoEnd := slices.IndexFunc(lines, func(line string) bool {
				return strings.TrimRight(line, " ") == indent+tc.logoLastLine
			})
			require.NotEqual(t, -1, logoEnd, "logo must be centered")
			require.Less(t, logoEnd+3, tc.height-1, "version rows must fit above the footer")
			require.Empty(t, strings.TrimSpace(lines[logoEnd+1]))
			require.Equal(t, indent+"Mihosh "+model.Version, strings.TrimRight(lines[logoEnd+2], " "))
			require.Equal(t, indent+"Built: "+model.Date, strings.TrimRight(lines[logoEnd+3], " "))
			require.Equal(t, indent+tc.githubLabel, strings.TrimRight(lines[logoEnd+4], " "))
			require.Contains(t, view, "\x1b]8;;https://github.com/AimAI-Labs/mihosh\x1b\\")
			require.NotContains(t, view, "https://github.com/MetaCubeX/mihomo")
		})
	}
	embedded := ansi.Strip(RenderEmbedded(state, 80))
	require.NotContains(t, embedded, asciiLastLine)
	require.NotContains(t, embedded, "Mihosh "+model.Version)
}

func TestSettingsUpdateReminderPulsesWithoutMoving(t *testing.T) {
	i18n.Init()
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	first := layoutMihoshBranding("v9.8.7", 80, 18, 1)
	second := layoutMihoshBranding("v9.8.7", 80, 18, 1+brandingBlinkFrames)
	require.Equal(t, first.update, second.update)
	require.False(t, first.update.Empty())
	lines := strings.Split(ansi.Strip(first.content), "\n")
	updateRow := first.update.Min.Y - first.padding
	require.Equal(t, "↑ v9.8.7 · "+i18n.T("update.title"), lines[updateRow])
	require.Equal(t, "https://github.com/AimAI-Labs/mihosh", lines[updateRow+1])
	require.Equal(t, ansi.Strip(first.content), ansi.Strip(second.content))
	require.NotEqual(t, first.content, second.content)
}

func TestSettingsBrandingBackdrop(t *testing.T) {
	state := PageState{Config: &config.Config{}}
	for _, size := range [][2]int{{80, 32}, {36, 32}, {80, 22}, {24, 22}, {160, 32}} {
		width, height := size[0], size[1]
		state.brandingFrame = 0
		static := strings.Split(ansi.Strip(RenderSettingsPage(state, width, height)), "\n")
		for _, scene := range []struct {
			frame int
			glyph string
		}{
			{1, "∘"},
			{1 + brandingSceneFrames, "⠒"},
			{1 + 2*brandingSceneFrames, "·"},
		} {
			state.brandingFrame = scene.frame
			view := RenderSettingsPage(state, width, height)
			text := ansi.Strip(view)
			require.Contains(t, text, scene.glyph, "size %v, frame %d", size, scene.frame)
			lines := strings.Split(text, "\n")
			require.Len(t, lines, height)
			require.Empty(t, strings.TrimSpace(lines[height-1]))
			for row, line := range lines {
				require.LessOrEqual(t, ansi.StringWidth(line), width)
				content := strings.TrimRight(static[row], " ")
				label := strings.TrimLeft(content, " ")
				if label != "" {
					indent := len(content) - len(label)
					require.Equal(t, label, ansi.Cut(line, indent, ansi.StringWidth(content)))
				}
			}
			state.brandingFrame += 11
			require.NotEqual(t, text, ansi.Strip(RenderSettingsPage(state, width, height)))
		}
	}
}

func stripANSISettings(s string) string {
	var out strings.Builder
	inEscape := false
	for _, r := range s {
		if inEscape {
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		if r == '\x1b' {
			inEscape = true
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// TestRenderSettingsPage_MihomoTabShowsLoading 验证切换到 Mihomo 标签页但未加载时，显示加载提示而非配置项。
func TestRenderSettingsPage_MihomoTabShowsLoading(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")

	rendered := stripANSISettings(RenderSettingsPage(PageState{
		Config:       &config.Config{},
		ActiveTab:    1, // Mihomo 标签页
		MihomoLoaded: false,
	}, 80, 20))

	if !strings.Contains(rendered, i18n.T("settings.mihomo.loading")) {
		t.Fatalf("expected loading hint when Mihomo not loaded, got %q", rendered)
	}
	// 不应渲染 mixed-port 等配置项（未加载）
	if strings.Contains(rendered, i18n.T("settings.label.mixed-port")) {
		t.Fatalf("expected no mihomo setting rows while loading, got %q", rendered)
	}
}

// TestRenderSettingsPage_MihomoTabShowsConfig 验证加载完成后 Mihomo 标签页显示配置项。
func TestRenderSettingsPage_MihomoTabShowsConfig(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")

	rendered := stripANSISettings(RenderSettingsPage(PageState{
		Config:       &config.Config{},
		ActiveTab:    1, // Mihomo 标签页
		MihomoLoaded: true,
		MihomoConfig: nil, // 已加载但无数据：仍展示列表（值为空）
	}, 80, 24))

	if strings.Contains(rendered, i18n.T("settings.mihomo.loading")) {
		t.Fatalf("expected no loading hint when Mihomo loaded, got %q", rendered)
	}
	// 已加载时应渲染 external-controller 等配置项（标签较长会在窄宽下换行，故匹配稳定子串）
	if !strings.Contains(rendered, "external-controller") {
		t.Fatalf("expected external-controller row when loaded, got %q", rendered)
	}
}

// TestRenderSettingsPage_TabBarHasBorder 验证标签栏渲染了圆角边框。
func TestRenderSettingsPage_TabBarHasBorder(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")

	rendered := stripANSISettings(RenderSettingsPage(PageState{
		Config: &config.Config{},
	}, 80, 20))
	lines := strings.Split(rendered, "\n")

	if !strings.Contains(lines[0], "╭") || !strings.Contains(lines[0], "╮") {
		t.Fatalf("expected tab bar top border on line 0, got %q", lines[0])
	}
	if !strings.Contains(lines[1], i18n.T("settings.tab.mihosh")) || strings.Contains(lines[1], i18n.T("settings.tab.mihomo")) {
		t.Fatalf("expected tab labels on line 1, got %q", lines[1])
	}
	if !strings.Contains(lines[2], "╰") || !strings.Contains(lines[2], "╯") {
		t.Fatalf("expected tab bar bottom border on line 2, got %q", lines[2])
	}
}
