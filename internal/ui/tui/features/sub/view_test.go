package sub

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	"github.com/AimAI-Labs/mihosh/pkg/utils"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderedSubscriptionRowsMatchClicksAfterResize(t *testing.T) {
	var subs []profile.Profile
	for i := 0; i < 40; i++ {
		subs = append(subs, profile.Profile{UID: fmt.Sprint(i), Name: fmt.Sprintf("sub-%02d", i)})
	}
	for _, viewport := range []struct{ width, columns int }{{99, 1}, {100, 2}, {149, 2}, {150, 3}, {250, 3}} {
		width := viewport.width
		for _, height := range []int{12, 24, 48} {
			for _, selected := range []int{0, 19, 39} {
				t.Run(fmt.Sprintf("%d/%d/selected=%d", width, height, selected), func(t *testing.T) {
					state := State{}.ApplySubs(subs, "")
					state.selected, state.scrollTop = selected, 15
					ps := state.ToPageState(width, height)
					grid := layoutSubList(ps)
					require.Len(t, grid.Widths, viewport.columns)
					require.Equal(t, width-subScrollWidth, grid.Width)
					require.Equal(t, -1, grid.ItemAt(width-1, 0))
					if viewport.columns == 2 {
						require.InDelta(t, grid.Widths[0], grid.Widths[1], 1)
					}
					found := 0
					for y, line := range strings.Split(ansi.Strip(RenderSubPage(ps)), "\n") {
						for i, sub := range subs {
							at := strings.Index(line, sub.Name)
							if at < 0 {
								continue
							}
							found++
							x := lipgloss.Width(line[:at])
							if got := grid.ItemAt(x, y-subFixedLines); got != i {
								t.Fatalf("rendered sub[%d] at y=%d resolves to %d", i, y, got)
							}
							next, _ := state.HandleMouseLeft(x, y, width, height)
							if next.selected != i {
								t.Fatalf("click at rendered sub[%d] selected %d", i, next.selected)
							}
						}
					}
					require.Positive(t, found)
				})
			}
		}
	}
}

func TestSubscriptionCardsAlignWithHeader(t *testing.T) {
	subs := append(sampleSubs(), profile.Profile{UID: "d4", Name: "订阅D"})
	for _, width := range []int{72, 99, 100, 101, 149, 150, 151, 152} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			page := State{}.ApplySubs(subs, "").ToPageState(width, 48)
			grid := layoutSubList(page)
			lines := strings.Split(ansi.Strip(RenderSubPage(page)), "\n")
			right := lipgloss.Width(lines[0]) - 1
			require.Equal(t, width-1, right)
			for _, line := range lines[subFixedLines : subFixedLines+subCardHeight] {
				require.Equal(t, width, lipgloss.Width(strings.TrimRight(line, " ")), line)
			}
			require.Equal(t, len(grid.Widths)-1, grid.ItemAt(right, 0))
			require.Equal(t, -1, grid.ItemAt(right+1, 0))
		})
	}
}

func TestRenderSubPage_EmptyList(t *testing.T) {
	state := State{}.ToPageState(80, 24)
	out := RenderSubPage(state)
	assert.NotEmpty(t, out)
	// 空列表应显示空提示
	assert.Contains(t, out, i18n.T("sub.empty"))
}

func TestRenderSubPage_WithSubs(t *testing.T) {
	subs := sampleSubs()
	state := State{}.ApplySubs(subs, "a1").ToPageState(100, 30)
	out := RenderSubPage(state)
	require.NotEmpty(t, out)

	// 头部统计行应出现
	assert.Contains(t, out, i18n.Tf("sub.stats", len(subs)), "应渲染统计信息")

	// 订阅名称应出现在渲染结果中（原样透传）
	assert.Contains(t, out, "订阅A")
	assert.Contains(t, out, "订阅B")
}

