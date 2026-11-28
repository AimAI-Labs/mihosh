package preferences

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/theme"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/viper"
)

func init() {
	i18n.Init()
}

// setupTestConfig 辅助函数用于初始化一个带有临时文件的配置服务环境
func setupTestConfig(t *testing.T, initialCfg *config.Config) (*service.ConfigService, *config.Config) {
	t.Cleanup(func() {
		viper.Reset()
	})
	viper.Reset()

	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("USERPROFILE", tempHome)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	if initialCfg == nil {
		initialCfg = &config.Config{
			TestURL:             "http://example.com",
			Timeout:             5000,
			Language:            "auto",
			AutoRefreshInterval: 5,
		}
	}

	if err := config.Save(initialCfg); err != nil {
		t.Fatalf("setupTestConfig Save() returned error: %v", err)
	}

	configSvc := service.NewConfigService()
	cfg, err := configSvc.LoadConfig()
	if err != nil {
		t.Fatalf("setupTestConfig LoadConfig() returned error: %v", err)
	}

	return configSvc, cfg
}

func TestIsEditing(t *testing.T) {
	s := State{editMode: false}
	if s.IsEditing() {
		t.Errorf("expected IsEditing to be false")
	}

	s.editMode = true
	if !s.IsEditing() {
		t.Errorf("expected IsEditing to be true")
	}
}

func TestHandleMouseScrollForwardsToSystemStatus(t *testing.T) {
	s := State{activeTab: 1, SysStatus: NewSysStatusState()}
	s.SysStatus.Supported = true
	s.SysStatus.Viewport.Width = 40
	s.SysStatus.Viewport.Height = 2
	s.SysStatus.Viewport.SetContent(strings.Repeat("status\n", 20))
	s, _ = s.HandleMouseScroll(false, 20, 30, 18)
	if s.SysStatus.Viewport.YOffset == 0 {
		t.Fatal("wheel down did not scroll the system status viewport")
	}
	s, _ = s.HandleMouseScroll(true, 20, 30, 18)
	if s.SysStatus.Viewport.YOffset != 0 {
		t.Fatal("wheel up did not restore the system status viewport")
	}
}

func TestSettingsWheelIgnoresHiddenSystemStatus(t *testing.T) {
	s := State{activeTab: 1, SysStatus: NewSysStatusState()}
	s.SysStatus.Supported = true
	s, _ = s.Update(messages.PageMouseScrollMsg{Y: 20, Height: 30})
	if s.selectedSetting != 1 {
		t.Fatal("hidden status viewport consumed the settings wheel event")
	}
}

func TestToPageState(t *testing.T) {
	cfg := &config.Config{TestURL: "http://example.com"}
	s := State{
		selectedSetting: 2,
		editMode:        true,
		editValue:       "test",
		editCursor:      4,
	}

	pageState := s.ToPageState(cfg, nil)

	if pageState.Config != cfg {
		t.Errorf("expected Config to match")
	}
	if pageState.SelectedSetting != 2 {
		t.Errorf("expected SelectedSetting to be 2, got %d", pageState.SelectedSetting)
	}
	if pageState.EditMode != true {
		t.Errorf("expected EditMode to be true")
	}
	if pageState.EditValue != "test" {
		t.Errorf("expected EditValue to be 'test', got %q", pageState.EditValue)
	}
	if pageState.EditCursor != 4 {
		t.Errorf("expected EditCursor to be 4, got %d", pageState.EditCursor)
	}
}

func TestUpdate_NonEditMode_UpDown(t *testing.T) {
	configSvc, cfg := setupTestConfig(t, nil)
	s := State{selectedSetting: 1}

	// 测试 Up 键
	upMsg := tea.KeyMsg{Type: tea.KeyUp}
	s.Config = cfg
	s.configSvc = configSvc
	next, _ := s.Update(upMsg)
	if next.selectedSetting != 0 {
		t.Errorf("expected Up key to change selectedSetting to 0, got %d", next.selectedSetting)
	}

	// 已经在 0，继续按 Up 不应越界
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(upMsg)
	if next.selectedSetting != 0 {
		t.Errorf("expected selectedSetting to remain 0, got %d", next.selectedSetting)
	}

	// 测试 Down 键
	downMsg := tea.KeyMsg{Type: tea.KeyDown}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(downMsg)
	if next.selectedSetting != 1 {
		t.Errorf("expected Down key to change selectedSetting to 1, got %d", next.selectedSetting)
	}

	// Act: 向下移动直到尽头
	for i := 0; i < len(MihoshSettingKeys)+5; i++ {
		next.Config = cfg
		next.configSvc = configSvc
		next, _ = next.Update(downMsg)
	}
	if next.selectedSetting != len(MihoshSettingKeys)-1 {
		t.Errorf("expected selectedSetting to cap at %d, got %d", len(MihoshSettingKeys)-1, next.selectedSetting)
	}
}

