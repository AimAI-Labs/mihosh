package sub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/profile"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRuneKey 构造单字符按键消息（测试辅助）。
func newRuneKey(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestUpdatingCardTreatsHiddenRefreshButtonAsTitle(t *testing.T) {
	const width, height = 72, 24
	s := State{pageWidth: width, pageHeight: height}.ApplySubs(sampleSubs(), "")
	p := s.subs[0]
	grid := s.listGrid()
	x, y, cardWidth := grid.CardOrigin(0)
	refreshX, titleY := x+cardWidth-3, subFixedLines+y+1
	direct, proxy := subCardRefreshButtons(p.Source.Kind, false, cardWidth, grid.CardHeight)
	_, hit := subCardRefreshHit(refreshX-x, cardWidth, direct, proxy)
	require.True(t, hit)
	for _, updating := range []State{s.SetUpdating(p.UID), s.SetBatchUpdating()} {
		next, cmd := updating.HandleMouseLeft(refreshX, titleY, width, height)
		require.Nil(t, cmd)
		_, cmd = next.HandleMouseLeft(refreshX, titleY, width, height)
		require.NotNil(t, cmd)
		require.Equal(t, p.UID, cmd().(messages.SubActivatedMsg).UID)
	}
}

// sampleSubs 构造一组测试用订阅。
func sampleSubs() []profile.Profile {
	return []profile.Profile{
		{UID: "a1", Name: "订阅A", Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://a.io/sub"}},
		{UID: "b2", Name: "订阅B", Source: profile.SubSource{Kind: profile.SourceLocal, Path: "/etc/mihomo/b.yaml"}},
		{UID: "c3", Name: "Group C", Source: profile.SubSource{Kind: profile.SourceRemote, URL: "https://c.io/sub"}},
	}
}

func TestApplySubs_BuildsFilterCache(t *testing.T) {
	s := State{}.ApplySubs(sampleSubs(), "a1")

	assert.Len(t, s.filteredIdx, 3, "无过滤时应包含全部订阅")
	assert.Equal(t, "a1", s.activeUID)
}

func TestApplySubs_EmptyResetsFilter(t *testing.T) {
	s := State{
		filteredIdx: []int{0, 1, 2},
		filter:      "x",
	}.ApplySubs(nil, "")
	assert.Empty(t, s.filteredIdx)
	assert.Empty(t, s.activeUID)
}

func TestState_QueryingAndMode(t *testing.T) {
	s := State{}
	assert.False(t, s.Querying())
	assert.Equal(t, ModeNormal, s.Mode())

	s.filterMode = true
	assert.True(t, s.Querying())
	assert.Equal(t, ModeSearch, s.Mode())

	s.filterMode = false
	s.showAddForm = true
	assert.Equal(t, ModeAddForm, s.Mode())

	s.showAddForm = false
	s.deleteUID = "a1"
	assert.Equal(t, ModeDeleteConf, s.Mode())
}

func TestFilter_Substring(t *testing.T) {
	s := State{filterEngine: FilterSubstring}.ApplySubs(sampleSubs(), "")
	s.filter = "订阅"
	s.updateFiltered()

	var got []string
	for _, idx := range s.filteredIdx {
		got = append(got, s.subs[idx].Name)
	}
	assert.Equal(t, []string{"订阅A", "订阅B"}, got)
}

func TestFilter_Fuzzy(t *testing.T) {
	s := State{filterEngine: FilterFuzzy}.ApplySubs(sampleSubs(), "")
	// "GC" 应模糊匹配 "Group C"（按顺序子序列）
	s.filter = "GC"
	s.updateFiltered()
	require.Len(t, s.filteredIdx, 1)
	assert.Equal(t, "c3", s.subs[s.filteredIdx[0]].UID)
}

func TestFilter_Regex(t *testing.T) {
	s := State{filterEngine: FilterRegex}.ApplySubs(sampleSubs(), "")
	s.filter = `^订阅`
	s.updateFiltered()
	require.Len(t, s.filteredIdx, 2)
}

func TestFilter_RemoteKind(t *testing.T) {
	// 过滤 "remote" 应匹配所有远程订阅（hay 含 Kind.String）
	s := State{filterEngine: FilterSubstring}.ApplySubs(sampleSubs(), "")
	s.filter = "remote"
	s.updateFiltered()
	require.Len(t, s.filteredIdx, 2, "应有 2 个 remote")
	for _, idx := range s.filteredIdx {
		assert.Equal(t, profile.SourceRemote, s.subs[idx].Source.Kind)
	}
}

func TestFilter_EmptyShowsAll(t *testing.T) {
	s := State{}.ApplySubs(sampleSubs(), "")
	s.filter = "zzz"
	s.updateFiltered()
	require.Len(t, s.filteredIdx, 0)
	// 清空过滤恢复全部
	s.filter = ""
	s.updateFiltered()
	require.Len(t, s.filteredIdx, 3)
}

func TestSubscriptionSearchKeepsKeywordsAndQueryOnEscape(t *testing.T) {
	s := State{filterMode: true, filter: "GROUP remote"}.ApplySubs(sampleSubs(), "")
	require.Equal(t, []int{2}, s.filteredIdx, "keywords may match different subscription fields")
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, s.filterMode)
	assert.Equal(t, "GROUP remote", s.filter)
	assert.Equal(t, []int{2}, s.filteredIdx)
	s.filterMode, s.filter = true, "订阅中"
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	assert.Equal(t, "订阅", s.filter)
	assert.Equal(t, []int{0, 1}, s.filteredIdx)
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	assert.Equal(t, FilterRegex, s.filterEngine)
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlF})
	assert.Equal(t, FilterFuzzy, s.filterEngine)
	s.filter = "["
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	assert.Empty(t, s.filteredIdx, "invalid regex matches nothing")
}

