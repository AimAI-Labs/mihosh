package layout

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestRenderNodeInfo_Normal(t *testing.T) {
	result := renderNodeInfo("Rule", "GLOBAL", "HK-01", 120, 120)
	if !strings.Contains(result, "Rule") {
		t.Errorf("expected 'Rule' in node info, got: %q", result)
	}
	if !strings.Contains(result, "GLOBAL") {
		t.Errorf("expected 'GLOBAL' in node info, got: %q", result)
	}
	if !strings.Contains(result, "HK-01") {
		t.Errorf("expected 'HK-01' in node info, got: %q", result)
	}
	if !strings.Contains(result, "120ms") {
		t.Errorf("expected '120ms' in node info, got: %q", result)
	}
	if !strings.Contains(result, "●") {
		t.Errorf("expected '●' marker in node info, got: %q", result)
	}
}

func TestRenderNodeInfo_NoData(t *testing.T) {
	result := renderNodeInfo("", "", "", 0, 120)
	if !strings.Contains(result, "--") {
		t.Errorf("expected '--' placeholder when no data, got: %q", result)
	}
}

func TestRenderNodeInfo_NoDelay(t *testing.T) {
	result := renderNodeInfo("Rule", "GLOBAL", "HK-01", 0, 120)
	if !strings.Contains(result, "--") {
		t.Errorf("expected '--' for no delay, got: %q", result)
	}
}

func TestRenderNodeInfo_LongNodeName(t *testing.T) {
	longName := "这是一个非常非常长的节点名称超过二十个字符"
	result := renderNodeInfo("Rule", "GLOBAL", longName, 100, 120)
	if strings.Contains(result, longName) {
		t.Errorf("expected long name to be truncated, got: %q", result)
	}
}

func TestRenderNodeInfo_NarrowWidth(t *testing.T) {
	result := renderNodeInfo("Rule", "GLOBAL", "HK-01", 120, 50)
	if strings.Contains(result, "GLOBAL") {
		t.Errorf("expected group name hidden on narrow width, got: %q", result)
	}
}

func TestRenderStatusBar_WithNodeInfo(t *testing.T) {
	bar := LayoutStatusBar(120, nil, 0, 0, "Rule", "GLOBAL", "HK-01", 120, false).Text
	if !strings.Contains(bar, "Rule") {
		t.Errorf("expected 'Rule' in status bar, got: %q", bar)
	}
	if !strings.Contains(bar, "HK-01") {
		t.Errorf("expected 'HK-01' in status bar, got: %q", bar)
	}
	if !strings.Contains(bar, "120ms") {
		t.Errorf("expected '120ms' in status bar, got: %q", bar)
	}
}

func TestStatusBarHitBoundsFollowVisibleText(t *testing.T) {
	const mode, group, node = "规则", "本地策略组", "测试节点"
	for _, width := range []int{13, 52, 100} {
		bar := LayoutStatusBar(width, nil, 0, 0, mode, group, node, 120, true)
		_, line, _ := strings.Cut(ansi.Strip(bar.Text), "\n")
		beforeIcon, _, visible := strings.Cut(line, "◉")
		if visible && bar.UpdateX != lipgloss.Width(beforeIcon) || !visible && bar.UpdateX != -1 {
			t.Fatalf("width %d: icon column %d disagrees with %q", width, bar.UpdateX, line)
		}
		nodeWidth := lipgloss.Width(renderNodeInfo(mode, group, node, 120, width))
		if bar.NodeEnd > nodeWidth || bar.NodeEnd > width || bar.NodeEnd == 0 {
			t.Fatalf("width %d: invalid node bound %d", width, bar.NodeEnd)
		}
	}
}

func TestRenderNodeInfo_FiveTierDelayColors(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(prev)
		theme.SetTheme("tokyo-night")
	})

	samples := []struct {
		delay int
		text  string
	}{
		{50, "50ms"},
		{150, "150ms"},
		{300, "300ms"},
		{600, "600ms"},
		{900, "900ms"},
	}

	for _, themeName := range []string{"tokyo-night", "catppuccin"} {
		theme.SetTheme(themeName)
		th := theme.Current()
		for tier, s := range samples {
			result := renderNodeInfo("Rule", "GLOBAL", "HK-01", s.delay, 120)
			want := lipgloss.NewStyle().Foreground(theme.Resolve(th.Latency[tier])).Render(s.text)
			if !strings.Contains(result, want) {
				t.Errorf("%s: renderNodeInfo(%dms) missing expected tier %d color sequence %q in %q", themeName, s.delay, tier, want, result)
			}
		}
	}
}
