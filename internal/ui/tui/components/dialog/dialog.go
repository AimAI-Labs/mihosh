// Package dialog provides placement and composition for page-owned dialogs.
package dialog

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Dialog places rendered content within a viewport. It owns no interaction state.
type Dialog struct {
	content       string
	width, height int
	top           int
	left          *int
	clip          bool
}

// New creates a horizontally and vertically centered dialog.
func New(content string, width, height int) Dialog {
	return Dialog{content: content, width: width, height: height, top: -1}
}

// Below places a dialog at top, moving it up if necessary to fit the viewport.
func (d Dialog) Below(top int) Dialog {
	d.top = max(0, top)
	return d
}

// AtColumn aligns a dialog to a column, shifting left if needed to fit.
func (d Dialog) AtColumn(left int) Dialog {
	d.left = &left
	return d
}

// Clipped limits the dialog to the viewport, for scrollable forms and help.
func (d Dialog) Clipped() Dialog {
	d.clip = true
	return d
}

// Bounds returns page coordinates with exclusive right and bottom edges.
func (d Dialog) Bounds() (left, top, right, bottom int) {
	if d.width <= 0 || d.height <= 0 {
		return 0, 0, 0, 0
	}
	width, height := lipgloss.Width(d.content), lipgloss.Height(d.content)
	if d.clip {
		width, height = min(width, d.width), min(height, d.height)
	}
	left = max(0, (d.width-width)/2)
	if d.left != nil {
		left = max(0, min(*d.left, d.width-width))
	}
	top = max(0, (d.height-height)/2)
	if d.top >= 0 {
		top = max(0, min(d.top, d.height-height))
	}
	return left, top, left + width, top + height
}

// Contains reports whether page coordinate (x, y) lies within the dialog box.
func (d Dialog) Contains(x, y int) bool {
	left, top, right, bottom := d.Bounds()
	return right > left && bottom > top && x >= left && x < right && y >= top && y < bottom
}

// ContentCoords converts page coordinates into coordinates relative to the panel inner body
// (accounting for the 1-row top border and 2-column left border+padding).
func (d Dialog) ContentCoords(x, y int) (cx, cy int, inside bool) {
	if !d.Contains(x, y) {
		return 0, 0, false
	}
	left, top, _, _ := d.Bounds()
	return x - (left + 2), y - (top + 1), true
}

// View places a dialog on an empty viewport, including full-page detail views.
func (d Dialog) View() string {
	if d.width <= 0 || d.height <= 0 {
		return ""
	}
	if d.clip {
		lines := strings.Split(d.content, "\n")
		lines = lines[:min(len(lines), d.height)]
		for i := range lines {
			lines[i] = ansi.Truncate(lines[i], d.width, "")
		}
		d.content = strings.Join(lines, "\n")
	}
	if d.top < 0 && d.left == nil {
		return lipgloss.Place(d.width, d.height, lipgloss.Center, lipgloss.Center, d.content)
	}
	left, top, _, _ := d.Bounds()
	if d.left == nil {
		return lipgloss.Place(d.width, d.height, lipgloss.Center, lipgloss.Top, strings.Repeat("\n", top)+d.content)
	}
	lines := strings.Split(d.content, "\n")
	for i := range lines {
		lines[i] = strings.Repeat(" ", left) + lines[i]
	}
	return lipgloss.Place(d.width, d.height, lipgloss.Left, lipgloss.Top, strings.Repeat("\n", top)+strings.Join(lines, "\n"))
}

// Overlay inserts a dialog over base, optionally dimming the background.
func (d Dialog) Overlay(base string, dim bool) string {
	if d.width <= 0 || d.height <= 0 {
		return ""
	}
	lines := strings.Split(base, "\n")
	for len(lines) < d.height {
		lines = append(lines, "")
	}
	lines = lines[:d.height]
	faint := lipgloss.NewStyle().Faint(true)
	backdrop := func(line string) string {
		if dim {
			return faint.Render(ansi.Strip(line))
		}
		return line
	}
	left, top, right, _ := d.Bounds()
	content := strings.Split(d.content, "\n")
	for y, line := range lines {
		i := y - top
		if i < 0 || i >= len(content) {
			lines[y] = backdrop(line)
			continue
		}
		prefix := ansi.Cut(line, 0, left)
		prefix += strings.Repeat(" ", max(0, left-lipgloss.Width(prefix)))
		suffix := ansi.Cut(line, right, d.width)
		popup := content[i]
		if d.clip {
			popup = ansi.Truncate(popup, right-left, "")
		}
		lines[y] = backdrop(prefix) + popup + backdrop(suffix)
		if d.clip {
			lines[y] = ansi.Truncate(lines[y], d.width, "")
		}
	}
	return strings.Join(lines, "\n")
}