func TestSubFuzzy(t *testing.T) {
	assert.True(t, common.FuzzyMatch("GC", "Group C"))
	assert.True(t, common.FuzzyMatch("gc", "Group C")) // 大小写不敏感
	assert.False(t, common.FuzzyMatch("XYZ", "Group C"))
	assert.True(t, common.FuzzyMatch("", "anything"))
}

func TestClampScroll(t *testing.T) {
	s := State{}.ApplySubs(sampleSubs(), "")
	s.selected = 2
	s.clampScroll()
	// 选中第 3 项（索引 2）应在可视范围内
	assert.GreaterOrEqual(t, s.selected, s.scrollTop)
}

func TestSubscriptionScrollUsesActualHeight(t *testing.T) {
	s := State{}.ApplySubs(make([]profile.Profile, 40), "")
	s, _ = s.Update(messages.PageResizeMsg{Width: 99, Height: 17*subCardHeight + subFixedLines + 1})
	for i := 0; i < 16; i++ {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	assert.Equal(t, 16, s.selected)
	assert.Zero(t, s.scrollTop, "all seventeen cards fit in a tall viewport")
	s, _ = s.Update(messages.PageResizeMsg{Width: 99, Height: 12})
	assert.Equal(t, 16, s.scrollTop, "shrinking keeps the selected card visible")
	s = s.HandleMouseScroll(false)
	assert.Equal(t, 17, s.selected)
	assert.Equal(t, 17, s.scrollTop)
}

func TestSubscriptionKeyboardMovesAcrossThreeColumns(t *testing.T) {
	s := State{}.ApplySubs(make([]profile.Profile, 6), "")
	s, _ = s.Update(messages.PageResizeMsg{Width: 150, Height: 25})
	for _, step := range []struct {
		key  tea.KeyType
		want int
	}{{tea.KeyRight, 1}, {tea.KeyRight, 2}, {tea.KeyRight, 2}, {tea.KeyDown, 5}, {tea.KeyLeft, 4}, {tea.KeyUp, 1}} {
		s, _ = s.Update(tea.KeyMsg{Type: step.key})
		require.Equal(t, step.want, s.selected, step.key.String())
	}
}

func TestSubscriptionMouseScrollStepsOneCardAtATime(t *testing.T) {
	for _, tc := range []struct {
		name      string
		width     int
		rowStride int
	}{
		{name: "two-column", width: 100, rowStride: 2},
		{name: "three-column", width: 150, rowStride: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Height 14 gives available=9, so exactly 1 card row is visible at a time.
			const height = 14
			s := State{}.ApplySubs(make([]profile.Profile, 6), "")

			for want := 1; want < 6; want++ {
				s, _ = s.Update(messages.PageMouseScrollMsg{Up: false, Width: tc.width, Height: height})
				require.Equal(t, want, s.selected)
				require.Equal(t, (want/tc.rowStride)*tc.rowStride, s.scrollTop)
			}
			// Clamp at the last item.
			s, _ = s.Update(messages.PageMouseScrollMsg{Up: false, Width: tc.width, Height: height})
			require.Equal(t, 5, s.selected)

			for want := 4; want >= 0; want-- {
				s, _ = s.Update(messages.PageMouseScrollMsg{Up: true, Width: tc.width, Height: height})
				require.Equal(t, want, s.selected)
				require.Equal(t, (want/tc.rowStride)*tc.rowStride, s.scrollTop)
			}
			// Clamp at the first item.
			s, _ = s.Update(messages.PageMouseScrollMsg{Up: true, Width: tc.width, Height: height})
			require.Equal(t, 0, s.selected)
			require.Equal(t, 0, s.scrollTop)
		})
	}
}