func TestUpdate_NonEditMode_Enter(t *testing.T) {
	configSvc, cfg := setupTestConfig(t, nil)
	// 选中 "timeout" (index 1, value is 5000)
	s := State{selectedSetting: 1}

	enterMsg := tea.KeyMsg{Type: tea.KeyEnter}
	s.Config = cfg
	s.configSvc = configSvc
	next, _ := s.Update(enterMsg)

	if !next.editMode {
		t.Errorf("expected editMode to be true")
	}
	if next.editValue != "5000" {
		t.Errorf("expected editValue to be '5000', got %q", next.editValue)
	}
	if next.editCursor != 4 {
		t.Errorf("expected editCursor to be 4, got %d", next.editCursor)
	}
}

func TestUpdate_LanguageEditMode(t *testing.T) {
	configSvc, cfg := setupTestConfig(t, nil)
	// 语言对应的 index
	langIdx := LanguageSettingIndex()
	if langIdx == -1 {
		t.Fatalf("LanguageSettingIndex not found")
	}

	s := State{
		selectedSetting: langIdx,
		editMode:        true,
		editValue:       "auto",
	}

	// 1. 测试 right 键循环切换：auto -> zh-CN -> en-US -> auto
	rightMsg := tea.KeyMsg{Type: tea.KeyRight}
	s.Config = cfg
	s.configSvc = configSvc
	next, _ := s.Update(rightMsg)
	if next.editValue != "zh-CN" {
		t.Errorf("expected next language zh-CN, got %q", next.editValue)
	}

	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(rightMsg)
	if next.editValue != "en-US" {
		t.Errorf("expected next language en-US, got %q", next.editValue)
	}

	// 测试 tab 键循环切换
	tabMsg := tea.KeyMsg{Type: tea.KeyTab}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(tabMsg)
	if next.editValue != "auto" {
		t.Errorf("expected next language auto, got %q", next.editValue)
	}

	// 2. 测试 left 键循环切换
	leftMsg := tea.KeyMsg{Type: tea.KeyLeft}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(leftMsg)
	if next.editValue != "en-US" {
		t.Errorf("expected prev language en-US, got %q", next.editValue)
	}

	// 3. 测试 Escape 键退出编辑且不保存
	escMsg := tea.KeyMsg{Type: tea.KeyEsc}
	next.Config = cfg
	next.configSvc = configSvc
	nextEsc, _ := next.Update(escMsg)
	if nextEsc.editMode {
		t.Errorf("expected editMode to be false after Esc")
	}
	if nextEsc.editValue != "" {
		t.Errorf("expected editValue to be cleared")
	}

	// 4. 测试 Enter 键保存语言
	enterMsg := tea.KeyMsg{Type: tea.KeyEnter}
	next.Config = cfg
	next.configSvc = configSvc
	nextEnter, _ := next.Update(enterMsg)
	if nextEnter.editMode {
		t.Errorf("expected editMode to be false after Enter")
	}
	if nextEnter.Config.Language != "en-US" {
		t.Errorf("expected saved language to be en-US, got %q", nextEnter.Config.Language)
	}

	// 5. 测试 Enter 保存非法语言（但键盘切换的值都是合法的，我们可以手动赋个非法值来测试报错分支）
	sInvalid := State{
		selectedSetting: langIdx,
		editMode:        true,
		editValue:       "invalid-lang",
	}
	sInvalid.Config = cfg
	sInvalid.configSvc = configSvc
	_, cmd := sInvalid.Update(enterMsg)
	assertNotice(t, cmd, messages.NoticeError)
}