func TestSubscriptionLayoutTabsAndKeyboardKeepSelection(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, lang := range []string{"en-US", "zh-CN"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLanguageOverride(lang)
			s := State{}.ApplySubs(sampleSubs(), "a1")
			s, _ = s.Update(messages.PageResizeMsg{Width: 100, Height: 30})
			require.False(t, s.listMode)
			click := func(label string, width int) {
				t.Helper()
				rendered := ansi.Strip(RenderSubPage(s.ToPageState(width, 30)))
				row := strings.Split(rendered, "\n")[1]
				require.Equal(t, width, lipgloss.Width(row))
				require.True(t, strings.HasSuffix(row, " ⊞ │ ◫ │"), row)
				at := strings.LastIndex(row, label)
				require.NotEqual(t, -1, at, row)
				next, cmd := s.HandleMouseLeft(lipgloss.Width(row[:at]), 1, width, 30)
				require.Nil(t, cmd)
				s = next
			}

			click("◫", 100)
			require.True(t, s.listMode)
			page := s.ToPageState(100, 30)
			grid := layoutSubList(page)
			require.Equal(t, 1, grid.CardHeight)
			row := strings.Split(ansi.Strip(RenderSubPage(page)), "\n")[subFixedLines]
			for _, label := range []string{"●", "1.", "订阅A", "a1", "remote", "https://a.io/sub"} {
				require.Contains(t, row, label)
			}
			s, _ = s.Update(tea.KeyMsg{Type: tea.KeyDown})
			require.Equal(t, 1, s.selected)
			s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
			require.False(t, s.listMode)
			require.Equal(t, 1, s.selected)
			click("◫", 24)
			require.True(t, s.listMode)
			s, _ = s.HandleMouseLeft(3, subFixedLines+2, 24, 30)
			require.Equal(t, 2, s.selected)
			click("⊞", 24)
			require.False(t, s.listMode)
			require.Equal(t, 2, s.selected)
		})
	}
}

func TestRenderSubCardUsageFitsViewport(t *testing.T) {
	up, down := int64(1024), int64(3072)
	p := profile.Profile{
		Name:   "订阅名称带有emoji 🌍 与很长的文本",
		Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/sub?token=hidden"},
		Usage:  &profile.SubscriptionUsage{UsedBytes: 4096, TotalBytes: 8192, ExpiresAt: 2000000000, UploadBytes: &up, DownloadBytes: &down},
	}
	for _, width := range []int{40, 99, 100} {
		card := ansi.Strip(renderSubCard(p, true, false, true, width, subCardHeight))
		rows := strings.Split(card, "\n")
		require.Len(t, rows, subCardHeight)
		for _, row := range rows {
			require.Equal(t, width, common.DisplayWidth(row))
		}
		assert.NotContains(t, card, common.SymbolCheck)
		assert.NotContains(t, card, common.SymbolSelectActive)
		assert.Contains(t, card, "example.com")
		assert.NotContains(t, card, "token")
		assert.Contains(t, card, utils.FormatBytes(4096)+" / "+utils.FormatBytes(8192))
		assert.Contains(t, card, "2033")
		assert.Contains(t, card, i18n.Tf("sub.card.remaining", utils.FormatBytes(4096)))
		assert.Contains(t, card, "↑"+utils.FormatBytes(up))
		assert.Contains(t, card, "↓"+utils.FormatBytes(down))
		half := (width - 4) / 2
		assert.Contains(t, card, strings.Repeat("━", half)+strings.Repeat("─", width-4-half))
	}
}

func TestSubCardUsageLayout(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	up, down := int64(3<<30), int64(40<<30)
	p := service.Profile{
		Name:      "测试 🌍",
		Source:    service.SubSource{Kind: service.SourceRemote, URL: "https://example.com/private", UpdateInterval: 60},
		UpdatedAt: time.Now().Add(-28 * 24 * time.Hour).Unix(),
		Usage:     &service.SubscriptionUsage{UsedBytes: up + down, TotalBytes: 100 << 30, UploadBytes: &up, DownloadBytes: &down},
	}
	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, height := range []int{7, subCardHeight} {
			card := ansi.Strip(renderSubCard(p, false, false, false, 48, height))
			lines := strings.Split(card, "\n")
			require.Len(t, lines, height)
			assert.Contains(t, lines[1], p.Name+" "+i18n.T("sub.card.remote"))
			assert.Contains(t, lines[2], "example.com")
			assert.NotContains(t, card, "private")
			assert.True(t, strings.HasSuffix(lines[2], i18n.Tf("sub.card.updated", relativeTime(p.UpdatedAt))+" "+theme.Frame().Right), lines[2])
			if height == subCardHeight {
				assert.Contains(t, lines[3], time.Unix(p.UpdatedAt, 0).Local().Format("2006-01-02 15:04"))
				assert.Contains(t, lines[3], "↻ 1h")
			}
			assert.Contains(t, lines[height-4], utils.FormatBytes(p.Usage.UsedBytes)+" / "+utils.FormatBytes(p.Usage.TotalBytes))
			assert.True(t, strings.HasSuffix(lines[height-4], "43% "+theme.Frame().Right), lines[height-4])
			assert.Contains(t, lines[height-3], strings.Repeat("━", 18)+strings.Repeat("─", 26))
			assert.Contains(t, lines[height-2], i18n.Tf("sub.card.remaining", utils.FormatBytes(57<<30)))
			assert.True(t, strings.HasSuffix(lines[height-2], "↑"+utils.FormatBytes(up)+"  ↓"+utils.FormatBytes(down)+" "+theme.Frame().Right), lines[height-2])
		}
	}
}

