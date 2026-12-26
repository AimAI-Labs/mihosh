package common

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// JoinLines 对齐各行右边界。每行只计算一次含 ANSI 和字素簇的显示宽度。
func JoinLines(blocks ...string) string {
	switch len(blocks) {
	case 0:
		return ""
	case 1:
		return blocks[0]
	}
	type row struct {
		text  string
		width int
	}
	lines := make([]row, 0, 64)
	widest, extra := 0, 0
	for _, block := range blocks {
		for text := range strings.SplitSeq(block, "\n") {
			w := ansi.StringWidth(text)
			widest = max(widest, w)
			extra += len(text) - w
			lines = append(lines, row{text, w})
		}
	}
	var b strings.Builder
	b.Grow(len(lines)*(widest+1) + extra - 1)
	for i, line := range lines {
		if i != 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line.text)
		if pad := widest - line.width; pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
	}
	return b.String()
}

// ClampHeight 截取前 h 行或补空行，已符合高度的内容直接返回。
func ClampHeight(content string, h int) string {
	if h <= 0 {
		return content
	}
	offset := 0
	for i := 1; i <= h; i++ {
		pos := strings.IndexByte(content[offset:], '\n')
		if pos < 0 {
			return content + strings.Repeat("\n", h-i)
		}
		if i == h {
			return content[:offset+pos]
		}
		offset += pos + 1
	}
	return content
}