func TestUpdate_NormalEditMode_CursorAndInput(t *testing.T) {
	configSvc, cfg := setupTestConfig(t, nil)
	s := State{
		selectedSetting: 0, // test-url (index 0)
		editMode:        true,
		editValue:       "http://example.com",
		editCursor:      18,
	}

	// 1. 测试 left 键移动光标
	leftMsg := tea.KeyMsg{Type: tea.KeyLeft}
	s.Config = cfg
	s.configSvc = configSvc
	next, _ := s.Update(leftMsg)
	if next.editCursor != 17 {
		t.Errorf("expected editCursor=17, got %d", next.editCursor)
	}

	// 2. 测试 Home 键
	homeMsg := tea.KeyMsg{Type: tea.KeyHome}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(homeMsg)
	if next.editCursor != 0 {
		t.Errorf("expected editCursor=0 after Home, got %d", next.editCursor)
	}

	// 已经到最左侧，按 left 应依然为 0
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(leftMsg)
	if next.editCursor != 0 {
		t.Errorf("expected editCursor to stay at 0, got %d", next.editCursor)
	}

	// 3. 测试 right 键
	rightMsg := tea.KeyMsg{Type: tea.KeyRight}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(rightMsg)
	if next.editCursor != 1 {
		t.Errorf("expected editCursor=1 after Right, got %d", next.editCursor)
	}

	// 4. 测试 End 键
	endMsg := tea.KeyMsg{Type: tea.KeyEnd}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(endMsg)
	if next.editCursor != len(next.editValue) {
		t.Errorf("expected editCursor at end, got %d", next.editCursor)
	}

	// 已经到最右侧，按 right 不应越界
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(rightMsg)
	if next.editCursor != len(next.editValue) {
		t.Errorf("expected editCursor not to exceed length, got %d", next.editCursor)
	}

	// 5. 测试输入普通字符
	// 往末尾追加字符 "s"
	sChar := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(sChar)
	if next.editValue != "http://example.coms" {
		t.Errorf("expected value to be updated, got %q", next.editValue)
	}
	if next.editCursor != 19 {
		t.Errorf("expected editCursor to increment to 19, got %d", next.editCursor)
	}

	// 在中间插入字符（如第 5 位插入 "x"）
	next.editCursor = 5
	xChar := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(xChar)
	if next.editValue != "http:x//example.coms" {
		t.Errorf("expected insertion, got %q", next.editValue)
	}
	if next.editCursor != 6 {
		t.Errorf("expected editCursor to increment to 6, got %d", next.editCursor)
	}

	// 6. 测试 Backspace 键
	// 删除刚才插入的 "x" (此时光标在第6位，删除第5位的字符)
	backspaceMsg := tea.KeyMsg{Type: tea.KeyBackspace}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(backspaceMsg)
	if next.editValue != "http://example.coms" {
		t.Errorf("expected character to be deleted, got %q", next.editValue)
	}
	if next.editCursor != 5 {
		t.Errorf("expected editCursor to decrement to 5, got %d", next.editCursor)
	}

	// 光标在 0 时按 Backspace 不应做任何事
	next.editCursor = 0
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(backspaceMsg)
	if next.editValue != "http://example.coms" {
		t.Errorf("expected no deletion, got %q", next.editValue)
	}

	// 7. 测试 Delete 键
	// 删除光标处的字符（光标在0，删除第一个 'h'）
	deleteMsg := tea.KeyMsg{Type: tea.KeyDelete}
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(deleteMsg)
	if next.editValue != "ttp://example.coms" {
		t.Errorf("expected first char deleted, got %q", next.editValue)
	}
	if next.editCursor != 0 {
		t.Errorf("expected cursor to stay at 0, got %d", next.editCursor)
	}

	// 光标在末尾时按 Delete 不应做任何事
	next.editCursor = len(next.editValue)
	next.Config = cfg
	next.configSvc = configSvc
	next, _ = next.Update(deleteMsg)
	if next.editValue != "ttp://example.coms" {
		t.Errorf("expected no deletion when cursor at end, got %q", next.editValue)
	}
}