func TestSubCardNarrowQuotaAndExpiry(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	up, down := int64(20<<30), int64(90<<30)
	p := service.Profile{
		Name:   "订阅名称带有emoji 🌍 与很长的文本",
		Source: service.SubSource{Kind: service.SourceRemote, URL: "https://example.com/sub"},
		Usage: &service.SubscriptionUsage{
			UsedBytes: up + down, TotalBytes: 100 << 30, UploadBytes: &up, DownloadBytes: &down,
			ExpiresAt: 1700000000,
		},
	}
	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, height := range []int{7, subCardHeight} {
			card := ansi.Strip(renderSubCard(p, false, false, true, 30, height))
			lines := strings.Split(card, "\n")
			require.Len(t, lines, height)
			for _, line := range lines {
				require.Equal(t, 30, lipgloss.Width(line))
			}
			assert.Contains(t, card, i18n.Tf("sub.card.expired", time.Unix(p.Usage.ExpiresAt, 0).Local().Format("2006-01-02 15:04")))
			assert.Contains(t, card, "100%")
			assert.Contains(t, card, strings.Repeat("━", 26))
			if height == subCardHeight {
				assert.Contains(t, lines[height-3], i18n.Tf("sub.card.remaining", "0 B"))
				assert.Contains(t, lines[height-2], "↑"+utils.FormatBytes(up)+"  ↓"+utils.FormatBytes(down))
			}
		}
	}
}

func TestSubscriptionCardKeepsDownloadAndApplyStatesDistinct(t *testing.T) {
	p := profile.Profile{
		Name:      "Work",
		UpdatedAt: 1700000000,
		Update:    profile.UpdateState{AttemptAt: 1700000500000000000, Fetch: profile.FetchPending, Apply: profile.ApplyFailed},
	}
	card := ansi.Strip(renderSubCard(p, true, false, true, 72, subCardHeight))
	titleLine := strings.Split(card, "\n")[1]
	assert.Contains(t, titleLine, "Work")
	assert.Contains(t, titleLine, i18n.T("sub.update.pending"))
	assert.Contains(t, titleLine, i18n.T("sub.apply.failed"))
	assert.Less(t, strings.Index(titleLine, "Work"), strings.Index(titleLine, i18n.T("sub.update.pending")))
	assert.Contains(t, card, relativeTime(p.UpdatedAt))

	row := ansi.Strip(renderSingleSubRow(p, true, false, 100, 0))
	assert.Contains(t, row, i18n.T("sub.update.pending"))
	assert.Contains(t, row, i18n.T("sub.apply.failed"))
	assert.Less(t, strings.Index(row, "Work"), strings.Index(row, i18n.T("sub.update.pending")))
}

func renderSingleSubRow(p service.Profile, active, updating bool, width, frame int) string {
	state := PageState{
		Subs: []service.Profile{p}, FilteredIdx: []int{0}, ListMode: true,
		Width: width + subScrollWidth, Height: 24, UpdateAnimFrame: frame,
		UpdatingUIDs: map[string]bool{p.UID: updating},
	}
	if active {
		state.ActiveUID = p.UID
	}
	return renderList(state, layoutSubList(state))
}

