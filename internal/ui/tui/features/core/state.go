package core

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/preferences"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type State struct {
	serviceLog          messages.CoreServiceLogMsg
	serviceLogsMode     bool
	serviceSelection    serviceStatusSelection
	doctor              doctorState
	serviceScroll       int
	serviceFocus        bool
	pendingServiceFocus bool
	serviceActionIdx    int
	svc                 *service.CoreService
	Status              service.CoreStatus
	Release             service.Release
	Err                 error
	coreTask
	geoTask              coreTask
	nextOperationID      uint64
	Editing              bool
	form                 string
	formErr              error
	formRelease          service.Release
	networkForm          networkForm
	args                 []string
	fields               []textinput.Model
	focus                int
	choice               int
	formSelection        int
	formScroll           int
	dialogScroll         int
	formFollowFocus      bool
	viewWidth            int
	viewHeight           int
	scroll               int
	tab                  int
	selected             int
	followSelection      bool
	connected            bool
	externalVersion      string
	connectionChecked    bool
	catalog              releaseCatalog
	menuClicks           common.DoubleClickDetector[string]
	geoFiles             []service.GeoDataFile
	geoErr               error
	downloadRoute        string
	shellPath            string
	editor               preferences.State
	sysStatusPending     bool
	externalSystemStatus string
	externalLogs         string
	externalLogsMode     bool
	sysStatusGeneration  uint64
}

type coreTask struct {
	Busy       bool
	Progress   service.Progress
	task       string
	cancel     context.CancelFunc
	updates    chan service.Progress
	generation uint64
}

func NewState(svc *service.CoreService, configSvc *service.ConfigService, client *service.Client) State {
	if configSvc == nil {
		configSvc = service.NewConfigService()
	}
	release := svc.CachedRelease()
	if !release.IsStable() {
		release = service.PinnedRelease()
	}
	if asset, err := release.SelectAsset(runtime.GOOS, runtime.GOARCH); err == nil {
		release.Assets = []service.Asset{asset}
	}
	var status service.Status
	var downloadRoute string
	if cfg, err := service.Load(); err == nil && cfg != nil {
		status.ShellProxy = cfg.ShellProxy
		downloadRoute = cfg.Core.DownloadRoute
	}
	return State{svc: svc, Status: status, downloadRoute: downloadRoute, editor: preferences.NewMihomoState(configSvc, client, svc), Release: release, followSelection: true, catalog: releaseCatalog{page: service.ReleasePage{Releases: []service.Release{release}}, cleanup: &releaseCleanup{}}}
}
func (s State) Refresh() tea.Cmd {
	if s.svc == nil {
		return nil
	}
	status := func() tea.Msg {
		status, err := s.svc.StatusSummary()
		return messages.CoreStatusMsg{Status: status, Err: err}
	}
	if s.isDownloadsPage() {
		return tea.Batch(status, s.refreshGeoData())
	}
	if s.tab == 4 {
		logCmd := preferences.FetchManagedSysStatusCmd()
		if s.serviceLogsMode {
			unit := s.Status.ServiceUnit
			logCmd = func() tea.Msg {
				out, err := service.FetchServiceLogs(context.Background(), true, unit, 200)
				return messages.CoreServiceLogMsg{Unit: unit, Output: out, Err: err}
			}
		}
		return tea.Batch(status, s.editor.Refresh(), logCmd)
	}
	return status
}

func (s State) ShowsExternalSystemStatus() bool {
	return runtime.GOOS == "linux" && s.svc != nil && s.isAdvancedPage() && !s.Editing && s.Status.Mode == "external"
}