func TestActivateSelected_NoSelection(t *testing.T) {
	s := State{}.ApplySubs([]profile.Profile{}, "")
	_, cmd := s.activateSelected()
	assert.Nil(t, cmd, "空列表激活应无命令")
}

func TestDeleteConfirmMouseTargetsOnlySelectedSubscription(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	svc := service.NewProfileService(nil)
	var profiles []service.Profile
	for _, name := range []string{"Keep", "Active"} {
		p, err := svc.AddProfile(name, profile.SubSource{Kind: profile.SourceLocal, Path: "/tmp/" + name + ".yaml"})
		require.NoError(t, err)
		profiles = append(profiles, p)
	}
	keep, active := profiles[0].UID, profiles[1].UID
	require.NoError(t, svc.SetActiveSub(active))

	s := NewState(svc).ApplySubs(profiles, active)
	s.selected = 1
	const width, height = 20, 5
	s, _ = s.Update(newRuneKey("d"))
	require.Equal(t, active, s.deleteUID)
	menu := s.ToPageState(width, height).deleteLayout()
	left, top, _, _ := menu.Dialog.Bounds()
	s, cmd := s.HandleMouseLeft(left+2, top+1, width, height)
	require.Nil(t, cmd)
	require.Equal(t, active, s.deleteUID)
	s, cmd = s.HandleMouseLeft(left+2+menu.Cancel.X, top+1+menu.ButtonsTop+menu.Cancel.Y, width, height)
	require.Nil(t, cmd)
	require.Empty(t, s.deleteUID)
	remaining, activeUID, err := svc.ListProfiles()
	require.NoError(t, err)
	require.Len(t, remaining, 2)
	require.Equal(t, active, activeUID)

	s, _ = s.Update(newRuneKey("d"))
	s, cmd = s.HandleMouseLeft(left+2+menu.Confirm.X, top+1+menu.ButtonsTop+menu.Confirm.Y, width, height)
	require.NotNil(t, cmd)
	require.Empty(t, s.deleteUID)
	require.Empty(t, s.openDeleteConfirm().deleteUID)
	done := cmd().(messages.SubDeleteDoneMsg)
	require.Equal(t, active, done.UID)
	require.NoError(t, done.Err)
	remaining, activeUID, err = svc.ListProfiles()
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	require.Equal(t, keep, remaining[0].UID)
	require.Empty(t, activeUID)
}