func TestSubscriptionStatusBadgePlacement(t *testing.T) {
	i18n.Init()
	colorProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(colorProfile)
		i18n.SetLanguageOverride("")
	})

	cases := []struct {
		name   string
		active bool
		update profile.UpdateState
		key    string
	}{
		{"waiting", false, profile.UpdateState{Fetch: profile.FetchReady, Apply: profile.ApplyWaiting}, "sub.apply.waiting"},
		{"inactive", false, profile.UpdateState{Fetch: profile.FetchReady, Apply: profile.ApplyApplied}, "sub.apply.waiting"},
		{"applied", true, profile.UpdateState{Fetch: profile.FetchReady, Apply: profile.ApplyApplied}, "sub.apply.applied"},
		{"apply_failed", true, profile.UpdateState{Fetch: profile.FetchReady, Apply: profile.ApplyFailed}, "sub.apply.failed"},
		{"pending", false, profile.UpdateState{Fetch: profile.FetchPending}, "sub.update.pending"},
		{"download_failed", false, profile.UpdateState{Fetch: profile.FetchDownloadFailed}, "sub.update.download_failed"},
	}

	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, tc := range cases {
			t.Run(lang+"/"+tc.name, func(t *testing.T) {
				p := profile.Profile{
					UID:    "u1",
					Name:   "Sub-" + tc.name,
					Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/sub"},
					Update: tc.update,
				}
				label := i18n.T(tc.key)

				rawCard := renderSubCard(p, tc.active, false, false, 64, subCardHeight)
				require.Contains(t, rawCard, "38;2;")
				require.NotContains(t, rawCard, "48;2;")
				cardLines := strings.Split(ansi.Strip(rawCard), "\n")
				require.Greater(t, len(cardLines), 2)
				assert.Contains(t, cardLines[1], p.Name)
				if tc.key == "sub.apply.waiting" {
					assert.Contains(t, cardLines[1], p.Name+" "+i18n.T("sub.card.remote")+" ["+label+"]")
				} else {
					assert.Contains(t, cardLines[1], p.Name+" ["+label+"]")
				}
				assert.Less(t, strings.Index(cardLines[1], p.Name), strings.Index(cardLines[1], "["+label+"]"))
				assert.Contains(t, cardLines[1], "[↻] [⇄]")

				row := ansi.Strip(renderSingleSubRow(p, tc.active, false, 110, 0))
				nameIdx := strings.Index(row, p.Name)
				badgeIdx := strings.Index(row, "["+label+"]")
				uidIdx := strings.Index(row, p.UID)
				require.NotEqual(t, -1, nameIdx)
				require.NotEqual(t, -1, badgeIdx)
				require.NotEqual(t, -1, uidIdx)
				assert.Less(t, nameIdx, badgeIdx)
				assert.Less(t, badgeIdx, uidIdx)
			})
		}
	}

	i18n.SetLanguageOverride("zh-CN")
	longProfile := profile.Profile{
		UID:    "u2",
		Name:   "这是一个非常非常长的订阅名称用于验证截断时徽章仍然紧随名称显示",
		Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/sub"},
		Update: profile.UpdateState{Fetch: profile.FetchDownloadFailed},
	}
	heading := strings.Split(ansi.Strip(renderSubCard(longProfile, false, false, false, 48, subCardHeight)), "\n")[1]
	assert.Contains(t, heading, "["+i18n.T("sub.update.download_failed")+"]")
	assert.Contains(t, heading, "[↻] [⇄]")
	narrow := strings.Split(ansi.Strip(renderSubCard(longProfile, false, false, false, 20, subCardHeight)), "\n")[1]
	assert.Equal(t, 20, lipgloss.Width(narrow))
	assert.Contains(t, narrow, "[↻] [⇄]")
	tiny := strings.Split(ansi.Strip(renderSubCard(longProfile, false, false, false, 12, subCardHeight)), "\n")[1]
	assert.Equal(t, 12, lipgloss.Width(tiny))
	assert.NotContains(t, tiny, "[↻] [⇄]")
}

func TestSubscriptionListAlignsColumnsWithStatusBadges(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	source := profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/sub"}
	subs := []profile.Profile{
		{UID: "offscreen", Name: "Hidden", Source: source},
		{UID: "uid1", Name: "Work", Source: source},
		{UID: "uid2", Name: "订阅B", Source: source, Update: profile.UpdateState{Fetch: profile.FetchReady, Apply: profile.ApplyWaiting}},
		{UID: "uid3", Name: "常用订阅", Source: source, Update: profile.UpdateState{Fetch: profile.FetchReady, Apply: profile.ApplyApplied}},
	}
	for _, lang := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(lang)
		for _, width := range []int{110, 80, 48, 24} {
			t.Run(fmt.Sprintf("%s/%d", lang, width), func(t *testing.T) {
				state := State{}.ApplySubs(subs, "uid3").ToPageState(width, subFixedLines+4)
				state.ListMode = true
				state.ScrollTop, state.Selected = 1, 2
				rows := strings.Split(ansi.Strip(renderList(state, layoutSubList(state))), "\n")
				require.Len(t, rows, 3)
				if width == 110 {
					assert.Contains(t, rows[1], "订阅B ["+i18n.T("sub.apply.waiting")+"]")
				}
				columns := []string{}
				if width >= 80 {
					columns = append(columns, "uid", "remote", "https://")
				}
				if width >= 48 {
					columns = append(columns, i18n.T("sub.never_updated"))
				}
				for _, row := range rows {
					assert.LessOrEqual(t, lipgloss.Width(row), width)
					for _, col := range columns {
						before, _, found := strings.Cut(row, col)
						require.True(t, found, "%q missing from %q", col, row)
						first, _, _ := strings.Cut(rows[0], col)
						assert.Equal(t, lipgloss.Width(first), lipgloss.Width(before), "%q in %q", col, row)
					}
				}
			})
		}
	}
}

