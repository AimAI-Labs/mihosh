package preferences

import (
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	brandingFrameInterval = 125 * time.Millisecond
	brandingSceneFrames   = 96
	brandingCycleFrames   = 3 * brandingSceneFrames
)

func (s *State) StartBranding() tea.Cmd {
	if s.brandingTickPending {
		return nil
	}
	if s.brandingFrame == 0 {
		s.brandingFrame = 1
	}
	s.brandingTickPending = true
	return tea.Tick(brandingFrameInterval, func(time.Time) tea.Msg { return messages.BrandingTickMsg{} })
}

func (s *State) AdvanceBranding(visible bool) tea.Cmd {
	s.brandingTickPending = false
	if !visible {
		return nil
	}
	s.brandingFrame = s.brandingFrame%brandingCycleFrames + 1
	return s.StartBranding()
}

// The scenes take visual inspiration from https://paulrobello.github.io/termflix/.
func brandingBackdrop(width, height, frame int) []rune {
	grid := make([]rune, width*height)
	phase := float64(frame%brandingSceneFrames) / brandingSceneFrames
	set := func(x, y int, glyph rune) {
		if x >= 0 && x < width && y >= 0 && y < height {
			grid[y*width+x] = glyph
		}
	}
	switch frame / brandingSceneFrames {
	case 0: // Starfield
		stars := rand.New(rand.NewPCG(17, 43))
		for range width {
			x, y := stars.Float64()-0.5, stars.Float64()-0.5
			depth := 0.3 + math.Mod(stars.Float64()-2*phase+2, 1)
			glyph := '·'
			if depth < 0.72 {
				glyph = '∘'
			}
			set(int(math.Floor((0.5+x/depth)*float64(width))), int(math.Floor((0.5+y/depth)*float64(height))), glyph)
		}
	case 1: // Aurora
		t := phase * 2 * math.Pi
		for x := range width {
			u := float64(x) / float64(width-1)
			wave := 0.5 + 0.24*math.Sin(9*u+t) + 0.13*math.Sin(17*u-t)
			y := int(wave * float64(height))
			set(x, y, '⠒')
			if x%2 == 0 {
				set(x, y-1, '⠂')
				set(x, y+1, '⠆')
			}
		}
	case 2: // Radar
		const turn = 2 * math.Pi
		for y := range height {
			dy := 2*(float64(y)+0.5)/float64(height) - 1
			for x := range width {
				dx := 2*(float64(x)+0.5)/float64(width) - 1
				distance := math.Hypot(dx, dy)
				if distance > 1 {
					continue
				}
				trail := math.Mod(2*turn*phase-math.Atan2(dy, dx)+turn, turn)
				switch {
				case trail < 0.15:
					set(x, y, '∘')
				case trail < 0.6 && (x+y)%2 == 0:
					set(x, y, '⠂')
				case math.Abs(distance-0.95) < 0.035 || math.Abs(distance-0.7) < 0.025:
					set(x, y, '·')
				}
			}
		}
	}
	return grid
}

func renderBrandingBackdrop(content string, width, height, indent, padding, frame int) string {
	lines := strings.Split(content, "\n")
	top := min(padding, 3)
	bottom := min(height-padding-len(lines), 2)
	fieldWidth := min(width, 76)
	fieldHeight := top + len(lines) + bottom
	left := (width - fieldWidth) / 2
	grid := brandingBackdrop(fieldWidth, fieldHeight, frame)
	t := theme.Current()
	dim := lipgloss.NewStyle().Foreground(theme.Resolve(t.Dim))
	muted := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted))
	glyphs := map[rune]string{
		'·': dim.Render("·"), '∘': muted.Render("∘"),
		'⠂': dim.Render("⠂"), '⠆': dim.Render("⠆"), '⠒': muted.Render("⠒"),
	}
	var out strings.Builder
	out.WriteString(strings.Repeat("\n", padding-top))
	for y := range fieldHeight {
		if y > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat(" ", left))
		var label string
		if row := y - top; row >= 0 && row < len(lines) {
			label = lines[row]
		}
		labelEnd := indent + lipgloss.Width(label)
		for x := left; x < max(left+fieldWidth, labelEnd); x++ {
			// Preserve the foreground and its hyperlinks as one span with clear margins.
			if label != "" && x == indent {
				out.WriteString(label)
				x = labelEnd - 1
				continue
			}
			glyph := grid[y*fieldWidth+x-left]
			if glyph == 0 || (label != "" && (x == indent-1 || x == labelEnd)) {
				out.WriteByte(' ')
			} else {
				out.WriteString(glyphs[glyph])
			}
		}
	}
	return out.String()
}
