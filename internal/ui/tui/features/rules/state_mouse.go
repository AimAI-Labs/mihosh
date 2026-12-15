package rules

import (
	"time"

	"github.com/AimAI-Labs/mihosh/internal/domain/model"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/components/common"
	tea "github.com/charmbracelet/bubbletea"
)

// HandleMouseScroll 鼠标滚轮处理
func (s State) HandleMouseScroll(up bool) State {
	if s.showDeleteConfirm || s.ruleFilterMode || s.matchModal.open {
		return s
	}
	if s.addForm.typePickerOpen {
		if up {
			return s.moveTypePicker(-1)
		}
		return s.moveTypePicker(1)
	}
	// 如果显示添加表单或编辑表单，滚动切换字段焦点
	if s.showAddForm || s.showEditForm {
		// 如果策略选择器打开，则滚动策略选择器的列表
		if s.addForm.isProxyPickerOpen() {
			form := s.addForm
			if up {
				form.movePickerCursor(-1)
			} else {
				form.movePickerCursor(1)
			}
			s.addForm = form
			return s
		}
		// 否则滚动表单字段
		form := s.addForm
		if up {
			form.cycleField(-1)
		} else {
			form.cycleField(1)
		}
		s.addForm = form
		return s
	}
	// 否则滚动规则列表
	count := len(s.filteredRuleIndices)
	if up {
		if s.selectedRule > 0 {
			s.selectedRule--
			if s.selectedRule < s.ruleScrollTop {
				s.ruleScrollTop = s.selectedRule
			}
		}
	} else {
		if s.selectedRule < count-1 {
			s.selectedRule++
		}
	}
	return s
}

