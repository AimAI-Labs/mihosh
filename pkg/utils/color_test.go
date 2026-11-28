package utils

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestHexToHSL(t *testing.T) {
	tests := []struct {
		name  string
		hex   string
		wantH float64
		wantS float64
		wantL float64
	}{
		{
			name:  "black",
			hex:   "#000000",
			wantH: 0,
			wantS: 0,
			wantL: 0,
		},
		{
			name:  "white",
			hex:   "#FFFFFF",
			wantH: 0,
			wantS: 0,
			wantL: 1.0,
		},
		{
			name:  "red",
			hex:   "#FF0000",
			wantH: 0,
			wantS: 1.0,
			wantL: 0.5,
		},
		{
			name:  "dark red (L < 0.5)",
			hex:   "#800000",
			wantH: 0,
			wantS: 1.0,
			wantL: 128.0 / 510.0,
		},
		{
			name:  "light red (L > 0.5)",
			hex:   "#FF8080",
			wantH: 0,
			wantS: 1.0,
			wantL: (255.0 + 128.0) / 510.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := HexToHSL(tt.hex)
			if err != nil {
				t.Errorf("HexToHSL() error = %v", err)
				return
			}
			diff := func(a, b float64) float64 {
				if a > b {
					return a - b
				}
				return b - a
			}
			if diff(got.H, tt.wantH) > 1e-6 || diff(got.S, tt.wantS) > 1e-6 || diff(got.L, tt.wantL) > 1e-6 {
				t.Errorf("HexToHSL(%s) = (%v, %v, %v), want (%v, %v, %v)", tt.hex, got.H, got.S, got.L, tt.wantH, tt.wantS, tt.wantL)
			}
		})
	}

	for _, bad := range []string{"invalid", "#ZZZZZZ", "#12345"} {
		if _, err := HexToHSL(bad); err == nil {
			t.Errorf("HexToHSL(%q) expected error, got nil", bad)
		}
	}
}

