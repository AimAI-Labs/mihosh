package help

import (
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestRenderHelpPage_LatencyColors(t *testing.T) {
	// 初始化国际化，模拟真实运行环境
	i18n.Init()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(prev)
		theme.SetTheme("tokyo-night")
		i18n.SetLanguageOverride("")
	})

	sizes := []struct {
		width, height int
	}{
		{80, 24},
		{100, 30},
	}

	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, themeName := range []string{"tokyo-night", "catppuccin"} {
			theme.SetTheme(themeName)
			th := theme.Current()
			for _, sz := range sizes {
				output := RenderHelpPage(sz.width, sz.height)
				for i, c := range th.Latency {
					expectedDot := lipgloss.NewStyle().Foreground(theme.Resolve(c)).Render("●")
					if !strings.Contains(output, expectedDot) {
						t.Errorf("%s/%s (%dx%d): expected output to contain tier %d dot %q", lang, themeName, sz.width, sz.height, i, expectedDot)
					}
				}
				stripped := ansi.Strip(output)
				for _, key := range []string{
					"help.latency.excellent",
					"help.latency.good",
					"help.latency.fair",
					"help.latency.slow",
					"help.latency.very_slow",
				} {
					if want := i18n.T(key); !strings.Contains(stripped, want) {
						t.Errorf("%s/%s (%dx%d): expected output to contain %q", lang, themeName, sz.width, sz.height, want)
					}
				}
			}

			narrow := ansi.Strip(RenderHelpPage(40, 24))
			for _, line := range strings.Split(narrow, "\n") {
				if lipgloss.Width(line) > 40 {
					t.Errorf("%s/%s (40x24): line width %d exceeds 40: %q", lang, themeName, lipgloss.Width(line), line)
				}
			}
		}
	}
}

func TestVersionHelpContainsMovedDetailsAndCanScrollToEveryNote(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, language := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(language)
		ctx := HelpContext{CurrentPage: PageCore, CoreReleases: true, CorePlatform: "linux/amd64", CoreAsset: "mihomo-linux-amd64-compatible-v1.20.10.gz"}
		ctx.CoreReleaseNotes = []string{"v1.20.10", "2026-10-10 · 12.0 MiB", i18n.Tf("core.catalog.loaded", 10)}
		sections := buildHelpSections(ctx)
		var allNotes string
		for _, section := range sections {
			allNotes += strings.Join(section.notes, "\n")
		}
		for _, want := range append(ctx.CoreReleaseNotes, ctx.CorePlatform, ctx.CoreAsset, i18n.T("core.catalog.download_hint"), i18n.T("core.desc.activate"), i18n.T("core.catalog.more_hint"), i18n.T("core.catalog.fallback"), i18n.T("core.catalog.unverified")) {
			if !strings.Contains(allNotes, want) {
				t.Fatalf("help lost moved information: %q", want)
			}
		}
		for _, width := range []int{24, 80, 120} {
			ctx.ScrollOffset = 0
			_, limit := renderScrollablePopup(width, 24, ctx)
			if limit == 0 {
				t.Fatal("fixture should require scrolling")
			}
			var state State
			var seen string
			for offset := 0; offset <= limit; offset++ {
				ctx.ScrollOffset = state.Offset()
				view := ansi.Strip(renderPopup(width, 24, ctx))
				if lipgloss.Height(view) > 24 {
					t.Fatal("help exceeds terminal height")
				}
				for _, line := range strings.Split(view, "\n") {
					if lipgloss.Width(line) > width {
						t.Fatal("help exceeds terminal width")
					}
				}
				seen += view
				state = state.Scroll(1, width, 24, ctx)
			}
			if !strings.Contains(seen, "mihomo") || !strings.Contains(seen, "linux/") {
				t.Fatal("selected asset details cannot be reached by scrolling")
			}
			if state.Offset() != limit || state.Scroll(-limit-10, width, 24, ctx).Offset() != 0 {
				t.Fatal("help scrolling is not bounded")
			}
		}
	}
}

func TestHelpModalKeepsTitleAndHintsFixed(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, width := range []int{36, 120} {
			const height = 12
			ctx := HelpContext{CurrentPage: PageNodes}
			first, limit := renderScrollablePopup(width, height, ctx)
			if limit <= 0 {
				t.Fatal("short help should scroll")
			}
			ctx.ScrollOffset = limit
			last, _ := renderScrollablePopup(width, height, ctx)
			left, top, right, bottom := first.Dialog.Bounds()
			start := strings.Split(ansi.Strip(first.Overlay("")), "\n")
			end := strings.Split(ansi.Strip(last.Overlay("")), "\n")
			if !strings.Contains(start[top], i18n.T("help.popup_title")) || start[top] != end[top] {
				t.Fatalf("title missing from top border: %q", start[top])
			}
			if start[top+1] == end[top+1] {
				t.Fatal("scrolling should move the help content")
			}
			for y := top + 1 + first.HintTop; y < bottom-1; y++ {
				line := ansi.Cut(start[y], left+2, right-2)
				if strings.HasSuffix(line, " ") || start[y] != end[y] {
					t.Fatalf("footer moved or lost right alignment: %q", line)
				}
			}
			if !strings.Contains(end[bottom-2], i18n.T("help.close_hint")) {
				t.Fatal("close hint missing from the last content row")
			}
		}
	}
}

