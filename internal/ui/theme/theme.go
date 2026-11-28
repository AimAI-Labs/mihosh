package theme

import (
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Theme 主题语义色集合
type Theme struct {
	Name string

	// 前景
	Foreground lipgloss.Color
	Muted      lipgloss.Color
	Dim        lipgloss.Color
	Bright     lipgloss.Color

	// 背景
	Background lipgloss.Color
	Surface    lipgloss.Color
	Overlay    lipgloss.Color
	Selected   lipgloss.Color

	// 主强调
	Primary   lipgloss.Color
	Secondary lipgloss.Color

	// 语义
	Success lipgloss.Color
	Warning lipgloss.Color
	Danger  lipgloss.Color
	Info    lipgloss.Color

	// 扩展
	Orange  lipgloss.Color
	Purple  lipgloss.Color
	Border  lipgloss.Color
	Active  lipgloss.Color
	Latency [5]lipgloss.Color // 延迟色阶梯（5 级：极快 -> 快 -> 中 -> 慢 -> 很慢）
}

// 节点延迟 5 级分级阈值（毫秒，半开区间：[0,100), [100,200), [200,400), [400,800), [800,+∞)）
const (
	DelayThresholdExcellent = 100
	DelayThresholdGood      = 200
	DelayThresholdFair      = 400
	DelayThresholdSlow      = 800
)

// DelayTier 将延迟毫秒数映射到 5 级索引 [0..4]；<= 0 返回 -1。
func DelayTier(delay int) int {
	if delay <= 0 {
		return -1
	}
	switch {
	case delay < DelayThresholdExcellent:
		return 0
	case delay < DelayThresholdGood:
		return 1
	case delay < DelayThresholdFair:
		return 2
	case delay < DelayThresholdSlow:
		return 3
	default:
		return 4
	}
}

// DelayColor 返回指定主题下对应延迟的语义色：
// delay < 0 返回 Danger（失败），delay == 0 返回 Muted（未测速），
// delay > 0 按 5 档阶梯返回 t.Latency[0..4]。
func (t Theme) DelayColor(delay int) lipgloss.Color {
	if delay < 0 {
		return t.Danger
	}
	tier := DelayTier(delay)
	if tier < 0 {
		return t.Muted
	}
	return t.Latency[tier]
}

// DelayColor 返回当前激活主题下的节点延迟颜色。
func DelayColor(delay int) lipgloss.Color {
	return Current().DelayColor(delay)
}

var current atomic.Pointer[Theme]
var squareBorders atomic.Bool

func init() {
	t := builtinThemes["tokyo-night"]
	current.Store(&t)
}

// Current 返回当前主题的副本（每次渲染时调用）
func Current() Theme { return *current.Load() }

// Get 按名称返回内置主题的副本（供预览渲染等场景无副作用读取）
func Get(name string) (Theme, bool) {
	t, ok := builtinThemes[name]
	return t, ok
}

// SetTheme 切换当前主题，成功返回 true
func SetTheme(name string) bool {
	t, ok := builtinThemes[name]
	if !ok {
		return false
	}
	current.Store(&t)
	return true
}

// CurrentName 返回当前主题名
func CurrentName() string { return current.Load().Name }

// IsValid 检查主题名是否有效
func IsValid(name string) bool {
	return model.IsValidTheme(name)
}

// Names 返回所有内置主题名（顺序稳定）
func Names() []string {
	return model.ThemeNames()
}

func SetBorderStyle(style string) { squareBorders.Store(style == "square") }

func Frame() lipgloss.Border {
	if squareBorders.Load() {
		return lipgloss.NormalBorder()
	}
	return lipgloss.RoundedBorder()
}

var resolvedColorCache sync.Map

// Resolve 将十六进制色值缓存为 CompleteColor，避免在 ANSI256/ANSI 终端下每帧重复计算 HSLuv 调色板匹配。
func Resolve(c lipgloss.Color) lipgloss.TerminalColor {
	s := string(c)
	if !strings.HasPrefix(s, "#") {
		return c
	}
	if cached, ok := resolvedColorCache.Load(s); ok {
		return cached.(lipgloss.CompleteColor)
	}
	rgb := termenv.RGBColor(s)
	a256, ok256 := termenv.ANSI256.Convert(rgb).(termenv.ANSI256Color)
	a16, ok16 := termenv.ANSI.Convert(rgb).(termenv.ANSIColor)
	if !ok256 || !ok16 {
		return c
	}
	resolved := lipgloss.CompleteColor{
		TrueColor: s,
		ANSI256:   strconv.Itoa(int(a256)),
		ANSI:      strconv.Itoa(int(a16)),
	}
	actual, _ := resolvedColorCache.LoadOrStore(s, resolved)
	return actual.(lipgloss.CompleteColor)
}
