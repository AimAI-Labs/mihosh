package common

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// TextRow maps the visible prefix of a row to its byte offset in the copied text.
type TextRow struct {
	Text, Visible string
	Offset        int
}

type TextViewport struct {
	Text      string
	Rows      []TextRow
	Width     int
	MaxScroll int
}

// CellAt returns the byte range of the grapheme under the cursor.
func (v TextViewport) CellAt(x, y int) (start, end int, ok bool) {
	if x < 0 || x >= v.Width || y < 0 || y >= len(v.Rows) {
		return 0, 0, false
	}
	row := v.Rows[y]
	start = row.Offset
	for rest := row.Visible; rest != ""; {
		cluster, width := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if x < width {
			return start, start + len(cluster), true
		}
		x -= width
		start += len(cluster)
		rest = rest[len(cluster):]
	}
	end = row.Offset + len(row.Text)
	// The truncation marker represents the remainder of the source line.
	return start, end, true
}

// Highlight renders the selected characters and keeps the original styles around them.
func (r TextRow) Highlight(styled string, span [2]int, style lipgloss.Style) string {
	start, end := max(0, span[0]-r.Offset), min(len(r.Visible), span[1]-r.Offset)
	if start >= end {
		return styled
	}
	startX, endX := ansi.StringWidth(r.Visible[:start]), ansi.StringWidth(r.Visible[:end])
	return ansi.Cut(styled, 0, startX) + style.Render(r.Visible[start:end]) + ansi.Cut(styled, endX, ansi.StringWidth(r.Visible))
}
