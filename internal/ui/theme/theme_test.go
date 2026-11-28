package theme

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestBuiltinThemesComplete(t *testing.T) {
	names := Names()
	if len(names) != len(builtinThemes) {
		t.Fatalf("Names() count = %d, builtinThemes count = %d (catalog and palette map diverged)", len(names), len(builtinThemes))
	}
	for _, name := range names {
		th, ok := builtinThemes[name]
		if !ok {
			t.Errorf("theme %q in Names() but not in builtinThemes", name)
		}
		if th.Name != name ||
			th.Foreground == "" || th.Muted == "" || th.Dim == "" || th.Bright == "" ||
			th.Background == "" || th.Surface == "" || th.Overlay == "" || th.Selected == "" ||
			th.Primary == "" || th.Secondary == "" ||
			th.Success == "" || th.Warning == "" || th.Danger == "" || th.Info == "" ||
			th.Orange == "" || th.Purple == "" || th.Border == "" || th.Active == "" {
			t.Errorf("theme %q has empty or mismatched fields", name)
		}
		seenLatency := make(map[lipgloss.Color]bool, len(th.Latency))
		for i, c := range th.Latency {
			if c == "" {
				t.Errorf("theme %q Latency[%d] is empty", name, i)
			}
			if seenLatency[c] {
				t.Errorf("theme %q has duplicate Latency color %q", name, c)
			}
			seenLatency[c] = true
		}
		if th.Latency[len(th.Latency)-1] != th.Danger {
			t.Errorf("theme %q Latency[4] = %q, want Danger %q", name, th.Latency[len(th.Latency)-1], th.Danger)
		}
	}
}

func TestCurrentNameDefault(t *testing.T) {
	if CurrentName() != "tokyo-night" {
		t.Fatalf("expected default tokyo-night, got %q", CurrentName())
	}
}

func TestSetThemeValid(t *testing.T) {
	defer SetTheme("tokyo-night")
	if !SetTheme("catppuccin") {
		t.Fatal("SetTheme(catppuccin) returned false")
	}
	if CurrentName() != "catppuccin" {
		t.Fatalf("expected catppuccin, got %q", CurrentName())
	}
	th := Current()
	if th.Name != "catppuccin" {
		t.Fatalf("Current().Name = %q, want catppuccin", th.Name)
	}
}

func TestSetThemeInvalid(t *testing.T) {
	before := CurrentName()
	if SetTheme("nonexistent") {
		t.Fatal("SetTheme(nonexistent) returned true")
	}
	if CurrentName() != before {
		t.Fatalf("current theme changed after invalid set: %q -> %q", before, CurrentName())
	}
}

func TestIsValid(t *testing.T) {
	for _, name := range Names() {
		if !IsValid(name) {
			t.Errorf("IsValid(%q) = false, want true", name)
		}
	}
	if IsValid("nonexistent") {
		t.Error("IsValid(nonexistent) = true, want false")
	}
}

func TestNamesStableOrder(t *testing.T) {
	want := []string{
		"tokyo-night",
		"dark",
		"light",
		"solarized-dark",
		"solarized-light",
		"colorblind-dark",
		"colorblind-light",
		"terminal",
		"catppuccin",
		"catppuccin-latte",
		"gruvbox",
		"gruvbox-light",
		"nord",
		"dracula",
		"kanagawa",
		"one-dark",
		"rose-pine",
		"everforest",
	}
	got := Names()
	if len(got) != len(want) {
		t.Fatalf("Names() len = %d, want %d", len(got), len(want))
	}
	for i, n := range want {
		if got[i] != n {
			t.Fatalf("Names()[%d] = %q, want %q", i, got[i], n)
		}
	}
}

func TestGetReturnsPaletteWithoutMutatingCurrent(t *testing.T) {
	defer SetTheme("tokyo-night")
	SetTheme("tokyo-night")

	got, ok := Get("solarized-dark")
	if !ok {
		t.Fatal("Get(solarized-dark) returned ok=false")
	}
	if got.Name != "solarized-dark" || got.Background != lipgloss.Color("#002B36") {
		t.Fatalf("unexpected palette from Get(solarized-dark): %+v", got)
	}
	if CurrentName() != "tokyo-night" {
		t.Fatalf("Get() mutated current theme to %q", CurrentName())
	}

	if _, ok := Get("nonexistent"); ok {
		t.Fatal("Get(nonexistent) returned ok=true")
	}
}

