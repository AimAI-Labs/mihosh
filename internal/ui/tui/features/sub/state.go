package sub

// state.go — 订阅页完整状态与按键/鼠标分发。
//
// 交互模式（互斥）：普通列表 / 搜索输入 / 添加表单 / 删除确认。
// 弹窗激活时吞掉底层按键（与 rules 页一致）。
// 「编辑覆写」改为外部编辑器（按 m），不在 TUI 内维护弹窗状态。

import (
	"context"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// 交互模式常量（供 help 包镜像，见 help/view.go subMode*）。
const (
	ModeNormal     = 0
	ModeSearch     = 1
	ModeAddForm    = 2
	ModeDeleteConf = 4
)

// State 订阅页完整状态。
type State struct {
	lifetime     context.Context
	subs         []service.Profile
	filteredIdx  []int // 过滤后的订阅在 subs 中的索引
	activeUID    string
	filter       string
	filterMode   bool
	filterEngine FilterEngine
	selected     int
	scrollTop    int
	listMode     bool
	pageHeight   int
	pageWidth    int

	// 弹窗/输入模式
	showAddForm  bool
	addForm      *addForm
	showEditForm bool // 编辑当前选中订阅（名称 + 来源）
	editUID      string
	editForm     *addForm
	template     templateModal
	mergeChoice  mergeChoiceModal
	deleteUID    string
	deleting     bool
	file         fileView
	diffOptions  *service.FileDiffOptions
	savingDiff   bool
	history      historyView

	// 鼠标双击
	doubleClickDetector common.DoubleClickDetector[struct{}]

	updatingUIDs      map[string]struct{} // 正在异步更新中的订阅 UID 集合（copy-on-write）
	batchUpdating     bool                // 当前是否正在批量更新远程订阅
	updateAnimFrame   int                 // 更新加载动画与边框流动帧序号
	updateAnimPending bool                // 防止重复调度动画定时器

	svc *service.ProfileService
}

const subUpdateAnimInterval = 80 * time.Millisecond

func (s State) WithLifetime(ctx context.Context) State { s.lifetime = ctx; return s }

// NewState 初始化订阅配置状态
func NewState(svc *service.ProfileService) State {
	return State{
		svc: svc,
	}
}

// FilterEngine 订阅搜索匹配引擎（与 rules 页一致语义）。
type FilterEngine = common.SearchEngine

const (
	FilterSubstring = common.SearchSubstring
	FilterRegex     = common.SearchRegex
	FilterFuzzy     = common.SearchFuzzy
)

// ToPageState 转换为渲染层所需的 PageState。
func (s State) ToPageState(width, height int) PageState {
	var addFormVal, editFormVal addForm
	if s.addForm != nil {
		addFormVal = *s.addForm
	}
	if s.editForm != nil {
		editFormVal = *s.editForm
	}
	var updating map[string]bool
	if len(s.updatingUIDs) > 0 {
		updating = make(map[string]bool, len(s.updatingUIDs))
		for uid := range s.updatingUIDs {
			updating[uid] = true
		}
	}
	return PageState{
		Subs:            s.subs,
		FilteredIdx:     s.filteredIdx,
		ActiveUID:       s.activeUID,
		FilterText:      s.filter,
		FilterMode:      s.filterMode,
		FilterEngine:    s.filterEngine,
		Selected:        s.selected,
		ScrollTop:       s.scrollTop,
		ListMode:        s.listMode,
		Width:           width,
		Height:          height,
		ShowAddForm:     s.showAddForm,
		AddForm:         addFormVal,
		ShowEditForm:    s.showEditForm,
		EditForm:        editFormVal,
		Template:        s.template,
		MergeChoice:     s.mergeChoice,
		DeleteUID:       s.deleteUID,
		UpdatingUIDs:    updating,
		BatchUpdating:   s.batchUpdating,
		UpdateAnimFrame: s.updateAnimFrame,
		File:            s.file,
		History:         s.history,
	}
}

// ActiveUID 返回当前激活订阅的 UID（供 update.go 区分编辑的是否为激活订阅）。
func (s State) ActiveUID() string { return s.activeUID }

// Mode 返回当前交互模式（供 help 弹窗）。
func (s State) Mode() int {
	switch {
	case s.filterMode:
		return ModeSearch
	case s.showAddForm, s.showEditForm:
		return ModeAddForm
	case s.deleteUID != "":
		return ModeDeleteConf
	default:
		return ModeNormal
	}
}

// Querying 是否处于输入捕获模式（供主 Model 的 isInputCapturing 判断）。
func (s State) Querying() bool {
	return s.filterMode || s.showAddForm || s.showEditForm || s.template.open || s.mergeChoice.open || s.deleteUID != "" || s.file.mode != fileClosed || s.history.mode != historyClosed
}

// ApplySubs 应用加载的订阅列表与激活 UID，并重建过滤缓存。
func (s State) ApplySubs(subs []service.Profile, active string) State {
	s.subs = subs
	s.activeUID = active
	if s.deleteUID != "" && deleteTargetIndex(subs, s.deleteUID) < 0 {
		s.deleteUID = ""
	}
	if cap(s.filteredIdx) < len(subs) {
		s.filteredIdx = make([]int, 0, len(subs))
	}
	s.updateFiltered()
	if len(s.filteredIdx) == 0 {
		s.selected = 0
		s.scrollTop = 0
	} else {
		if s.selected >= len(s.filteredIdx) {
			s.selected = len(s.filteredIdx) - 1
		}
		if s.selected < 0 {
			s.selected = 0
		}
		if s.scrollTop > s.selected {
			s.scrollTop = s.selected
		}
	}
	return s
}

// Update 处理按键，分派到当前激活的子模式。
func (s State) Update(msg tea.Msg) (State, tea.Cmd) {
	switch msg := msg.(type) {
	case messages.SubDeleteDoneMsg:
		s.deleting = false
		if msg.Err == nil {
			s = s.ClearUpdating(msg.UID)
		}
		return s, nil
	case templateCreatedMsg:
		s.template.submitting = false
		if msg.err != nil {
			s.template.errText = msg.err.Error()
			return s, nil
		}
		s.template = templateModal{}
		return s, templateCreatedNoticeCmd(s.svc, msg)
	case messages.SubDiffSavedMsg:
		s.savingDiff = false
		if msg.Options != s.currentDiffOptions() {
			return s, s.saveDiffOptions()
		}
		return s, nil
	case messages.SubFileLoadedMsg:
		if s.file.loading && s.file.request == msg.Request {
			s.file.loading = false
			s.file.diff, s.file.err = msg.Diff, msg.Err
		}
		return s, nil
	case messages.SubFileViewerClosedMsg:
		if s.file.mode == fileMenu && s.file.request == msg.Request {
			s.file.err = msg.Err
		}
		return s, nil
	case messages.SubHistoryLoadedMsg:
		if s.history.mode != historyClosed && s.history.request == msg.Request {
			s.history.loading = false
			s.history.snapshots = msg.Snapshots
			s.history.err = msg.Err
			if s.history.selected >= len(s.history.snapshots) {
				s.history.selected = max(0, len(s.history.snapshots)-1)
			}
		}
		return s, nil
	case messages.SubHistoryDiffMsg:
		if s.history.mode == historyDiff && s.history.request == msg.Request {
			s.history.loading = false
			s.history.diff = msg.Rows
			s.history.err = msg.Err
		}
		return s, nil
	case messages.PageResizeMsg:
		s.pageWidth = msg.Width
		s.pageHeight = msg.Height
		if s.showAddForm && s.addForm != nil {
			f := *s.addForm
			f.resize(msg.Width, msg.Height)
			s.addForm = &f
		}
		if s.showEditForm && s.editForm != nil {
			f := *s.editForm
			f.resize(msg.Width, msg.Height)
			s.editForm = &f
		}
		s.clampScroll()
		return s, nil
	case messages.PageMouseScrollMsg:
		s.pageWidth, s.pageHeight = msg.Width, msg.Height
		if s.history.mode != historyClosed {
			if s.history.mode == historyList {
				if msg.Up && s.history.selected > 0 {
					s.history.selected--
				} else if !msg.Up && s.history.selected < len(s.history.snapshots)-1 {
					s.history.selected++
				}
			} else if msg.Up && s.history.top > 0 {
				s.history.top--
			} else if !msg.Up {
				s.history.top++
			}
			return s, nil
		}
		if s.file.mode != fileClosed {
			delta := 1
			if msg.Up {
				delta = -1
			}
			s.file.scroll(delta, msg.Width, msg.Height)
			return s, nil
		}
		if s.mergeChoice.open {
			if msg.Up {
				s.mergeChoice.selected = 0
			} else {
				s.mergeChoice.selected = 1
			}
			return s, nil
		}
		if s.showAddForm || s.showEditForm {
			return s.scrollForm(msg)
		}
		return s.HandleMouseScroll(msg.Up), nil
	case messages.PageMouseClickMsg:
		if s.history.mode != historyClosed {
			return s.clickHistory(msg)
		}
		if s.file.mode != fileClosed {
			return s.clickFile(msg)
		}
		return s.HandleMouseLeft(msg.X, msg.Y, msg.Width, msg.Height)
	case tea.KeyMsg:
		// 弹窗优先拦截
		if s.history.mode != historyClosed {
			return s.handleHistoryKey(msg)
		}
		if s.file.mode != fileClosed {
			return s.handleFileKey(msg)
		}
		if s.deleteUID != "" {
			return s.handleDeleteKey(msg)
		}
		if s.mergeChoice.open {
			return s.handleMergeChoiceKey(msg)
		}
		if s.template.open {
			return s.handleTemplateKey(msg)
		}
		if s.showAddForm {
			return s.handleAddFormUpdate(msg)
		}
		if s.showEditForm {
			return s.handleEditFormUpdate(msg)
		}
		if s.filterMode {
			return s.handleFilterMode(msg)
		}

		columns := s.layoutColumns()
		switch {
		case key.Matches(msg, common.Keys.Up):
			s.moveSelection(-columns)
		case key.Matches(msg, common.Keys.Down):
			s.moveSelection(columns)
		case columns > 1 && key.Matches(msg, common.Keys.Left):
			if s.selected%columns > 0 {
				s.moveSelection(-1)
			}
		case columns > 1 && key.Matches(msg, common.Keys.Right):
			if s.selected%columns < columns-1 {
				s.moveSelection(1)
			}
		case msg.String() == "v":
			s.setLayout(!s.listMode)
		case msg.String() == "enter":
			return s.activateSelected()
		case msg.String() == "u":
			return s.updateSelected(nil)
		case msg.String() == "alt+d" || msg.String() == "alt+p":
			useProxy := msg.String() == "alt+p"
			return s.updateSelected(&useProxy)
		case msg.String() == "U":
			return s.updateAllRemote()
		case msg.String() == "m":
			return s.openMergeChoiceModal()
		case msg.String() == "c":
			return s.openFileMenu(), nil
		case msg.String() == "H":
			return s.openHistoryModal()
		case msg.String() == "e":
			return s.openEditForm()
		case msg.String() == "n":
			s.showAddForm = true
			f := newAddForm()
			f.resize(s.pageWidth, s.pageHeight)
			s.addForm = &f
		case msg.String() == "T":
			s.template = newTemplateModal()
			return s, textinput.Blink
		case msg.String() == "d":
			return s.openDeleteConfirm(), nil
		case msg.String() == "/":
			s.filterMode = true
			s.filter = ""
			s.updateFiltered()
		case key.Matches(msg, common.Keys.Refresh):
			return s, RefreshSubs(s.svc)
		case key.Matches(msg, common.Keys.Escape):
			if s.filter != "" {
				s.filter = ""
				s.selected = 0
				s.scrollTop = 0
				s.updateFiltered()
			}
		}
	}
	return s, nil
}

// handleFilterMode 搜索输入模式。
func (s State) handleFilterMode(msg tea.KeyMsg) (State, tea.Cmd) {
	query := common.SearchQuery{Text: s.filter, Engine: s.filterEngine}
	switch query.HandleKey(msg) {
	case common.SearchActionCancel:
		s.filterMode = false
	case common.SearchActionConfirm:
		s.filterMode = false
		s.selected = 0
		s.scrollTop = 0
	case common.SearchActionChanged:
		s.filter, s.filterEngine = query.Text, query.Engine
		s.updateFiltered()
		s.selected = 0
		s.scrollTop = 0
	}
	return s, nil
}

// activateSelected 激活当前选中订阅。
func (s State) activateSelected() (State, tea.Cmd) {
	if len(s.filteredIdx) == 0 || s.selected < 0 || s.selected >= len(s.filteredIdx) {
		return s, nil
	}
	uid := s.subs[s.filteredIdx[s.selected]].UID
	return s, ActivateSubCmd(s.svc, uid)
}

// updateSelected 拉取当前选中订阅（允许与其他不同订阅并发更新，阻止同一订阅重复拉取）。
func (s State) updateSelected(useProxy *bool) (State, tea.Cmd) {
	if len(s.filteredIdx) == 0 || s.selected < 0 || s.selected >= len(s.filteredIdx) {
		return s, nil
	}
	p := s.subs[s.filteredIdx[s.selected]]
	if (useProxy != nil && p.Source.Kind != service.SourceRemote) || s.isUIDUpdating(p.UID, p.Source.Kind) {
		return s, nil
	}
	s = s.SetUpdating(p.UID)
	return s, updateSubCmd(s.lifetime, s.svc, p.UID, useProxy)
}

// updateAllRemote 一键批量更新全部远程订阅（跳过已处于单条更新中的订阅）。
func (s State) updateAllRemote() (State, tea.Cmd) {
	if s.batchUpdating {
		return s, nil
	}
	if len(s.updatingUIDs) == 0 {
		s.batchUpdating = true
		return s, UpdateAllRemoteSubsCmd(s.lifetime, s.svc)
	}
	var remaining []string
	for _, p := range s.subs {
		if p.Source.Kind == service.SourceRemote && !s.IsUpdatingUID(p.UID) {
			remaining = append(remaining, p.UID)
		}
	}
	if len(remaining) == 0 {
		return s, nil
	}
	s.batchUpdating = true
	return s, UpdateRemoteSubsCmd(s.lifetime, s.svc, remaining)
}

// BatchUpdating 返回是否正在执行批量/自动订阅更新。
func (s State) BatchUpdating() bool { return s.batchUpdating }

// SetBatchUpdating 标记正在批量更新远程订阅。
func (s State) SetBatchUpdating() State {
	s.batchUpdating = true
	return s
}

// ClearBatchUpdating 清除批量更新标记。
func (s State) ClearBatchUpdating() State {
	s.batchUpdating = false
	if !s.isUpdating() {
		s.updateAnimFrame = 0
	}
	return s
}

// SetUpdating 标记指定的订阅为正在更新（copy-on-write 维护并发集合）。
func (s State) SetUpdating(uid string) State {
	if uid == "" {
		return s
	}
	next := make(map[string]struct{}, len(s.updatingUIDs)+1)
	for existing := range s.updatingUIDs {
		next[existing] = struct{}{}
	}
	next[uid] = struct{}{}
	s.updatingUIDs = next
	return s
}

// ClearUpdating 清除指定订阅的正在更新标记。
func (s State) ClearUpdating(uid string) State {
	if uid != "" && len(s.updatingUIDs) > 0 {
		if _, ok := s.updatingUIDs[uid]; ok {
			if len(s.updatingUIDs) == 1 {
				s.updatingUIDs = nil
			} else {
				next := make(map[string]struct{}, len(s.updatingUIDs)-1)
				for existing := range s.updatingUIDs {
					if existing != uid {
						next[existing] = struct{}{}
					}
				}
				s.updatingUIDs = next
			}
		}
	}
	if !s.isUpdating() {
		s.updateAnimFrame = 0
	}
	return s
}

// IsUpdatingUID reports whether uid currently has an individual update in flight.
func (s State) IsUpdatingUID(uid string) bool {
	_, ok := s.updatingUIDs[uid]
	return ok
}

func (s State) isUIDUpdating(uid string, kind service.SourceKind) bool {
	return s.IsUpdatingUID(uid) || (s.batchUpdating && kind == service.SourceRemote)
}

func (s State) isUpdating() bool { return len(s.updatingUIDs) > 0 || s.batchUpdating }

// StartUpdateAnim schedules a single tick when the visible list contains an updating subscription.
func (s *State) StartUpdateAnim() tea.Cmd {
	if s.updateAnimPending || !s.isUpdating() || !s.hasVisibleUpdate() {
		return nil
	}
	s.updateAnimPending = true
	return tea.Tick(subUpdateAnimInterval, func(time.Time) tea.Msg {
		return messages.SubUpdateAnimTickMsg{}
	})
}

func (s State) hasVisibleUpdate() bool {
	if s.pageWidth <= 0 || s.pageHeight <= subFixedLines+1 || len(s.filteredIdx) == 0 {
		return false
	}
	window := s.listGrid().Window
	for _, idx := range s.filteredIdx[window.Start:window.End] {
		p := s.subs[idx]
		if s.isUIDUpdating(p.UID, p.Source.Kind) {
			return true
		}
	}
	return false
}

// AdvanceUpdateAnim advances the spinner and border flow frame when visible on the Subscriptions page.
func (s State) AdvanceUpdateAnim(visible bool) (State, tea.Cmd) {
	s.updateAnimPending = false
	if !visible {
		return s, nil
	}
	cmd := s.StartUpdateAnim()
	if cmd != nil {
		s.updateAnimFrame++
	}
	return s, cmd
}

// openEditForm 打开当前选中订阅的编辑表单（预填名称 + 来源）。
func (s State) openEditForm() (State, tea.Cmd) {
	if len(s.filteredIdx) == 0 || s.selected < 0 || s.selected >= len(s.filteredIdx) {
		return s, nil
	}
	p := s.subs[s.filteredIdx[s.selected]]
	form := newAddForm()
	form.nameField.SetValue(p.Name)
	form.srcField.SetValue(p.Source.Display())
	form.kindRemote = p.Source.Kind == service.SourceRemote
	form.useProxy = p.Source.UseProxy
	form.uaField.SetValue(p.Source.UserAgent)
	form.skipTLS = p.Source.InsecureSkipVerify
	form.updateInterval = p.Source.UpdateInterval
	form.copySource = common.ClipboardAvailable()
	form.resize(s.pageWidth, s.pageHeight)
	// 焦点重新落到名称字段（SetValue 后 textinput 仍处于 Focus 状态）
	form.focusCurrent()
	s.showEditForm = true
	s.editUID = p.UID
	s.editForm = &form
	return s, nil
}

// handleEditFormUpdate 处理编辑表单按键（与添加表单逻辑共用）。
func (s State) handleEditFormUpdate(msg tea.KeyMsg) (State, tea.Cmd) {
	form := newAddForm()
	if s.editForm != nil {
		form = *s.editForm
	}
	next, submit, cmd, closed := updateFormFields(msg, form)
	if closed {
		// Esc：关闭并清空
		s.showEditForm = false
		s.editUID = ""
		s.editForm = nil
		return s, nil
	}
	if submit {
		name := next.nameField.Value()
		src := next.buildSource()
		uid := s.editUID
		s.showEditForm = false
		s.editUID = ""
		s.editForm = nil
		return s, EditSubCmd(s.svc, uid, name, src)
	}
	s.editForm = &next
	return s, cmd
}

// HandleMouseScroll 鼠标滚轮（按单一项顺次切换选中，卡片网格自动滚动到可见位置）。
func (s State) HandleMouseScroll(up bool) State {
	if s.Querying() {
		return s
	}
	delta := 1
	if up {
		delta = -1
	}
	s.moveSelection(delta)
	return s
}

// HandleMouseLeft 处理列表单击/双击。
func (s State) HandleMouseLeft(pageX, pageY, pageWidth, pageHeight int) (State, tea.Cmd) {
	s.pageWidth, s.pageHeight = pageWidth, pageHeight
	if s.deleteUID != "" {
		return s.clickDeleteConfirm(pageX, pageY, pageWidth, pageHeight)
	}
	if s.mergeChoice.open {
		return s.clickMergeChoice(pageX, pageY, pageWidth, pageHeight)
	}
	if s.template.open {
		return s.clickTemplateModal(pageX, pageY, pageWidth, pageHeight)
	}
	s.clampScroll()
	if s.showAddForm || s.showEditForm {
		ps := s.ToPageState(pageWidth, pageHeight)
		left, top, right, bottom := resolveFormBounds(ps, pageWidth, pageHeight)
		if pageX < left || pageX >= right || pageY < top || pageY >= bottom {
			s.showAddForm = false
			s.addForm = nil
			s.showEditForm = false
			s.editUID = ""
			s.editForm = nil
		} else {
			return s.clickForm(pageX-left-2, pageY-top-1, pageWidth, pageHeight)
		}
		return s, nil
	}

	// 列表命中
	if s.filterMode {
		if pageY >= subHeaderHeight {
			s.filterMode = false
		}
		return s, nil
	}
	if list, hit := subLayoutHit(pageX, pageY, pageWidth); hit {
		s.setLayout(list)
		return s, nil
	}
	if common.HitSearchHeaderBar(pageX, pageY, pageWidth, subLayoutMenuWidth(pageWidth)) {
		s.filterMode = true
		return s, nil
	}
	grid := s.listGrid()
	y := pageY - subFixedLines
	idx := grid.ItemAt(pageX, y)
	if idx < 0 {
		return s, nil
	}

	originX, originY, cardWidth := grid.CardOrigin(idx)
	if y == originY+1 {
		p := s.subs[s.filteredIdx[idx]]
		direct, proxy := subCardRefreshButtons(p.Source.Kind, s.isUIDUpdating(p.UID, p.Source.Kind), cardWidth, grid.CardHeight)
		if useProxy, hit := subCardRefreshHit(pageX-originX, cardWidth, direct, proxy); hit {
			s.doubleClickDetector = common.DoubleClickDetector[struct{}]{}
			s.selected = idx
			return s.updateSelected(&useProxy)
		}
	}

	now := time.Now()
	isDouble := s.doubleClickDetector.IsDoubleClick(struct{}{}, idx, now)

	s.selected = idx
	s.clampScroll()

	if isDouble {
		// 双击激活
		return s.activateSelected()
	}
	return s, nil
}

func (s *State) moveSelection(delta int) {
	s.selected += delta
	s.clampScroll()
}

func (s State) layoutColumns() int {
	if s.listMode {
		return 1
	}
	return subCardColumns(s.pageWidth)
}

func (s *State) setLayout(list bool) {
	if s.listMode != list {
		s.listMode = list
		s.doubleClickDetector = common.DoubleClickDetector[struct{}]{}
		s.clampScroll()
	}
}

// clampScroll 确保选中项可见。
func (s *State) clampScroll() {
	window := s.listGrid().Window
	s.selected, s.scrollTop = window.Selected, window.Start
}

func (s State) listGrid() common.CardGrid {
	return subListGrid(len(s.filteredIdx), s.selected, s.scrollTop, s.pageWidth, s.pageHeight, s.listMode)
}

// updateFiltered 重建过滤缓存。
func (s *State) updateFiltered() {
	s.filteredIdx = s.filteredIdx[:0]
	if len(s.subs) == 0 {
		return
	}
	if s.filter == "" {
		for i := range s.subs {
			s.filteredIdx = append(s.filteredIdx, i)
		}
		return
	}

	match := (common.SearchQuery{Text: s.filter, Engine: s.filterEngine}).Matcher(common.MatchAllKeywords)
	for i, p := range s.subs {
		if match(p.Name + " " + p.Source.Display() + " " + p.Source.Kind.String()) {
			s.filteredIdx = append(s.filteredIdx, i)
		}
	}
}

// InputCapture declares which input belongs to the current page mode.
func (s State) InputCapture() common.InputCapture {
	return common.InputCapture{
		Active:    s.Querying(),
		Modal:     s.deleteUID != "" || s.template.open || s.mergeChoice.open,
		Help:      s.filterMode || s.showAddForm || s.showEditForm || s.template.open || s.mergeChoice.open,
		Interrupt: s.Querying(),
	}
}