func TestSubscriptionUpdatingCardAndListAnimateClockwise(t *testing.T) {
	i18n.Init()
	colorProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(colorProfile)
		i18n.SetLanguageOverride("")
	})

	remote := profile.Profile{
		UID:    "r1",
		Name:   "RemoteSub",
		Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://example.com/sub"},
	}
	local := profile.Profile{
		UID:    "l1",
		Name:   "LocalSub",
		Source: profile.SubSource{Kind: profile.SourceLocal, Path: "/tmp/local.yaml"},
	}

	for _, lang := range []string{"zh-CN", "en-US"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLanguageOverride(lang)
			raw1 := renderSubCardFrame(remote, true, true, false, 64, subCardHeight, 1)
			raw4 := renderSubCardFrame(remote, true, true, false, 64, subCardHeight, 4)
			require.NotEqual(t, raw1, raw4)
			require.NotContains(t, raw1, "48;2;")
			require.NotContains(t, raw4, "48;2;")

			lines1 := strings.Split(ansi.Strip(raw1), "\n")
			lines4 := strings.Split(ansi.Strip(raw4), "\n")
			require.Len(t, lines1, subCardHeight)
			for _, line := range lines1 {
				require.Equal(t, 64, common.DisplayWidth(line))
			}

			spin1 := subUpdateSpinner(1)
			spin4 := subUpdateSpinner(4)
			require.NotEqual(t, spin1, spin4)
			badge1 := "[" + spin1 + " " + i18n.T("sub.updating") + "]"
			badge4 := "[" + spin4 + " " + i18n.T("sub.updating") + "]"
			heading := remote.Name + " " + i18n.T("sub.card.remote") + " "
			assert.Contains(t, lines1[1], heading+badge1)
			assert.Contains(t, lines4[1], heading+badge4)
			assert.Contains(t, ansi.Strip(renderSubCardFrame(remote, true, true, false, 48, 2, 1)), heading+badge1)
			narrow := ansi.Strip(renderSubCardFrame(remote, true, true, false, 22, subCardHeight, 1))
			assert.Contains(t, narrow, badge1)
			assert.Equal(t, 22, lipgloss.Width(narrow))
			assert.Equal(t, 1, strings.Count(ansi.Strip(raw1), i18n.T("sub.updating")))
			assert.Equal(t, 1, strings.Count(ansi.Strip(raw1), spin1))
			assert.Contains(t, lines1[2], i18n.T("sub.never_updated"))
			assert.NotEqual(t, strings.Split(raw1, "\n")[2], strings.Split(raw4, "\n")[2])

			row1 := ansi.Strip(renderSingleSubRow(remote, true, true, 100, 1))
			assert.Contains(t, row1, "RemoteSub "+badge1)
			assert.Equal(t, 1, strings.Count(row1, i18n.T("sub.updating")))
			assert.Contains(t, row1, i18n.T("sub.never_updated"))

			previous := remote
			previous.UpdatedAt = 1700000000
			label := time.Unix(previous.UpdatedAt, 0).Local().Format("2006-01-02 15:04")
			light := lipgloss.NewStyle().Foreground(theme.Resolve(theme.Current().Bright)).Bold(true)
			for _, frame := range []int{0, 3, 11} {
				card := renderSubCardFrame(previous, false, true, false, 64, subCardHeight, frame)
				meta := strings.Split(card, "\n")[3]
				assert.Contains(t, ansi.Strip(meta), label)
				assert.Contains(t, meta, light.Render(label[frame:frame+2]))
				assert.Equal(t, 1, strings.Count(ansi.Strip(card), i18n.T("sub.updating")))
			}
		})
	}

	// Batch updating animates remote cards while keeping local profiles static.
	state := State{}.ApplySubs([]profile.Profile{remote, local}, "r1")
	state = state.SetBatchUpdating()
	state.updateAnimFrame = 3
	ps := state.ToPageState(110, 24)
	grid := layoutSubList(ps)
	batchOut := ansi.Strip(renderList(ps, grid))
	assert.Contains(t, batchOut, "RemoteSub "+i18n.T("sub.card.remote")+" ["+subUpdateSpinner(3)+" "+i18n.T("sub.updating")+"]")
	assert.NotContains(t, batchOut, "LocalSub ["+subUpdateSpinner(3))
}