func TestUpdate_NormalEditMode_Escape(t *testing.T) {
	configSvc, cfg := setupTestConfig(t, nil)
	s := State{
		selectedSetting: 0,
		editMode:        true,
		editValue:       "http://changed.com",
		editCursor:      18,
	}

	escMsg := tea.KeyMsg{Type: tea.KeyEsc}
	s.Config = cfg
	s.configSvc = configSvc
	next, _ := s.Update(escMsg)

	if next.editMode {
		t.Errorf("expected editMode to be false")
	}
	if next.editValue != "" {
		t.Errorf("expected editValue to be cleared")
	}
	if next.editCursor != 0 {
		t.Errorf("expected editCursor to be reset to 0")
	}
}

func TestUpdate_NormalEditMode_Enter_Success(t *testing.T) {
	configSvc, cfg := setupTestConfig(t, nil)
	s := State{
		selectedSetting: 1, // timeout (index 1)
		editMode:        true,
		editValue:       "9999",
		editCursor:      4,
	}

	enterMsg := tea.KeyMsg{Type: tea.KeyEnter}
	s.Config = cfg
	s.configSvc = configSvc
	next, cmd := s.Update(enterMsg)

	if next.editMode {
		t.Errorf("expected editMode to be false after save")
	}
	if next.editValue != "" {
		t.Errorf("expected editValue to be cleared")
	}
	if next.editCursor != 0 {
		t.Errorf("expected editCursor to be reset")
	}
	if next.Config.Timeout != 9999 {
		t.Errorf("expected saved timeout to be 9999, got %d", next.Config.Timeout)
	}

	assertNotice(t, cmd, messages.NoticeSuccess)
}

func TestUpdate_NormalEditMode_Enter_Fail(t *testing.T) {
	configSvc, cfg := setupTestConfig(t, nil)
	s := State{
		selectedSetting: 3, // timeout
		editMode:        true,
		editValue:       "not-a-number",
		editCursor:      12,
	}

	enterMsg := tea.KeyMsg{Type: tea.KeyEnter}
	s.Config = cfg
	s.configSvc = configSvc
	next, cmd := s.Update(enterMsg)

	// 应仍保留在编辑模式
	if !next.editMode {
		t.Errorf("expected editMode to remain true on save failure")
	}
	if next.editValue != "not-a-number" {
		t.Errorf("expected editValue to be retained")
	}
	if next.editCursor != 12 {
		t.Errorf("expected editCursor to be retained")
	}

	assertNotice(t, cmd, messages.NoticeError)
}

func assertNotice(t *testing.T, cmd tea.Cmd, level messages.NoticeLevel) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a notification command")
	}
	if msg, ok := cmd().(messages.NoticeMsg); !ok || msg.Level != level || msg.Text == "" {
		t.Fatalf("expected notification of level %v, got %+v", level, msg)
	}
}

func TestHandleMouseScroll(t *testing.T) {
	s := State{selectedSetting: 2}

	// 向上滚动
	next, _ := s.HandleMouseScroll(true, -1, 100, 20)
	if next.selectedSetting != 1 {
		t.Errorf("expected selectedSetting to decrease to 1, got %d", next.selectedSetting)
	}

	// 向上滚动至 0，不应再减少
	next, _ = next.HandleMouseScroll(true, -1, 100, 20)
	next, _ = next.HandleMouseScroll(true, -1, 100, 20)
	if next.selectedSetting != 0 {
		t.Errorf("expected selectedSetting to stop at 0, got %d", next.selectedSetting)
	}

	// 向下滚动
	next, _ = next.HandleMouseScroll(false, -1, 100, 20)
	if next.selectedSetting != 1 {
		t.Errorf("expected selectedSetting to increase to 1, got %d", next.selectedSetting)
	}

	// Act: 向下滚动直到尽头
	for i := 0; i < len(MihoshSettingKeys)+5; i++ {
		next, _ = next.HandleMouseScroll(false, -1, 100, 20)
	}
	if next.selectedSetting != len(MihoshSettingKeys)-1 {
		t.Errorf("expected selectedSetting to cap at %d, got %d", len(MihoshSettingKeys)-1, next.selectedSetting)
	}
}

func TestHandleMouseScroll_DisabledInEditMode(t *testing.T) {
	s := State{selectedSetting: 2, editMode: true}

	// 编辑模式下滚动不应改变选中项
	next, _ := s.HandleMouseScroll(true, -1, 100, 20)
	if next.selectedSetting != 2 {
		t.Errorf("expected selectedSetting to remain 2 in edit mode, got %d", next.selectedSetting)
	}
	next, _ = s.HandleMouseScroll(false, -1, 100, 20)
	if next.selectedSetting != 2 {
		t.Errorf("expected selectedSetting to remain 2 in edit mode, got %d", next.selectedSetting)
	}
}