func (s State) PollExternalSystemStatus() (State, tea.Cmd) {
	if s.sysStatusPending || !s.ShowsExternalSystemStatus() {
		return s, nil
	}
	s.sysStatusPending = true
	return s, preferences.FetchSysStatusCmd(s.sysStatusGeneration)
}
func (s *State) Close() {
	s.networkForm.close()
	if s.doctor.cancel != nil {
		s.doctor.cancel()
	}
	if s.catalog.cleanup != nil {
		s.catalog.cleanup.store.close()
	} else {
		s.catalog.store.close()
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.geoTask.cancel != nil {
		s.geoTask.cancel()
	}
	if s.catalog.cancel != nil {
		s.catalog.cancel()
	}
}
func (t coreTask) poll() tea.Cmd {
	id := t.generation
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return messages.CoreProgressTickMsg{ID: id} })
}

func (s State) busy() bool { return s.Busy || s.geoTask.Busy }

func (s State) operationBusy(action string) bool {
	switch action {
	case "geo-update":
		return s.geoTask.Busy || s.Busy && s.task != "install"
	case "install":
		return s.Busy
	default:
		return s.busy()
	}
}

func (s State) begin(action string) (State, tea.Cmd) {
	if s.operationBusy(action) {
		return s, nil
	}
	s.nextOperationID++
	id := s.nextOperationID
	ctx, cancel := context.WithCancel(context.Background())
	updates := make(chan service.Progress, 1)
	task := coreTask{Busy: true, task: action, cancel: cancel, updates: updates, generation: id}
	if action == "geo-update" {
		s.geoTask = task
	} else {
		s.coreTask = task
		s.Err = nil
	}
	notify := func(p service.Progress) {
		select {
		case updates <- p:
		default:
			select {
			case <-updates:
			default:
			}
			select {
			case updates <- p:
			default:
			}
		}
	}
	svc := s.svc
	release := s.Release
	args := append([]string(nil), s.args...)
	s.args = nil
	status := s.Status
	return s, tea.Batch(task.poll(), func() tea.Msg {
		defer cancel()
		var err error
		var result *service.Release
		var shellPath string
		var downloadRoute string
		switch action {
		case "service":
			err = svc.ServiceAction(ctx, args[0])
		case "system-proxy":
			enabled := !status.SystemProxy
			if len(args) > 0 {
				enabled, err = strconv.ParseBool(args[0])
			}
			if err == nil {
				err = svc.SetSystemProxy(ctx, enabled)
			}
		case "tun":
			enabled := !status.TUN
			if len(args) > 0 {
				enabled, err = strconv.ParseBool(args[0])
			}
			if err == nil {
				err = svc.SetTUN(ctx, enabled)
			}
		case "recover":
			err = svc.RecoverNetwork(ctx)
		case "check", "release":
			tag := "latest"
			if action == "release" && len(args) > 0 {
				tag = args[0]
			}
			r, e := svc.Release(ctx, tag, notify)
			err = e
			if e == nil {
				asset, selectErr := r.SelectAsset(runtime.GOOS, runtime.GOARCH)
				if selectErr != nil {
					err = selectErr
				} else {
					r.Assets = []service.Asset{asset}
					result = &r
				}
			}
		case "upgrade":
			err = svc.Upgrade(ctx, notify)
		case "setup":
			err = svc.Setup(ctx, notify)
		case "import":
			err = svc.Import(ctx, args[0], args[1], args[2])
		case "activate":
			err = svc.ActivateVersion(ctx, release.Version())
		case "rollback":
			err = svc.ActivateVersion(ctx, "")
		case "restart":
			err = svc.Restart(ctx)
		case "connect":
			if args[0] == "" {
				err = svc.UseExternal()
				break
			}
			mixed, e := strconv.Atoi(args[2])
			if e != nil {
				err = e
				break
			}
			err = svc.ConnectExternal(args[0], args[1], mixed)
		case "external":
			err = svc.UseExternal()
		case "delete-version":
			err = svc.DeleteVersion(ctx, args[0])
		case "install":
			err = svc.Install(ctx, release, notify)
		case "geo-update":
			err = svc.UpdateGeoData(ctx, args[0], notify)
		case "download-route":
			downloadRoute = args[0]
			err = svc.SaveDownloadRoute(downloadRoute)
		case "shell-proxy":
			enabled := !status.ShellProxy
			if len(args) > 0 {
				enabled, err = strconv.ParseBool(args[0])
			}
			if err == nil {
				shellPath, err = service.SaveShellProxy(enabled)
			}
		case "configure":
			err = svc.Configure()
		case "basic-config":
			_, err = svc.UseBasicConfig(ctx)
		case "start":
			err = svc.Start(ctx)
		case "stop":
			err = svc.StopContext(ctx)
		}
		resultAction := action
		if action == "service" {
			resultAction += "-" + args[0]
		}
		if action == "tun" && !status.Running {
			resultAction = "tun-offline"
		}
		return messages.CoreOperationMsg{ID: id, Release: result, Err: err, Action: resultAction, ShellPath: shellPath, DownloadRoute: downloadRoute}
	})
}
func (s State) Update(msg tea.Msg) (State, tea.Cmd) {
	switch msg := msg.(type) {
	case messages.CoreAcceleratorClickTimeoutMsg:
		if s.form == "network" && !msg.At.IsZero() && msg == s.networkForm.pendingClick {
			s.networkForm.clicks = common.DoubleClickDetector[struct{}]{}
			s.networkForm.pendingClick = messages.CoreAcceleratorClickTimeoutMsg{}
			return s.probeAccelerator(msg.Index)
		}
		return s, nil
	case messages.CoreAcceleratorProbeMsg:
		if s.form == "network" && s.networkForm.generation == msg.Generation {
			s.networkForm.probes[msg.Index] = acceleratorProbe{latency: msg.Latency, failed: msg.Err != nil}
		}
		return s, nil
	case messages.OpenCoreDoctorMsg:
		if msg.Remote || msg.Endpoint.ExternalController != "" {
			return s.openDoctorFor(msg.Config, msg.Endpoint, msg.Remote)
		}
		return s.openDoctor()
	case messages.CoreDoctorResultMsg:
		if s.doctor.open && s.doctor.generation == msg.Generation {
			s.doctor.report, s.doctor.running = msg.Report, false
			if s.doctor.cancel != nil {
				s.doctor.cancel()
				s.doctor.cancel = nil
			}
		}
		return s, nil
	case messages.CoreDoctorCopiedMsg:
		if s.doctor.open && s.doctor.generation == msg.Generation {
			s.doctor.copyMessage = "doctor.copy_failed"
			if msg.Success {
				s.doctor.copyMessage = "doctor.copied"
			}
		}
		return s, nil
	case messages.PageResizeMsg:
		s.viewWidth, s.viewHeight = msg.Width, msg.Height
		return s, nil
	case messages.MihomoConfigMsg:
		s.editor = s.editor.ApplyMihomoConfig(&msg)
		return s, nil
	case messages.MihomoOverridesMsg:
		s.editor = s.editor.ApplyMihomoOverrides(&msg)
		return s, nil
	case messages.MihomoOverridesSavedMsg:
		s.editor = s.editor.CompleteMihomoOverridesSave(&msg)
		return s, nil
	case messages.CoreTargetChangedMsg:
		if msg.Reset || msg.Invalidate {
			s.doctor.close()
			s.editor = s.editor.ClearActionStates()
			s.externalSystemStatus = ""
			s.sysStatusGeneration++
		}
		return s, nil
	case messages.CoreActionDoneMsg, messages.CoreActionErrorMsg:
		s.editor = s.editor.ClearActionStates()
		return s, nil
	case messages.SysStatusResultMsg:
		s.sysStatusPending = false
		if msg.Generation == s.sysStatusGeneration {
			s.externalSystemStatus = preferences.SystemStatusText(msg)
		}
		return s, nil
	case messages.CoreConnectionMsg:
		s.connected = msg.Err == nil
		s.externalVersion = msg.Version
		s.connectionChecked = true
		return s, nil
	case messages.CoreStatusMsg:
		if s.Status.ServiceUnit != msg.Status.ServiceUnit {
			s.serviceSelection = serviceStatusSelection{}
		}
		s.Status = msg.Status
		if s.tab == 4 && s.pendingServiceFocus && s.hasServiceCard() {
			s.serviceFocus = true
			s.pendingServiceFocus = false
			s.serviceActionIdx = 0
		}
		s = s.clampServiceSelection()
		if !s.Editing {
			s.selected = min(s.selected, s.selectionCount()-1)
		}
		if msg.Err != nil {
			s.Err = msg.Err
		}
		return s, nil
	case messages.CoreServiceLogMsg:
		if msg.Unit == "external:mihomo.service" {
			if msg.Err != nil && strings.TrimSpace(msg.Output) == "" {
				s.externalLogs = msg.Err.Error()
			} else {
				s.externalLogs = cleanServiceStatus(msg.Output)
			}
			return s, nil
		}
		msg.Output = cleanServiceStatus(msg.Output)
		if msg.Unit != s.serviceLog.Unit || msg.Output != s.serviceLog.Output {
			s.serviceSelection = serviceStatusSelection{}
		}
		s.serviceLog = msg
		return s, nil
	case messages.CoreGeoDataMsg:
		s.geoFiles, s.geoErr = msg.Files, msg.Err
		if s.tab == 3 && !s.Editing {
			s.selected = max(0, min(s.selected, s.selectionCount()-1))
		}
		return s, nil
	case messages.CoreProgressTickMsg:
		task := &s.coreTask
		if s.geoTask.Busy && msg.ID == s.geoTask.generation {
			task = &s.geoTask
		}
		if !task.Busy || msg.ID != task.generation {
			return s, nil
		}
		select {
		case task.Progress = <-task.updates:
		default:
		}
		return s, task.poll()
	case messages.CoreReleasePageMsg:
		return s.completeReleasePage(msg)
	case messages.CoreOperationMsg:
		if !s.AcceptsOperation(msg.ID) {
			return s, nil
		}
		if s.geoTask.Busy && msg.ID == s.geoTask.generation {
			s.geoTask = coreTask{}
			return s, s.refreshGeoData()
		}
		s.Busy = false
		s.cancel = nil
		s.Err = msg.Err
		if msg.Action == "download-route" && msg.Err == nil {
			s.downloadRoute = msg.DownloadRoute
		}
		if msg.Action == "shell-proxy" && msg.Err == nil {
			s.shellPath = msg.ShellPath
			if cfg, err := service.Load(); err == nil && cfg != nil {
				s.Status.ShellProxy = cfg.ShellProxy
			}
		}
		if (msg.Action == "system-proxy" || msg.Action == "tun" || msg.Action == "tun-offline") && msg.Err == nil {
			if cfg, err := service.Load(); err == nil && cfg != nil {
				s.Status.SystemProxy = cfg.Core.SystemProxy
				s.Status.TUN = cfg.Core.TUN
			}
		}
		if msg.Release != nil {
			if msg.Action == "release" || msg.Action == "check" {
				s = s.applyReleaseLookup(*msg.Release)
			} else {
				s.Release = *msg.Release
			}
		}
		return s, s.Refresh()
	case messages.PageMouseDragMsg:
		return s.dragServiceStatus(msg)
	case messages.PageMouseClickMsg:
		s.serviceSelection = serviceStatusSelection{}
		if s.doctor.open {
			return s.clickDoctor(msg)
		}
		if s.Editing {
			return s.clickForm(msg)
		}
		if s.cancelDownloadAt(msg.X, msg.Y, msg.Width, msg.Height) {
			s.activeDownload().cancel()
			return s, nil
		}
		contentHeight := max(1, msg.Height-footerHeight)
		if msg.X < 0 || msg.X >= msg.Width || msg.Y < 0 || msg.Y >= contentHeight {
			return s, nil
		}
		page := s.layout(msg.Width, contentHeight)
		y := msg.Y
		if y >= page.pinnedRows {
			y += s.viewportOffset(page, contentHeight)
		}
		for _, hit := range page.tabs {
			if msg.X >= hit.x && msg.X < hit.x+hit.width && y == hit.y {
				return s.openTab(hit.index)
			}
		}
		if s.isDownloadsPage() {
			for _, hit := range page.actions {
				if msg.X >= hit.x && msg.X < hit.x+hit.width && y >= hit.y && y < hit.y+hit.height {
					if s.tab != 3 {
						s = s.selectTab(3)
					}
					s.selected, s.followSelection = hit.index, true
					return s.choose("geo-update")
				}
			}
			return s.clickReleasePage(page, msg.X, y, time.Now())
		}
		if s.tab == 4 {
			for _, control := range page.controls {
				hit := control.actionHit
				if hit.height > 0 && msg.X >= hit.x && msg.X < hit.x+hit.width && y >= hit.y && y < hit.y+hit.height {
					if action, ok := strings.CutPrefix(control.action, "service:"); ok {
						s.editor = s.editor.CancelEdit()
						s.serviceFocus = true
						s.pendingServiceFocus = false
						s.serviceActionIdx = hit.index
						s = s.clampServiceSelection()
						return s.runServiceCardAction(action)
					}
				}
			}
			if s.hasServiceCard() && y >= page.systemdY {
				viewport := page.serviceStatus
				if !s.editor.IsEditing() {
					if start, end, ok := viewport.CellAt(msg.X-2, y-viewport.top); ok && start < end {
						s.serviceSelection = serviceStatusSelection{
							text: viewport.Text, anchor: [2]int{start, end}, dragging: true,
						}
					}
				}
				s.editor = s.editor.CancelEdit()
				s.serviceFocus = true
				s.pendingServiceFocus = false
				s = s.clampServiceSelection()
				return s, nil
			}
			s.serviceFocus = false
			s.pendingServiceFocus = false
			msg.Y = y
			return s.updateEditorMouse(msg, page.editorY)
		}
		for _, hit := range page.actions {
			if msg.X < hit.x || msg.X >= hit.x+hit.width || y < hit.y || y >= hit.y+hit.height {
				continue
			}
			// 固定当前视口，避免预选后菜单移位，第二次点击落到其他项。
			s.scroll, s.followSelection = s.viewportOffset(page, contentHeight), false
			s.selected = hit.index
			action := s.actions()[hit.index].action
			target := -1 // 菜单行、关闭和开启分别判定双击。
			for _, control := range page.controls {
				if control.action == "switch:"+action && msg.X >= control.x && msg.X < control.x+control.width && y == control.y {
					target = control.index
					break
				}
			}
			if !s.menuClicks.IsDoubleClick(action, target, time.Now()) {
				return s, nil
			}
			s.menuClicks = common.DoubleClickDetector[string]{}
			if target >= 0 {
				return s.setSwitchAction(action, target == 1)
			}
			return s.choose(action)
		}
		s.menuClicks = common.DoubleClickDetector[string]{}
	case messages.PageMouseScrollMsg:
		if s.doctor.open {
			delta := 1
			if msg.Up {
				delta = -1
			}
			return s.scrollDoctor(delta), nil
		}
		s.menuClicks = common.DoubleClickDetector[string]{}
		if s.Editing {
			return s.scrollForm(msg)
		}
		if s.isAdvancedPage() {
			height := max(1, msg.Height-footerHeight)
			page := s.layout(msg.Width, height)
			if msg.X < 0 || msg.X >= msg.Width || msg.Y < page.pinnedRows || msg.Y >= height {
				return s, nil
			}
			delta := 1
			if msg.Up {
				delta = -1
			}
			offset := s.viewportOffset(page, height)
			limit := max(0, lipgloss.Height(page.content)-height)
			if scroll := min(max(0, offset+delta), limit); scroll != offset {
				s.scroll, s.followSelection = scroll, false
			}
			return s, nil
		}
		if s.isDownloadsPage() {
			height := max(1, msg.Height-footerHeight)
			page := s.layout(msg.Width, height)
			if msg.X < 0 || msg.X >= msg.Width || msg.Y < page.pinnedRows || msg.Y >= height {
				return s, nil
			}
			y := msg.Y + s.viewportOffset(page, height)
			geo := page.geoBounds
			if msg.X >= geo.x && y >= geo.y && y < geo.y+geo.height {
				if s.tab != 3 {
					s = s.selectTab(3)
				}
			} else if s.tab == 3 && (y < geo.y || msg.X < geo.x) {
				s = s.selectTab(1)
			}
			if s.tab == 1 {
				return s.scrollReleasePage(msg)
			}
		}
		if s.tab == 4 {
			height := max(1, msg.Height-footerHeight)
			page := s.layout(msg.Width, height)
			overflow := max(0, lipgloss.Height(page.content)-height)
			y := msg.Y + s.viewportOffset(page, height)
			delta := 1
			if msg.Up {
				delta = -1
			}
			if !s.editor.IsEditing() && s.Status.ServiceUnit != "" && (y >= page.systemdY || overflow > 0) {
				if !msg.Up && s.scroll < overflow {
					s.scroll = min(overflow, s.scroll+1)
					return s, nil
				}
				current := max(0, min(s.serviceScroll, page.serviceStatus.MaxScroll))
				if msg.Up && current == 0 && s.scroll > 0 {
					s.scroll = max(0, s.scroll-1)
					return s, nil
				}
				s.serviceScroll = max(0, min(current+delta, page.serviceStatus.MaxScroll))
				return s, nil
			}
			if overflow <= 0 {
				return s.updateEditorMouse(msg, page.editorY)
			}
			if !s.editor.IsEditing() {
				s.scroll = max(0, min(s.scroll+delta, overflow))
			}
			return s, nil
		}
		if msg.Up {
			s.selected = max(0, s.selected-1)
		} else {
			s.selected = min(s.selectionCount()-1, s.selected+1)
		}
		s.followSelection = true
		return s, nil
	case tea.KeyMsg:
		if s.doctor.open {
			return s.doctorKey(msg.String())
		}
		s.menuClicks = common.DoubleClickDetector[string]{}
		if msg.String() == "esc" && !s.Editing {
			if task := s.activeDownload(); task.downloading() && task.cancel != nil {
				task.cancel()
				return s, nil
			}
		}
		if s.tab == 4 && !s.Editing {
			if s.serviceFocus && !s.hasServiceCard() {
				s.serviceFocus = false
			}
			if s.serviceFocus && !s.editor.IsEditing() {
				return s.updateServiceCardKey(msg)
			}
			if !s.editor.IsEditing() && s.hasServiceCard() {
				switch msg.String() {
				case "h", "tab", "shift+tab":
					s.serviceFocus = true
					s.pendingServiceFocus = false
					s = s.clampServiceSelection()
					return s, nil
				case "down", "j":
					if s.editor.SelectedSettingIndex() == 5 {
						s.serviceFocus = true
						s.pendingServiceFocus = false
						s = s.clampServiceSelection()
						return s, nil
					}
				}
			}
			if s.editor.IsEditing() || !isCoreTabKey(msg.String()) {
				if s.busy() || s.editor.IsSaving() {
					return s, nil
				}
				if !s.editor.IsEditing() && msg.String() == "r" {
					return s, s.Refresh()
				}
				s.pendingServiceFocus = false
				var cmd tea.Cmd
				s.editor, cmd = s.editor.Update(msg)
				return s, cmd
			}
		}
		if !s.Editing && !s.busy() && (s.task != "" || s.Err != nil) && (msg.String() == "enter" || msg.String() == "esc") {
			s.task, s.Err = "", nil
			s.Progress = service.Progress{}
			return s, nil
		}
		if s.Editing {
			return s.updateForm(msg)
		}
		if s.isAdvancedPage() {
			for index, item := range s.actions() {
				if item.key == msg.String() {
					s.selected, s.followSelection = index, true
					return s.choose(item.action)
				}
			}
		}
		if s.tab == 1 {
			if next, cmd, handled := s.updateReleaseKeys(msg); handled {
				return next, cmd
			}
		}
		switch msg.String() {
		case "1", "2", "3", "4", "5":
			return s.openTab(int(msg.String()[0] - '1'))
		case "left":
			return s.stepTab(-1)
		case "right":
			return s.stepTab(1)
		case "h":
			return s.openServiceStatus()
		case "y":
			return s.choose("system-proxy")
		case "n":
			return s.choose("tun")
		case "c":
			return s.choose("recover")
		case "up", "k":
			s.selected = max(0, s.selected-1)
			s.followSelection = true
			return s, nil
		case "down", "j":
			s.selected = min(s.selectionCount()-1, s.selected+1)
			s.followSelection = true
			return s, nil
		case "esc":
			if s.cancel != nil {
				s.cancel()
			}
			return s, nil
		case "enter":
			if items := s.actions(); len(items) > 0 {
				return s.choose(items[min(s.selected, len(items)-1)].action)
			}
		case " ":
			if items := s.actions(); len(items) > 0 {
				action := items[min(s.selected, len(items)-1)].action
				if _, isSwitch := s.switchValue(action); isSwitch {
					return s.choose(action)
				}
			}
		case "t":
			return s.editForm("version")
		case "l":
			return s.editForm("import")
		case "g":
			return s.begin("upgrade")
		case "a":
			return s.begin("activate")
		case "b":
			return s.begin("rollback")
		case "z":
			return s.choose("restart")
		case "u":
			return s.editForm("external")
		case "p":
			return s.openTab(4)
		case "v":
			s = s.selectTab(1)
			return s.releaseAction("refresh")
		case "i":
			return s.begin("install")
		case "m":
			return s.choose("configure")
		case "s":
			return s.begin("start")
		case "x":
			return s.choose("stop")
		case "d":
			if s.isDownloadsPage() {
				return s.openDeleteVersion()
			}
		case "e":
			if s.isDownloadsPage() {
				return s.editForm("network")
			}
		case "f":
			if s.isDownloadsPage() {
				return s.editForm("download-route")
			}
		case "w":
			return s.choose("shell-proxy")
		}
	}
	return s, nil
}
func (s State) OperationID() uint64 { return s.generation }

func (s State) AcceptsOperation(id uint64) bool {
	return id == s.generation || s.geoTask.Busy && id == s.geoTask.generation
}

func (s State) Leave() State {
	s.doctor.close()
	if s.Editing {
		s = s.closeForm()
	}
	s.args = nil
	s.serviceSelection = serviceStatusSelection{}
	s.serviceFocus, s.pendingServiceFocus, s.serviceActionIdx = false, false, 0
	s.editor = s.editor.CancelEdit()
	return s
}

// InputCapture declares which input belongs to the current page mode.
func (s State) InputCapture() common.InputCapture {
	editing := s.tab == 4 && s.editor.IsEditing()
	return common.InputCapture{
		Active:     s.doctor.open || s.Editing || editing,
		Modal:      s.doctor.open,
		MouseWheel: s.Editing && s.form == "network" && !s.doctor.open,
		Help:       s.doctor.open || s.Editing || editing,
		Interrupt:  editing,
		Tab:        s.IsMihomoPage() && s.hasServiceCard(),
	}
}