func TestSubscriptionActiveBorderSurvivesSelection(t *testing.T) {
	colorProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(colorProfile) })
	palette := theme.Current()
	profile := sampleSubs()[0]
	for _, tc := range []struct {
		active   bool
		selected bool
		color    lipgloss.Color
		frame    lipgloss.Border
	}{
		{false, false, palette.Border, theme.Frame()},
		{false, true, palette.Primary, lipgloss.DoubleBorder()},
		{true, false, palette.Success, theme.Frame()},
		{true, true, palette.Success, lipgloss.DoubleBorder()},
	} {
		card := renderSubCard(profile, tc.active, false, tc.selected, 48, subCardHeight)
		plainRows := strings.Split(ansi.Strip(card), "\n")
		renderedRows := strings.Split(card, "\n")
		require.Len(t, plainRows, subCardHeight)

		topLine := tc.frame.TopLeft + strings.Repeat(tc.frame.Top, 48-2) + tc.frame.TopRight
		bottomLine := tc.frame.BottomLeft + strings.Repeat(tc.frame.Bottom, 48-2) + tc.frame.BottomRight
		require.Equal(t, topLine, plainRows[0])
		require.Equal(t, bottomLine, plainRows[len(plainRows)-1])
		require.Contains(t, renderedRows[0],
			lipgloss.NewStyle().Foreground(theme.Resolve(tc.color)).Render(topLine))
		require.Contains(t, renderedRows[len(renderedRows)-1],
			lipgloss.NewStyle().Foreground(theme.Resolve(tc.color)).Render(bottomLine))
		for _, row := range plainRows[1 : len(plainRows)-1] {
			require.True(t, strings.HasPrefix(row, tc.frame.Left), row)
			require.True(t, strings.HasSuffix(row, tc.frame.Right), row)
		}
	}
}

func TestSubscriptionCardUsesThemeForeground(t *testing.T) {
	previousTheme, profileMode := theme.CurrentName(), lipgloss.ColorProfile()
	t.Cleanup(func() {
		theme.SetTheme(previousTheme)
		lipgloss.SetColorProfile(profileMode)
	})
	lipgloss.SetColorProfile(termenv.TrueColor)
	subs := sampleSubs()
	state := State{}.ApplySubs(subs, "a1")
	page := state.ToPageState(150, 25)
	grid := layoutSubList(page)
	require.True(t, theme.SetTheme("dracula"))
	dracula := renderList(page, grid)
	require.True(t, theme.SetTheme("solarized-light"))
	solarized := renderList(page, grid)
	require.NotEqual(t, dracula, solarized)
	require.Contains(t, solarized, "38;2;")
	require.NotContains(t, solarized, "48;2;")
	require.NotContains(t, dracula, "48;2;")
	require.Equal(t, ansi.Strip(dracula), ansi.Strip(solarized))
}

func TestSubscriptionCardQuickRefreshOverridesProxyForOneDownload(t *testing.T) {
	i18n.Init()
	i18n.SetLanguageOverride("zh-CN")
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	server := func(total int) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Subscription-Userinfo", fmt.Sprintf("total=%d", total))
			_, _ = fmt.Fprintln(w, "proxies: []")
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	origin, proxy := server(100), server(200)
	for _, route := range []struct {
		label    string
		button   string
		key      rune
		useProxy bool
		total    int64
	}{
		{"直连", "[↻]", 'd', false, 100},
		{"代理", "[⇄]", 'p', true, 200},
	} {
		t.Run(route.label, func(t *testing.T) {
			t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
			cfg := config.DefaultConfig
			cfg.Core.ExternalController = proxy.Listener.Addr().String()
			cfg.Core.ExternalMixedPort = proxy.Listener.Addr().(*net.TCPAddr).Port
			cfg.Subs = sampleSubs()
			target := &cfg.Subs[2]
			target.Name = "订阅 C"
			target.Source.URL, target.Source.UseProxy = origin.URL, !route.useProxy
			require.NoError(t, config.Save(&cfg))
			svc := service.NewProfileService(nil)
			state := State{svc: svc}.ApplySubs(cfg.Subs, "")
			page := state.ToPageState(150, 25)
			grid := layoutSubList(page)
			x, y, width := grid.CardOrigin(2)
			require.Positive(t, x)
			heading := strings.Split(ansi.Strip(renderSubCard(*target, false, false, false, width, grid.CardHeight)), "\n")[1]
			at := strings.Index(heading, route.button)
			require.NotEqual(t, -1, at)
			// Click the icon after its opening bracket, using terminal cell width.
			buttonX, buttonY := x+lipgloss.Width(heading[:at])+1, y+subFixedLines+1
			state, cmd := state.HandleMouseLeft(buttonX, buttonY, page.Width, page.Height)
			require.NotNil(t, cmd)
			require.Equal(t, 2, state.selected)
			_, duplicate := state.HandleMouseLeft(buttonX, buttonY, page.Width, page.Height)
			require.Nil(t, duplicate)

			checkDownload := func(cmd tea.Cmd) {
				t.Helper()
				require.NotNil(t, cmd)
				result := cmd()
				require.IsType(t, messages.SubFetchDoneMsg{}, result, "%+v", result)
				done := result.(messages.SubFetchDoneMsg)
				require.Equal(t, target.UID, done.Result.UID)
				require.NotNil(t, done.UseProxy)
				require.Equal(t, route.useProxy, *done.UseProxy)
				subs, _, err := svc.ListProfiles()
				require.NoError(t, err)
				require.Equal(t, target.Source.UseProxy, subs[2].Source.UseProxy)
				require.NotNil(t, subs[2].Usage)
				require.Equal(t, route.total, subs[2].Usage.TotalBytes)
			}
			checkDownload(cmd)
			state = state.ClearUpdating(target.UID)
			_, shortcut := state.Update(tea.KeyMsg{Type: tea.KeyRunes, Alt: true, Runes: []rune{route.key}})
			checkDownload(shortcut)
		})
	}
}