func TestHelpModalUsesCompactBounds(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, size := range [][2]int{{80, 24}, {120, 30}, {180, 60}} {
			w, h := size[0], size[1]
			popup, _ := renderScrollablePopup(w, h, HelpContext{CurrentPage: PageNodes})
			left, top, right, bottom := popup.Dialog.Bounds()
			if right-left > min(88, w*3/4) || bottom-top > min(24, h*3/4) {
				t.Fatalf("%dx%d help too large for %dx%d", right-left, bottom-top, w, h)
			}
			if left != (w-(right-left))/2 || top != (h-(bottom-top))/2 {
				t.Fatal("help should stay centered")
			}
		}
		short, limit := renderScrollablePopup(180, 60, HelpContext{CurrentPage: PageNodes, NodesFilterMode: true})
		_, top, _, bottom := short.Dialog.Bounds()
		if limit != 0 || bottom-top >= 24 {
			t.Fatal("short help should fit without filling the height limit")
		}
	}
}

func TestHelpModalSubPageLayoutSeparatesColumnsAndKeyDesc(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })

	innerLines := func(view string, left, top, right, bottom int) []string {
		all := strings.Split(ansi.Strip(view), "\n")
		lines := make([]string, 0, max(0, bottom-top-2))
		for y := top + 1; y < bottom-1 && y < len(all); y++ {
			lines = append(lines, ansi.Cut(all[y], left+2, right-2))
		}
		return lines
	}

	ctx := HelpContext{CurrentPage: PageSub}

	i18n.SetLanguageOverride("zh-CN")
	zhPopup, _ := renderScrollablePopup(120, 30, ctx)
	zhOut := ansi.Strip(zhPopup.Dialog.View())
	t.Logf("zh-CN 120x30 sub help:\n%s", zhOut)
	if strings.Contains(zhOut, "Enter / 双击激活") {
		t.Fatalf("key and description collided without spacing:\n%s", zhOut)
	}
	left, top, right, bottom := zhPopup.Dialog.Bounds()
	zhInner := strings.Join(innerLines(zhOut, left, top, right, bottom), "\n")
	for _, want := range []string{"Enter / 双击  激活", "Tab / Shift+Tab", "控制器与实例切换", " │ "} {
		if !strings.Contains(zhInner, want) {
			t.Fatalf("expected %q in zh-CN sub help body:\n%s", want, zhInner)
		}
	}
	if lipgloss.Height(zhOut) > 30 {
		t.Fatalf("unexpected dialog height %d", lipgloss.Height(zhOut))
	}
	if bottom-top > 24 {
		t.Fatalf("expected modal height <= 24, got %d", bottom-top)
	}
	for _, line := range strings.Split(zhOut, "\n") {
		if lipgloss.Width(line) > 120 {
			t.Fatalf("line width %d exceeds 120: %q", lipgloss.Width(line), line)
		}
	}

	i18n.SetLanguageOverride("en-US")
	enPopup, _ := renderScrollablePopup(120, 30, ctx)
	enOut := ansi.Strip(enPopup.Dialog.View())
	enLeft, enTop, enRight, enBottom := enPopup.Dialog.Bounds()
	enInner := strings.Join(innerLines(enOut, enLeft, enTop, enRight, enBottom), "\n")
	for _, want := range []string{"Enter / Double-click  activate", "Tab / Shift+Tab"} {
		if !strings.Contains(enInner, want) {
			t.Fatalf("expected %q in en-US sub help body:\n%s", want, enInner)
		}
	}

	i18n.SetLanguageOverride("zh-CN")
	narrowPopup, _ := renderScrollablePopup(40, 24, ctx)
	narrowOut := ansi.Strip(narrowPopup.Dialog.View())
	nLeft, nTop, nRight, nBottom := narrowPopup.Dialog.Bounds()
	narrowInner := strings.Join(innerLines(narrowOut, nLeft, nTop, nRight, nBottom), "\n")
	if strings.Contains(narrowInner, " │ ") {
		t.Fatalf("expected single-column layout at 40x24:\n%s", narrowInner)
	}
	for _, line := range strings.Split(narrowOut, "\n") {
		if lipgloss.Width(line) > 40 {
			t.Fatalf("narrow line width %d exceeds 40: %q", lipgloss.Width(line), line)
		}
	}
}