func TestLanguageHelpers(t *testing.T) {
	// 1. nextLanguage
	if nextLanguage("auto") != "zh-CN" {
		t.Errorf("expected next auto -> zh-CN")
	}
	if nextLanguage("zh-CN") != "en-US" {
		t.Errorf("expected next zh-CN -> en-US")
	}
	if nextLanguage("en-US") != "auto" {
		t.Errorf("expected next en-US -> auto")
	}
	if nextLanguage("invalid") != "auto" {
		t.Errorf("expected next invalid -> auto")
	}

	// 2. prevLanguage
	if prevLanguage("auto") != "en-US" {
		t.Errorf("expected prev auto -> en-US")
	}
	if prevLanguage("en-US") != "zh-CN" {
		t.Errorf("expected prev en-US -> zh-CN")
	}
	if prevLanguage("zh-CN") != "auto" {
		t.Errorf("expected prev zh-CN -> auto")
	}
	if prevLanguage("invalid") != "auto" {
		t.Errorf("expected prev invalid -> auto")
	}

	// 3. LanguageSettingIndex
	idx := LanguageSettingIndex()
	if idx != 2 {
		t.Errorf("expected LanguageSettingIndex to be 2, got %d", idx)
	}

	// 4. resolveLanguageMouseTarget
	// 根据 state.go 中实现：
	// valueStartX = settingsContainerLeft (2) + settingsRowPaddingLeft (1) + settingsLabelWidth (24) = 27
	// modes: "auto", "zh-CN", "en-US"
	// 每个 tab 宽度包含内容两侧空格和 lipgloss 横向 padding。

	lang, ok := resolveLanguageMouseTarget(29) // 27..34
	if !ok || lang != "auto" {
		t.Errorf("expected auto, got %q (ok=%v)", lang, ok)
	}

	lang, ok = resolveLanguageMouseTarget(38) // 36..44
	if !ok || lang != "zh-CN" {
		t.Errorf("expected zh-CN, got %q (ok=%v)", lang, ok)
	}

	lang, ok = resolveLanguageMouseTarget(48) // 46..54
	if !ok || lang != "en-US" {
		t.Errorf("expected en-US, got %q (ok=%v)", lang, ok)
	}

	// 越界情况
	_, ok = resolveLanguageMouseTarget(-1)
	if ok {
		t.Errorf("expected ok=false for negative coordinate")
	}

	_, ok = resolveLanguageMouseTarget(100)
	if ok {
		t.Errorf("expected ok=false for too large coordinate")
	}
}

func TestThemeSettingIndex(t *testing.T) {
	if ThemeSettingIndex() != 4 {
		t.Fatalf("expected 4, got %d", ThemeSettingIndex())
	}
}

func TestThemeTabSwitchNext(t *testing.T) {
	names := theme.Names()
	if nextTheme(names[0]) != names[1] {
		t.Errorf("expected %q, got %q", names[1], nextTheme(names[0]))
	}
	if nextTheme(names[len(names)-1]) != names[0] {
		t.Errorf("expected %q (wrap), got %q", names[0], nextTheme(names[len(names)-1]))
	}
}

func TestThemeTabSwitchPrev(t *testing.T) {
	names := theme.Names()
	if prevTheme(names[1]) != names[0] {
		t.Errorf("expected %q, got %q", names[0], prevTheme(names[1]))
	}
	if prevTheme(names[0]) != names[len(names)-1] {
		t.Errorf("expected %q (wrap), got %q", names[len(names)-1], prevTheme(names[0]))
	}
}

func TestThemeSwitchHotSwap(t *testing.T) {
	defer theme.SetTheme("tokyo-night")
	configSvc, cfg := setupTestConfig(t, nil)

	s := State{
		editMode:        true,
		selectedSetting: ThemeSettingIndex(),
		editValue:       "catppuccin",
	}

	// Enter 保存并热切换
	s.Config = cfg
	s.configSvc = configSvc
	next, _ := s.Update(
		tea.KeyMsg{Type: tea.KeyEnter},
	)

	if next.editMode {
		t.Error("expected editMode=false after Enter")
	}
	if theme.CurrentName() != "catppuccin" {
		t.Fatalf("expected theme catppuccin, got %q", theme.CurrentName())
	}
	if next.Config.Theme != "catppuccin" {
		t.Fatalf("expected cfg.Theme=catppuccin, got %q", next.Config.Theme)
	}
}