func TestRenderSubPage_AddFormOverlay(t *testing.T) {
	state := PageState{
		Subs:        sampleSubs(),
		FilteredIdx: []int{0, 1, 2},
		Width:       100,
		Height:      30,
		ShowAddForm: true,
		AddForm:     newAddForm(),
	}
	out := RenderSubPage(state)
	assert.NotEmpty(t, out)
}

func TestRenderSubPage_DeleteConfirmShowsClickableButtons(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	s := State{}.ApplySubs(sampleSubs(), "a1").openDeleteConfirm()
	for _, language := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(language)
		for _, viewport := range []struct{ width, height int }{{20, 5}, {24, 8}, {100, 22}} {
			state := s.ToPageState(viewport.width, viewport.height)
			out := ansi.Strip(RenderSubPage(state))
			lines := strings.Split(out, "\n")
			menu := state.deleteLayout()
			left, top, right, bottom := menu.Dialog.Bounds()
			popup := make([]string, 0, bottom-top)
			for _, line := range lines[top:bottom] {
				popup = append(popup, ansi.Cut(line, left, right))
			}
			popupText := strings.Join(popup, "\n")
			assert.Contains(t, popupText, "("+i18n.T("sub.delete_active")+") 订阅A")
			assert.NotContains(t, popupText, "订阅B")
			if viewport.width == 100 && viewport.height == 22 {
				require.GreaterOrEqual(t, menu.HintTop, 0)
				assert.Contains(t, popupText, i18n.T("sub.delete_title"))
				for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_warn_active"), menu.InnerWidth, ""), "\n") {
					assert.Contains(t, popupText, line)
				}
				for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_confirm_hint"), menu.InnerWidth, ""), "\n") {
					assert.Contains(t, popupText, line)
				}
				assert.Contains(t, popupText, i18n.T("help.sub_delete.confirm"))
				assert.Contains(t, popupText, i18n.T("help.sub_delete.cancel"))
			}
			for _, button := range []struct {
				x, y, width int
				label       string
			}{
				{menu.Confirm.X, menu.Confirm.Y, menu.Confirm.Width, "core.dialog.confirm"},
				{menu.Cancel.X, menu.Cancel.Y, menu.Cancel.Width, "core.dialog.cancel"},
			} {
				line := popup[1+menu.ButtonsTop+button.y]
				assert.Equal(t, i18n.T(button.label), strings.TrimSpace(ansi.Cut(line, 2+button.x, 2+button.x+button.width)))
			}
			assert.LessOrEqual(t, lipgloss.Height(out), viewport.height)
			for _, line := range lines {
				assert.LessOrEqual(t, lipgloss.Width(line), viewport.width)
			}
		}

		// Inactive subscription omits active badge and warning while keeping hints and buttons.
		inactive := State{}.ApplySubs(sampleSubs(), "a1")
		inactive.selected = 1
		inactive = inactive.openDeleteConfirm()
		state := inactive.ToPageState(100, 22)
		menu := state.deleteLayout()
		left, top, right, bottom := menu.Dialog.Bounds()
		lines := strings.Split(ansi.Strip(RenderSubPage(state)), "\n")
		popup := make([]string, 0, bottom-top)
		for _, line := range lines[top:bottom] {
			popup = append(popup, ansi.Cut(line, left, right))
		}
		popupText := strings.Join(popup, "\n")
		assert.Contains(t, popupText, "订阅B")
		assert.NotContains(t, popupText, i18n.T("sub.delete_active"))
		for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_warn_active"), menu.InnerWidth, ""), "\n") {
			assert.NotContains(t, popupText, line)
		}
		for _, line := range strings.Split(ansi.Wrap(i18n.T("sub.delete_confirm_hint"), menu.InnerWidth, ""), "\n") {
			assert.Contains(t, popupText, line)
		}
		assert.Contains(t, popupText, i18n.T("help.sub_delete.confirm"))
		assert.Contains(t, popupText, i18n.T("help.sub_delete.cancel"))
		require.GreaterOrEqual(t, menu.HintTop, 0)
		for _, button := range []struct {
			x, y, width int
			label       string
		}{
			{menu.Confirm.X, menu.Confirm.Y, menu.Confirm.Width, "core.dialog.confirm"},
			{menu.Cancel.X, menu.Cancel.Y, menu.Cancel.Width, "core.dialog.cancel"},
		} {
			line := popup[1+menu.ButtonsTop+button.y]
			assert.Equal(t, i18n.T(button.label), strings.TrimSpace(ansi.Cut(line, 2+button.x, 2+button.x+button.width)))
		}
	}
}