func TestTerminalThemeUsesNativeANSIColors(t *testing.T) {
	th, ok := Get("terminal")
	if !ok {
		t.Fatal("Get(terminal) returned ok=false")
	}
	if Resolve(th.Primary) != th.Primary || Resolve(th.Background) != th.Background {
		t.Fatalf("expected terminal ANSI colors to pass through Resolve unchanged")
	}
}

func TestThemeReturnsColorValues(t *testing.T) {
	defer SetTheme("tokyo-night")
	SetTheme("dracula")
	th := Current()
	if string(th.Primary) == "" {
		t.Error("Current().Primary is empty")
	}
	if th.Primary != lipgloss.Color("#BD93F9") {
		t.Errorf("Theme().Primary = %q, want #BD93F9", th.Primary)
	}
}

func TestResolveMatchesLipglossProfilesAndHandlesInvalidColors(t *testing.T) {
	prev := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(prev)

	for _, profile := range []termenv.Profile{
		termenv.TrueColor,
		termenv.ANSI256,
		termenv.ANSI,
		termenv.Ascii,
	} {
		lipgloss.SetColorProfile(profile)
		for _, hex := range []lipgloss.Color{"#7AA2F7", "#BD93F9", "#F7768E", "#9ECE6A"} {
			want := lipgloss.NewStyle().Foreground(hex).Render("mihosh")
			got := lipgloss.NewStyle().Foreground(Resolve(hex)).Render("mihosh")
			if got != want {
				t.Fatalf("profile=%v color=%s render mismatch: got %q, want %q", profile, hex, got, want)
			}
		}
	}

	for _, raw := range []lipgloss.Color{"", "12", "#zzzzzz", "#12"} {
		if got := Resolve(raw); got != raw {
			t.Fatalf("Resolve(%q) = %#v, want original input", raw, got)
		}
	}
}

func TestDelayTierAndDelayColor(t *testing.T) {
	tierCases := []struct {
		delay int
		want  int
	}{
		{-10, -1},
		{-1, -1},
		{0, -1},
		{1, 0},
		{99, 0},
		{100, 1},
		{199, 1},
		{200, 2},
		{399, 2},
		{400, 3},
		{799, 3},
		{800, 4},
		{2000, 4},
	}
	for _, tc := range tierCases {
		if got := DelayTier(tc.delay); got != tc.want {
			t.Errorf("DelayTier(%d) = %d, want %d", tc.delay, got, tc.want)
		}
	}

	for _, name := range []string{"tokyo-night", "light", "rose-pine", "colorblind-dark", "colorblind-light", "terminal"} {
		th, ok := Get(name)
		if !ok {
			t.Fatalf("Get(%q) failed", name)
		}
		if got := th.DelayColor(-1); got != th.Danger {
			t.Errorf("%s: DelayColor(-1) = %q, want Danger %q", name, got, th.Danger)
		}
		if got := th.DelayColor(0); got != th.Muted {
			t.Errorf("%s: DelayColor(0) = %q, want Muted %q", name, got, th.Muted)
		}
		samples := []int{50, 150, 300, 600, 900}
		for tier, d := range samples {
			if got := th.DelayColor(d); got != th.Latency[tier] {
				t.Errorf("%s: DelayColor(%d) = %q, want Latency[%d] %q", name, d, got, tier, th.Latency[tier])
			}
		}
	}

	termTheme, _ := Get("terminal")
	for i, c := range termTheme.Latency {
		if Resolve(c) != c {
			t.Errorf("terminal Latency[%d] %q did not pass through Resolve unchanged", i, c)
		}
	}

	defer SetTheme("tokyo-night")
	SetTheme("catppuccin")
	catTheme, _ := Get("catppuccin")
	if got := DelayColor(250); got != catTheme.Latency[2] {
		t.Errorf("package DelayColor(250) under catppuccin = %q, want %q", got, catTheme.Latency[2])
	}
}