func TestBorderStyleSwitchUpdatesFrameAndPersists(t *testing.T) {
	theme.SetBorderStyle("rounded")
	t.Cleanup(func() { theme.SetBorderStyle("rounded") })
	configSvc, cfg := setupTestConfig(t, nil)
	s := State{Config: cfg, configSvc: configSvc, selectedSetting: len(MihoshSettingKeys) - 1}
	for _, expected := range []struct{ style, corner string }{{"square", "┌"}, {"rounded", "╭"}} {
		s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})
		stored, err := configSvc.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if stored.BorderStyle != expected.style || theme.Frame().TopLeft != expected.corner {
			t.Fatalf("expected %s borders, saved %q and drew %q", expected.style, stored.BorderStyle, theme.Frame().TopLeft)
		}
	}
}

func TestEditorsKeepTheirScope(t *testing.T) {
	svc, cfg := setupTestConfig(t, nil)
	for _, editor := range []State{NewState(svc, nil), NewMihomoState(svc, nil)} {
		editor.Config = cfg
		mode := editor.activeTab
		for _, msg := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("h")}, {Type: tea.KeyRunes, Runes: []rune("l")}, {Type: tea.KeyTab}} {
			next, _ := editor.Update(msg)
			if next.activeTab != mode {
				t.Fatal("editor changed preference scope")
			}
		}
		next, _ := editor.HandleMouseLeft(20, settingsTabBarContentY, 100, 30)
		if next.activeTab != mode {
			t.Fatal("header click changed preference scope")
		}
	}
}

// TestApplyMihomoConfig 验证 Mihomo 配置加载（成功/降级/失败）状态。
func TestApplyMihomoConfig(t *testing.T) {
	s := State{activeTab: 1}

	// 成功加载（API 正常）
	cfg := &model.MihomoConfig{ExternalController: "127.0.0.1:9090", MixedPort: 7890}
	next := s.ApplyMihomoConfig(&messages.MihomoConfigMsg{Config: cfg})
	if !next.mihomoLoaded {
		t.Fatalf("expected mihomoLoaded=true after successful load")
	}
	if next.mihomoLoadErr != nil {
		t.Fatalf("expected no error, got %v", next.mihomoLoadErr)
	}
	if next.mihomoConfig != cfg {
		t.Fatalf("expected mihomoConfig to be set")
	}
	if next.mihomoFromFile {
		t.Fatalf("expected mihomoFromFile=false for API success")
	}

	// 降级加载（API 不可达，从 YAML 读取）
	fallbackCfg := &model.MihomoConfig{ExternalController: "127.0.0.1:9099", MixedPort: 7890}
	next = s.ApplyMihomoConfig(&messages.MihomoConfigMsg{
		Config:   fallbackCfg,
		Err:      fmt.Errorf("connection refused"),
		FromFile: true,
	})
	if !next.mihomoLoaded {
		t.Fatalf("expected mihomoLoaded=true in degraded mode")
	}
	if next.mihomoConfig != fallbackCfg {
		t.Fatalf("expected mihomoConfig to be set from YAML fallback")
	}
	if next.mihomoLoadErr == nil {
		t.Fatalf("expected mihomoLoadErr to record API error in degraded mode")
	}
	if !next.mihomoFromFile {
		t.Fatalf("expected mihomoFromFile=true in degraded mode")
	}

	// 完全失败（Config 也为 nil）
	next = s.ApplyMihomoConfig(&messages.MihomoConfigMsg{Err: fmt.Errorf("boom")})
	if !next.mihomoLoaded {
		t.Fatalf("expected mihomoLoaded=true even on error")
	}
	if next.mihomoLoadErr == nil {
		t.Fatalf("expected error to be recorded")
	}
	if next.mihomoConfig != nil {
		t.Fatalf("expected mihomoConfig=nil on complete failure")
	}
}