func TestSubscriptionGridHitBoundaries(t *testing.T) {
	state := PageState{
		FilteredIdx: []int{0, 1, 2},
		ScrollTop:   0,
		Height:      30,
		Width:       100,
	}
	grid := layoutSubList(state)
	assert.Equal(t, -1, grid.ItemAt(1, -1))
	assert.Equal(t, -1, grid.ItemAt(grid.Widths[0], 0))
	assert.Equal(t, 0, grid.ItemAt(1, 0))
	assert.Equal(t, 1, grid.ItemAt(grid.Widths[0]+common.CardGap, 0))
	assert.Equal(t, 2, grid.ItemAt(1, subCardHeight))
	assert.Equal(t, -1, grid.ItemAt(grid.Widths[0]+common.CardGap, subCardHeight))
}

func TestRelativeTime(t *testing.T) {
	// 未更新（0）应返回 never_updated 标记
	assert.Equal(t, i18n.T("sub.never_updated"), relativeTime(0))
	// 过去时间戳应返回某个相对时间描述（非空）
	assert.NotEmpty(t, relativeTime(1700000000))
}

func TestSubscriptionClickSearchBarFocusesAndOutsideExits(t *testing.T) {
	i18n.Init()
	s := State{}.ApplySubs(sampleSubs(), "a1")
	s, _ = s.HandleMouseLeft(4, 1, 100, 30)
	require.True(t, s.filterMode)
	s, _ = s.HandleMouseLeft(4, subHeaderHeight+1, 100, 30)
	require.False(t, s.filterMode)

	// Clicking layout tab still toggles layout rather than entering search mode.
	row := strings.Split(ansi.Strip(RenderSubPage(s.ToPageState(100, 30))), "\n")[1]
	at := strings.LastIndex(row, "◫")
	require.NotEqual(t, -1, at)
	s, _ = s.HandleMouseLeft(lipgloss.Width(row[:at]), 1, 100, 30)
	require.False(t, s.filterMode)
	require.True(t, s.listMode)
}

func TestRenderSubCardShowsDiffAndExpiringSoon(t *testing.T) {
	i18n.Init()
	p := service.Profile{
		UID:       "u1",
		Name:      "Airport",
		UpdatedAt: time.Now().Add(-time.Minute).Unix(),
		Source:    service.SubSource{Kind: service.SourceRemote, URL: "https://example.com/sub"},
		Usage: &service.SubscriptionUsage{
			UsedBytes:  950,
			TotalBytes: 1000,
			ExpiresAt:  time.Now().Add(24 * time.Hour).Unix(),
		},
		Update: service.UpdateState{
			Fetch: service.ProfileFetchReady,
			LastDiff: &service.SubscriptionDiffSummary{
				AddedNodes:   3,
				RemovedNodes: 1,
				TotalNodes:   12,
				Changed:      true,
			},
		},
	}
	card := ansi.Strip(renderSubCard(p, true, false, false, 44, subCardHeight))
	assert.Contains(t, card, "+3/-1")
	assert.Contains(t, card, "95%")
	assert.Contains(t, card, "1")
}
