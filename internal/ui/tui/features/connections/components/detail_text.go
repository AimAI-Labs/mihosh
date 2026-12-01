package components

import "github.com/charmbracelet/x/ansi"

type detailTextRow struct {
	text, visible string
	offset        int
}

type detailTextViewport struct {
	text      string
	rows      []detailTextRow
	width     int
	maxScroll int
}

func (v detailTextViewport) cellAt(x, y int) (start, end int, ok bool) {
	if x < 0 || x >= v.width || y < 0 || y >= len(v.rows) {
		return 0, 0, false
	}
	row := v.rows[y]
	start = row.offset
	for rest := row.visible; rest != ""; {
		cluster, width := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		if x < width {
			return start, start + len(cluster), true
		}
		x -= width
		start += len(cluster)
		rest = rest[len(cluster):]
	}
	end = row.offset + len(row.text)
	// The truncation marker represents the remainder of the source line.
	return start, end, true
}