// HandleMouseLeft 处理规则页面鼠标左键事件。
// 弹窗打开时：点击弹窗外则确认并关闭；点击列表项则移动光标，双击切换选中。
func (s State) HandleMouseLeft(pageX, pageY, pageWidth, pageHeight int) (State, tea.Cmd) {
	if s.matchModal.open {
		return s.clickRuleMatchModal(pageX, pageY, pageWidth, pageHeight)
	}
	if s.addForm.typePickerOpen {
		picker, choices := typePickerDialog(s.ToPageState(pageWidth, pageHeight))
		left, top, right, bottom := picker.Bounds()
		if pageX < left || pageX >= right || pageY < top || pageY >= bottom {
			s.addForm.typePickerOpen = false
		} else if index := pageY - top - 2; index >= 0 && index < len(choices) {
			s.addForm.chooseType(choices[index].name)
		}
		return s, nil
	}
	// 添加规则弹窗打开时
	if s.showAddForm {
		// 策略选择二级弹窗优先处理
		if s.addForm.isProxyPickerOpen() {
			pageState := s.ToPageState(pageWidth, pageHeight)
			pLeft, pTop, pRight, pBottom := ResolveProxyPickerBounds(pageState, pageWidth, pageHeight)
			if pageX < pLeft || pageX >= pRight || pageY < pTop || pageY >= pBottom {
				// 点击 picker 外：关闭 picker，保留已选
				form := s.addForm
				form.pickerClose()
				s.addForm = form
				return s, nil
			}
			// 点击在 picker 内：尝试映射到列表项
			idx, scroll := resolveProxyPickerListItemAt(pageState, pageX, pageY, pageWidth, pageHeight)
			if idx < 0 {
				return s, nil
			}
			form := s.addForm
			now := time.Now()
			isDouble := s.proxyPickerDC.IsDoubleClick(struct{}{}, idx, now)
			form.pickerCursor, form.pickerScrollTop = idx, scroll
			if isDouble {
				filtered := form.pickerFiltered()
				if idx < len(filtered) {
					form.pickerChoose(filtered[idx])
				}
			}
			s.addForm = form
			return s, nil
		}

		// 检查是否点击了表单字段
		pageState := s.ToPageState(pageWidth, pageHeight)
		fieldIdx := ResolveFormFieldAt(pageState, pageX, pageY, pageWidth, pageHeight)
		if fieldIdx >= 0 {
			// 点击了表单字段，切换焦点
			form := s.addForm
			// 检查字段是否应该可见
			shouldFocus := true
			if fieldIdx == addFieldNoResolve && !form.isIPType() {
				shouldFocus = false
			}
			if fieldIdx == addFieldPayload && form.isMatchType() {
				shouldFocus = false
			}
			if shouldFocus {
				form.fieldCursor = fieldIdx
				form.focusCurrent()
				s.addForm = form
			}
			return s, nil
		}

		// 点击在弹窗外：取消关闭
		pageState = PageState{
			ShowAddForm: s.showAddForm,
			AddForm:     s.addForm,
			Width:       pageWidth,
			Height:      pageHeight,
		}
		left, top, right, bottom := ResolveAddFormBounds(pageState, pageWidth, pageHeight)
		if pageX < left || pageX >= right || pageY < top || pageY >= bottom {
			s.showAddForm = false
			s.addForm = newAddForm(s.configPath)
		}
		return s, nil
	}

	// 删除确认弹窗打开时：点击弹窗外取消（破坏性操作的安全默认）
	if s.showDeleteConfirm {
		pageState := PageState{
			ShowDeleteConfirm: s.showDeleteConfirm,
			DeleteTarget:      s.deleteTarget,
			DeleteTargetIndex: s.deleteTargetIndex,
			Width:             pageWidth,
			Height:            pageHeight,
		}
		left, top, right, bottom := ResolveDeleteConfirmBounds(pageState, pageWidth, pageHeight)
		if pageX < left || pageX >= right || pageY < top || pageY >= bottom {
			s.showDeleteConfirm = false
			s.deleteTarget = model.Rule{}
			s.deleteTargetIndex = 0
		}
		return s, nil
	}

	// 编辑规则弹窗打开时
	if s.showEditForm {
		// 策略选择二级弹窗优先处理
		if s.addForm.isProxyPickerOpen() {
			pageState := s.ToPageState(pageWidth, pageHeight)
			pLeft, pTop, pRight, pBottom := ResolveProxyPickerBounds(pageState, pageWidth, pageHeight)
			if pageX < pLeft || pageX >= pRight || pageY < pTop || pageY >= pBottom {
				form := s.addForm
				form.pickerClose()
				return s.applyEditFormUpdate(form)
			}
			idx, scroll := resolveProxyPickerListItemAt(pageState, pageX, pageY, pageWidth, pageHeight)
			if idx < 0 {
				return s, nil
			}
			form := s.addForm
			now := time.Now()
			isDouble := s.proxyPickerDC.IsDoubleClick(struct{}{}, idx, now)
			form.pickerCursor, form.pickerScrollTop = idx, scroll
			if isDouble {
				filtered := form.pickerFiltered()
				if idx < len(filtered) {
					form.pickerChoose(filtered[idx])
				}
			}
			return s.applyEditFormUpdate(form)
		}

		// 检查是否点击了表单字段
		pageState := s.ToPageState(pageWidth, pageHeight)
		fieldIdx := ResolveFormFieldAt(pageState, pageX, pageY, pageWidth, pageHeight)
		if fieldIdx >= 0 {
			// 点击了表单字段，切换焦点
			form := s.addForm
			// 检查字段是否应该可见
			shouldFocus := true
			if fieldIdx == addFieldNoResolve && !form.isIPType() {
				shouldFocus = false
			}
			if fieldIdx == addFieldPayload && form.isMatchType() {
				shouldFocus = false
			}
			if shouldFocus {
				form.fieldCursor = fieldIdx
				form.focusCurrent()
				s.addForm = form
			}
			return s, nil
		}

		// 点击在弹窗外：取消关闭
		pageState = PageState{
			ShowEditForm: s.showEditForm,
			AddForm:      s.addForm,
			Width:        pageWidth,
			Height:       pageHeight,
		}
		left, top, right, bottom := ResolveEditFormBounds(pageState, pageWidth, pageHeight)
		if pageX < left || pageX >= right || pageY < top || pageY >= bottom {
			s.showEditForm = false
			s.addForm = addForm{}
			s.editOriginIndex = 0
		}
		return s, nil
	}

	if s.showTypeFilter {
		_, hits := typeFilterLayout(s.ToPageState(pageWidth, pageHeight))
		for _, h := range hits {
			if pageY == h.y && pageX >= h.x && pageX < h.x+h.width {
				s.ruleFilterMode = false
				if h.enabled {
					s.typeFilterCursor = h.index
					s.toggleType(h.name)
				}
				return s, nil
			}
		}
	}

	if s.ruleFilterMode {
		if pageY >= rulesHeaderHeight {
			s.ruleFilterMode = false
		}
		return s, nil
	}

	if common.HitSearchHeaderBar(pageX, pageY, pageWidth, 0) {
		s.ruleFilterMode = true
		return s, nil
	}

	// 处理规则列表的单击和双击
	pageState := s.ToPageState(pageWidth, pageHeight)
	idx := ResolveMouseHit(pageState, pageY)
	if idx < 0 {
		return s, nil
	}

	now := time.Now()
	isDouble := s.ruleListDC.IsDoubleClick(struct{}{}, idx, now)

	s.selectedRule = idx
	s.ruleScrollTop = ruleListWindow(pageState).Start

	// 双击：打开编辑
	if !s.readOnly && isDouble {
		origIdx := s.filteredRuleIndices[idx]
		if origIdx >= 0 && origIdx < len(s.rules) {
			return s.openEditFormForIndex(origIdx)
		}
	}

	return s, nil
}