func TestHSLToHex(t *testing.T) {
	tests := []struct {
		name string
		hsl  HSL
		want string
	}{
		{
			name: "black",
			hsl:  HSL{0, 0, 0},
			want: "#000000",
		},
		{
			name: "white",
			hsl:  HSL{0, 0, 1.0},
			want: "#FFFFFF",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := HSLToHex(tt.hsl)
			if got != tt.want {
				t.Errorf("HSLToHex() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLighterColor(t *testing.T) {
	tests := []struct {
		name       string
		hex        string
		adjustment float64
		want       string
	}{
		{
			name:       "lighter blue",
			hex:        "#00BFFF",
			adjustment: 0.2,
			want:       "#4DD9FF",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LighterColor(tt.hex, tt.adjustment)
			if err != nil {
				t.Errorf("LighterColor() error = %v", err)
				return
			}
			if len(got) != 7 {
				t.Errorf("LighterColor() = %v, want 7 chars hex", got)
			}
		})
	}
}

func TestDarkerColor(t *testing.T) {
	tests := []struct {
		name       string
		hex        string
		adjustment float64
	}{
		{
			name:       "darker blue",
			hex:        "#00BFFF",
			adjustment: 0.2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DarkerColor(tt.hex, tt.adjustment)
			if err != nil {
				t.Errorf("DarkerColor() error = %v", err)
				return
			}
			if len(got) != 7 {
				t.Errorf("DarkerColor() = %v, want 7 chars hex", got)
			}
		})
	}
}

func TestContrastRatio(t *testing.T) {
	tests := []struct {
		name string
		hex1 string
		hex2 string
		min  float64
	}{
		{
			name: "black and white",
			hex1: "#000000",
			hex2: "#FFFFFF",
			min:  21.0,
		},
		{
			name: "same color",
			hex1: "#FFFFFF",
			hex2: "#FFFFFF",
			min:  1.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ContrastRatio(tt.hex1, tt.hex2)
			if err != nil {
				t.Errorf("ContrastRatio() error = %v", err)
				return
			}
			if got < tt.min {
				t.Errorf("ContrastRatio() = %v, want >= %v", got, tt.min)
			}
		})
	}
}

func TestMeetsWCAGAA(t *testing.T) {
	tests := []struct {
		name       string
		foreground string
		background string
		minRatio   float64
		want       bool
	}{
		{
			name:       "white on black meets AA",
			foreground: "#FFFFFF",
			background: "#000000",
			minRatio:   4.5,
			want:       true,
		},
		{
			name:       "gray on white does not meet AA",
			foreground: "#AAAAAA",
			background: "#FFFFFF",
			minRatio:   4.5,
			want:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MeetsWCAGAA(tt.foreground, tt.background, tt.minRatio)
			if err != nil {
				t.Errorf("MeetsWCAGAA() error = %v", err)
				return
			}
			if got != tt.want {
				t.Errorf("MeetsWCAGAA() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGenerateColorVariants(t *testing.T) {
	baseHex := "#00BFFF"
	lighterAdj := 0.2
	darkerAdj := 0.2

	lighter, darker, err := GenerateColorVariants(baseHex, lighterAdj, darkerAdj)
	if err != nil {
		t.Errorf("GenerateColorVariants() error = %v", err)
		return
	}

	if lighter == darker {
		t.Errorf("GenerateColorVariants() lighter=%v and darker=%v should be different", lighter, darker)
	}

	if lighter == baseHex || darker == baseHex {
		t.Errorf("GenerateColorVariants() variants should be different from base color")
	}
}

func TestColorStringsEqual(t *testing.T) {
	tests := []struct {
		name string
		c1   string
		c2   string
		want bool
	}{
		{
			name: "same colors",
			c1:   "#00BFFF",
			c2:   "#00BFFF",
			want: true,
		},
		{
			name: "same colors different case",
			c1:   "#00BFFF",
			c2:   "#00bfFF",
			want: true,
		},
		{
			name: "different colors",
			c1:   "#00BFFF",
			c2:   "#FF0000",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ColorStringsEqual(tt.c1, tt.c2)
			if got != tt.want {
				t.Errorf("ColorStringsEqual(%v, %v) = %v, want %v", tt.c1, tt.c2, got, tt.want)
			}
		})
	}
}

func TestRelativeLuminance(t *testing.T) {
	tests := []struct {
		name string
		hex  string
		min  float64
		max  float64
	}{
		{
			name: "black",
			hex:  "#000000",
			min:  0.0,
			max:  0.0,
		},
		{
			name: "white",
			hex:  "#FFFFFF",
			min:  1.0,
			max:  1.0,
		},
		{
			name: "red",
			hex:  "#FF0000",
			min:  0.2,
			max:  0.3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := RelativeLuminance(tt.hex)
			if err != nil {
				t.Errorf("RelativeLuminance() error = %v", err)
				return
			}
			if got < tt.min || got > tt.max {
				t.Errorf("RelativeLuminance() = %v, want between %v and %v", got, tt.min, tt.max)
			}
		})
	}
}

func TestHexToRGBToHex(t *testing.T) {
	testColors := []string{
		"#000000",
		"#FFFFFF",
		"#FF0000",
		"#00FF00",
		"#0000FF",
		"#00BFFF",
		"#9B59B6",
	}

	for _, original := range testColors {
		hsl, err := HexToHSL(original)
		if err != nil {
			t.Errorf("HexToHSL(%s) error = %v", original, err)
			continue
		}

		converted := HSLToHex(hsl)

		if !ColorStringsEqual(converted, original) {
			t.Errorf("HSL round-trip failed for %s: got %s", original, converted)
		}

		// Verify RGB components are in valid range
		r, g, b, err := hexToRGB(converted)
		if err != nil {
			t.Errorf("hexToRGB(%s) error = %v", converted, err)
			continue
		}
		if r < 0 || r > 255 || g < 0 || g > 255 || b < 0 || b > 255 {
			t.Errorf("RGB values out of range for %s: (%d,%d,%d)", converted, r, g, b)
		}
	}
}

func TestGetDelayColor(t *testing.T) {
	tests := []struct {
		delay int
		want  lipgloss.Color
	}{
		{-1, lipgloss.Color("#F7768E")},
		{0, lipgloss.Color("#565F89")},
		{1, lipgloss.Color("#73DACA")},
		{99, lipgloss.Color("#73DACA")},
		{100, lipgloss.Color("#9ECE6A")},
		{199, lipgloss.Color("#9ECE6A")},
		{200, lipgloss.Color("#E0AF68")},
		{399, lipgloss.Color("#E0AF68")},
		{400, lipgloss.Color("#FF9E64")},
		{799, lipgloss.Color("#FF9E64")},
		{800, lipgloss.Color("#F7768E")},
		{1500, lipgloss.Color("#F7768E")},
	}
	for _, tt := range tests {
		if got := GetDelayColor(tt.delay); got != tt.want {
			t.Errorf("GetDelayColor(%d) = %q, want %q", tt.delay, got, tt.want)
		}
	}

	positive := make(map[lipgloss.Color]bool, 5)
	for _, d := range []int{50, 150, 300, 600, 900} {
		positive[GetDelayColor(d)] = true
	}
	if len(positive) != 5 {
		t.Errorf("expected 5 distinct positive-delay colors, got %d", len(positive))
	}
}
