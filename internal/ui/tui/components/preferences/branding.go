package preferences

import (
	"image"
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
	brandingRippleFrames  = 14
	brandingBlinkFrames   = 4
)

type brandingRipple struct {
	origin     image.Point
	framesLeft int
}

type brandingRipples [4]brandingRipple

func (s State) UpdateReminderHit(x, y, width, height int) bool {
	if s.latestVersion == "" || s.activeTab != 0 || width < len("mihosh") {
		return false
	}
	area, point := s.brandingAt(x, y, width, height)
	return point.In(area.update)
}

func (s State) brandingAt(x, y, width, height int) (brandingLayout, image.Point) {
	base := renderSettingsPageBase(s.ToPageState(s.Config), width, true)
	baseHeight := lipgloss.Height(base)
	area := layoutMihoshBranding(s.latestVersion, width, height-baseHeight-1, s.brandingFrame)
	return area, image.Pt(x, y-baseHeight)
}

func (s *State) addBrandingRipple(x, y, width, height int) {
	if s.brandingFrame == 0 || width < 24 {
		return
	}
	area, point := s.brandingAt(x, y, width, height)
	if !point.In(area.field) {
		return
	}
	ripples := &s.brandingRipples
	copy(ripples[:], ripples[1:])
	ripples[len(ripples)-1] = brandingRipple{origin: point.Sub(area.field.Min), framesLeft: brandingRippleFrames}
}

func (s *State) ClearBrandingRipples() {
	s.brandingRipples = brandingRipples{}
}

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
		s.ClearBrandingRipples()
		return nil
	}
	for i, ripple := range s.brandingRipples {
		if ripple.framesLeft > 1 {
			s.brandingRipples[i].framesLeft--
		} else {
			s.brandingRipples[i] = brandingRipple{}
		}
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

func (r brandingRipple) strengthAt(x, y int) int {
	if r.framesLeft == 0 {
		return 0
	}
	// Terminal cells are roughly twice as tall as they are wide.
	distance := math.Hypot(float64(x-r.origin.X), 2*float64(y-r.origin.Y))
	radius := float64(2 * (brandingRippleFrames - r.framesLeft))
	strength := (r.framesLeft + 3) / 4
	switch {
	case math.Abs(distance-radius) <= 0.7:
		return min(3, strength)
	case radius >= 6 && math.Abs(distance-(radius-6)) <= 0.7:
		return min(2, strength)
	}
	return 0
}

func overlayBrandingRipples(grid []rune, width int, ripples brandingRipples) {
	if ripples == (brandingRipples{}) {
		return
	}
	glyphs := [...]rune{0, '⠄', '∙', '◦'}
	for i := range grid {
		x, y := i%width, i/width
		strength := 0
		for _, ripple := range ripples {
			strength = max(strength, ripple.strengthAt(x, y))
		}
		if strength > 0 {
			grid[i] = glyphs[strength]
		}
	}
}

func renderBrandingBackdrop(layout brandingLayout, frame int, ripples brandingRipples) string {
	lines := strings.Split(layout.content, "\n")
	fieldWidth, fieldHeight := layout.field.Dx(), layout.field.Dy()
	left, top := layout.field.Min.X, layout.field.Min.Y
	indent := layout.indent
	grid := brandingBackdrop(fieldWidth, fieldHeight, frame)
	overlayBrandingRipples(grid, fieldWidth, ripples)
	t := theme.Current()
	dim := lipgloss.NewStyle().Foreground(theme.Resolve(t.Dim))
	muted := lipgloss.NewStyle().Foreground(theme.Resolve(t.Muted))
	glyphs := map[rune]string{
		'·': dim.Render("·"), '∘': muted.Render("∘"),
		'⠂': dim.Render("⠂"), '⠆': dim.Render("⠆"), '⠒': muted.Render("⠒"),
		'⠄': dim.Render("⠄"), '∙': muted.Render("∙"),
		'◦': lipgloss.NewStyle().Foreground(theme.Resolve(t.Info)).Render("◦"),
	}
	var out strings.Builder
	out.WriteString(strings.Repeat("\n", top))
	for y := range fieldHeight {
		if y > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat(" ", left))
		var label string
		if row := y + top - layout.padding; row >= 0 && row < len(lines) {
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