func TestDeleteConfirmKeyboardAndOutsideClick(t *testing.T) {
	s := State{}.ApplySubs(nil, "").openDeleteConfirm()
	require.Empty(t, s.deleteUID)
	s = s.ApplySubs(sampleSubs(), "").openDeleteConfirm()
	s, cmd := s.HandleMouseLeft(-1, -1, 50, 18)
	require.Nil(t, cmd)
	require.Empty(t, s.deleteUID)
	s, cmd = s.openDeleteConfirm().Update(tea.KeyMsg{Type: tea.KeyEsc})
	require.Nil(t, cmd)
	require.Empty(t, s.deleteUID)
	s, cmd = s.openDeleteConfirm().Update(tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	require.Empty(t, s.deleteUID)
	require.Equal(t, "a1", cmd().(messages.SubDeleteDoneMsg).UID)
}

func TestDeleteConfirmFooterHintsClickable(t *testing.T) {
	i18n.Init()
	const width, height = 100, 22
	s := State{}.ApplySubs(sampleSubs(), "a1").openDeleteConfirm()
	menu := s.ToPageState(width, height).deleteLayout()
	require.GreaterOrEqual(t, menu.HintTop, 0)
	require.Len(t, menu.Hints, 1)
	require.Len(t, menu.Hints[0], 2)

	left, top, _, _ := menu.Dialog.Bounds()
	hintY := top + 1 + menu.HintTop
	hintStart := menu.InnerWidth - ansi.StringWidth(common.FormatInlineHintRow(menu.Hints[0]))
	escOffset := ansi.StringWidth(menu.Hints[0][0].Key+" "+menu.Hints[0][0].Desc) + 3

	// Clicking Esc/n hint cancels deletion.
	canceled, cmd := s.HandleMouseLeft(left+2+hintStart+escOffset, hintY, width, height)
	require.Nil(t, cmd)
	require.Empty(t, canceled.deleteUID)

	// Clicking Enter/y hint confirms deletion.
	confirmed, cmd := s.HandleMouseLeft(left+2+hintStart, hintY, width, height)
	require.NotNil(t, cmd)
	require.Empty(t, confirmed.deleteUID)
	require.Equal(t, "a1", cmd().(messages.SubDeleteDoneMsg).UID)
}

func TestUpdate_MKeyOpensMergeEditor(t *testing.T) {
	// 有选中项时按 m 打开全局/当前订阅 merge 选择弹窗；选 1 或 2 启动对应外部编辑器。
	s := State{}.ApplySubs(sampleSubs(), "")
	s.selected = 0
	s, cmd := s.Update(newRuneKey("m"))
	require.Nil(t, cmd)
	require.True(t, s.mergeChoice.open)
	assert.Equal(t, "a1", s.mergeChoice.uid)

	sGlobal, cmdGlobal := s.Update(newRuneKey("1"))
	assert.False(t, sGlobal.mergeChoice.open)
	require.NotNil(t, cmdGlobal, "选择全局覆写应发出打开外部编辑器的命令")

	s, _ = s.Update(newRuneKey("m"))
	require.True(t, s.mergeChoice.open)
	sProfile, cmdProfile := s.Update(newRuneKey("2"))
	assert.False(t, sProfile.mergeChoice.open)
	require.NotNil(t, cmdProfile, "选择订阅独立覆写应发出打开外部编辑器的命令")

	// 空列表按 m 直接打开全局覆写编辑器。
	empty := State{}.ApplySubs(nil, "")
	empty, cmdEmpty := empty.Update(newRuneKey("m"))
	assert.False(t, empty.mergeChoice.open)
	require.NotNil(t, cmdEmpty)
}

func TestMergeEditorTargetProfileWritesPerProfileMerge(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	svc := service.NewProfileService(nil)
	p, err := svc.AddProfileFromTemplate("MergeProfile")
	require.NoError(t, err)

	ed := &mergeEditor{
		command:   []string{"sh", "-c", `printf 'log-level: debug\n' > "$1"`, "sh"},
		targetUID: p.UID,
	}
	require.NoError(t, ed.Run())
	assert.True(t, ed.changed)
	got, err := svc.ReadProfileMerge(p.UID)
	require.NoError(t, err)
	assert.Equal(t, "log-level: debug\n", string(got))
	global, err := svc.LoadMerge()
	require.NoError(t, err)
	assert.Empty(t, global)
}

func TestOpenMergeExternalEditor_NoSelection(t *testing.T) {
	// 无论列表是否为空，都可以打开全局覆写配置。
	s := State{}.ApplySubs(nil, "")
	_, cmd := s.openMergeExternalEditor()
	assert.NotNil(t, cmd, "空列表也应该发出编辑器命令")
}

func TestOpenEditForm_PrefillsCurrentSub(t *testing.T) {
	s := State{}.ApplySubs(sampleSubs(), "")
	s.selected = 1 // 选中 b2（local）

	s, _ = s.openEditForm()
	require.True(t, s.showEditForm)
	assert.Equal(t, "b2", s.editUID)
	// 名称与来源应预填
	assert.Equal(t, "订阅B", s.editForm.nameField.Value())
	assert.Equal(t, "/etc/mihomo/b.yaml", s.editForm.srcField.Value())
	assert.False(t, s.editForm.kindRemote, "local 订阅应标记为非 remote")
}

func TestOpenEditForm_EmptyList(t *testing.T) {
	s := State{}.ApplySubs(nil, "")
	s, _ = s.openEditForm()
	assert.False(t, s.showEditForm, "空列表不应打开编辑表单")
}

func TestUpdate_EKeyOpensEditForm(t *testing.T) {
	// 按 e 应打开编辑表单
	s := State{}.ApplySubs(sampleSubs(), "")
	s.selected = 0
	s, _ = s.Update(newRuneKey("e"))
	assert.True(t, s.showEditForm, "e 应触发编辑表单")
	assert.Equal(t, "a1", s.editUID)
}

func TestHandleEditFormSubmit_DispatchesEditCmd(t *testing.T) {
	s := State{}.ApplySubs(sampleSubs(), "")
	s.selected = 1
	s, _ = s.openEditForm()

	// 修改名称后按 Enter 提交
	form := s.editForm
	form.nameField.SetValue("新名称")
	form.srcField.SetValue("https://new.io/sub")
	s.editForm = form

	s, cmd := s.handleEditFormUpdate(tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	assert.False(t, s.showEditForm, "提交后表单应关闭")
	assert.Empty(t, s.editUID)
}

func TestHandleEditFormCancel_ClosesForm(t *testing.T) {
	s := State{}.ApplySubs(sampleSubs(), "")
	s.selected = 0
	s, _ = s.openEditForm()

	s, cmd := s.handleEditFormUpdate(tea.KeyMsg{Type: tea.KeyEsc})
	assert.Nil(t, cmd)
	assert.False(t, s.showEditForm, "Esc 应关闭编辑表单")
	assert.Empty(t, s.editUID)
}

func TestSubEditorReportsBlankEditor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", "")
	t.Setenv("VISUAL", " \t")
	t.Setenv("EDITOR", "   ")

	_, cmd := State{}.Update(newRuneKey("m"))
	if cmd == nil {
		t.Fatal("expected an editor error command")
	}
	msg := cmd()
	result, ok := msg.(messages.MergeEditFinishedMsg)
	if !ok || result.Err == nil {
		t.Fatalf("expected an editor error, got %#v", msg)
	}
}

func TestSubscriptionReopeningSearchRestoresAllRows(t *testing.T) {
	for _, exit := range []tea.KeyType{tea.KeyEsc, tea.KeyEnter} {
		t.Run(exit.String(), func(t *testing.T) {
			s := State{}.ApplySubs(sampleSubs(), "")
			s, _ = s.Update(newRuneKey("/"))
			for _, char := range "Group" {
				s, _ = s.Update(newRuneKey(string(char)))
			}
			s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
			require.Equal(t, []int{2}, s.filteredIdx)
			s, _ = s.Update(newRuneKey("/"))
			s, _ = s.Update(tea.KeyMsg{Type: exit})
			require.False(t, s.filterMode)
			require.Empty(t, s.filter)
			require.Equal(t, []int{0, 1, 2}, s.filteredIdx)
		})
	}
}

func TestSubscriptionConcurrentDifferentProfileUpdatesAndDuplicateGuard(t *testing.T) {
	i18n.Init()
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())

	var hitsA, hitsB, hitsC atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			hitsA.Add(1)
		case "/b":
			hitsB.Add(1)
		case "/c":
			hitsC.Add(1)
		}
		_, _ = w.Write([]byte("proxies: []\n"))
	}))
	defer srv.Close()

	svc := service.NewProfileService(nil)
	a, err := svc.AddProfile("Sub-A", profile.SubSource{Kind: profile.SourceRemote, URL: srv.URL + "/a"})
	require.NoError(t, err)
	b, err := svc.AddProfile("Sub-B", profile.SubSource{Kind: profile.SourceRemote, URL: srv.URL + "/b"})
	require.NoError(t, err)
	c, err := svc.AddProfile("Sub-C", profile.SubSource{Kind: profile.SourceRemote, URL: srv.URL + "/c"})
	require.NoError(t, err)
	local, err := svc.AddProfile("Sub-Local", profile.SubSource{Kind: profile.SourceLocal, Path: "/tmp/nonexistent-sub.yaml"})
	require.NoError(t, err)
	subs, _, err := svc.ListProfiles()
	require.NoError(t, err)

	s := NewState(svc).ApplySubs(subs, a.UID)
	// Start manual update on Sub-A.
	s, cmdA := s.Update(newRuneKey("u"))
	require.NotNil(t, cmdA)
	require.True(t, s.IsUpdatingUID(a.UID))

	// Re-triggering the same subscription while in flight is ignored.
	sSame, cmdDup := s.Update(newRuneKey("u"))
	require.Nil(t, cmdDup)
	require.Equal(t, s.IsUpdatingUID(a.UID), sSame.IsUpdatingUID(a.UID))

	// Pressing 'u' or clicking refresh on another subscription starts it concurrently.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyDown})
	s, cmdB := s.Update(newRuneKey("u"))
	require.NotNil(t, cmdB)
	require.True(t, s.IsUpdatingUID(a.UID))
	require.True(t, s.IsUpdatingUID(b.UID))

	// Both updating cards animate simultaneously while Sub-C and Sub-Local stay idle.
	s.updateAnimFrame = 2
	rendered := ansi.Strip(RenderSubPage(s.ToPageState(150, 26)))
	spin2 := subUpdateSpinner(2)
	updating := " " + i18n.T("sub.card.remote") + " [" + spin2 + " " + i18n.T("sub.updating") + "]"
	require.Contains(t, rendered, "Sub-A"+updating)
	require.Contains(t, rendered, "Sub-B"+updating)
	require.NotContains(t, rendered, "Sub-C"+updating)
	require.NotContains(t, rendered, local.Name+" ["+spin2)

	// Completing Sub-A keeps Sub-B active and retains animation progress; clearing Sub-B resets frame.
	s = s.ClearUpdating(a.UID)
	require.False(t, s.IsUpdatingUID(a.UID))
	require.True(t, s.IsUpdatingUID(b.UID))
	require.Equal(t, 2, s.updateAnimFrame)

	// Pressing 'U' while Sub-B is individually updating batches only the remaining remote profiles (Sub-A & Sub-C).
	s, batchCmd := s.Update(newRuneKey("U"))
	require.NotNil(t, batchCmd)
	require.True(t, s.BatchUpdating())
	batchMsg := batchCmd().(messages.SubBatchFetchDoneMsg)
	require.NoError(t, batchMsg.Err)
	require.Equal(t, 2, batchMsg.Total)
	require.Equal(t, int32(1), hitsA.Load())
	require.Zero(t, hitsB.Load())
	require.Equal(t, int32(1), hitsC.Load())
	_ = c

	s = s.ClearBatchUpdating()
	s = s.ClearUpdating(b.UID)
	require.False(t, s.IsUpdatingUID(b.UID))
	require.Zero(t, s.updateAnimFrame)
}

func TestSubscriptionCommandsStopWithApplication(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	var hits atomic.Int32
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer server.Close()
	svc := service.NewProfileService(nil)
	p, err := svc.AddProfile("sample", service.SubSource{URL: server.URL, UpdateInterval: 1})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan tea.Msg, 1)
	go func() { done <- UpdateSubCmd(ctx, svc, p.UID)() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case msg := <-done:
		require.ErrorIs(t, msg.(messages.SubFetchErrorMsg).Err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("subscription was not canceled")
	}
	for _, cmd := range []tea.Cmd{UpdateAllRemoteSubsCmd(ctx, svc), UpdateRemoteSubsCmd(ctx, svc, []string{p.UID}), AutoUpdateDueSubsCmd(ctx, svc)} {
		result := cmd().(messages.SubBatchFetchDoneMsg)
		require.Len(t, result.Items, 1)
		require.Equal(t, "canceled", result.Items[0].Stage)
	}
	require.EqualValues(t, 1, hits.Load())
}
