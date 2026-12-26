package common

import (
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// TextInput 让关闭的弹窗只占一个指针。修改前复制输入框，避免改动前一帧的焦点、宽度等状态。
type TextInput struct {
	*textinput.Model
}

func (in TextInput) Snapshot() textinput.Model {
	if in.Model == nil {
		return textinput.Model{}
	}
	return *in.Model
}

func (in *TextInput) Edit() *textinput.Model {
	m := in.Snapshot()
	in.Model = &m
	return in.Model
}

func (in TextInput) Update(msg tea.Msg) (TextInput, tea.Cmd) {
	m, cmd := in.Snapshot().Update(msg)
	return TextInput{&m}, cmd
}

func (in TextInput) Value() string {
	if in.Model == nil {
		return ""
	}
	return in.Model.Value()
}

func (in *TextInput) Blur() {
	if in.Model != nil && in.Focused() {
		in.Edit().Blur()
	}
}

func (in *TextInput) Focus() tea.Cmd { return in.Edit().Focus() }
