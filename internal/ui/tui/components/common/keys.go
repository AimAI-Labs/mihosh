package common

import "github.com/charmbracelet/bubbles/key"

// KeyMap 快捷键定义
type KeyMap struct {
	Up           key.Binding
	Down         key.Binding
	Left         key.Binding
	Right        key.Binding
	Enter        key.Binding
	Test         key.Binding
	TestAll      key.Binding
	Quit         key.Binding
	Refresh      key.Binding
	NextPage     key.Binding
	PrevPage     key.Binding
	Escape       key.Binding
	Save         key.Binding
	Backspace    key.Binding
	Delete       key.Binding
	Home         key.Binding
	End          key.Binding
	Clear        key.Binding
	LogLevelDown key.Binding
	LogLevelUp   key.Binding
}

var Keys = KeyMap{
	Up:           key.NewBinding(key.WithKeys("up", "k")),
	Down:         key.NewBinding(key.WithKeys("down", "j")),
	Left:         key.NewBinding(key.WithKeys("left", "h")),
	Right:        key.NewBinding(key.WithKeys("right", "l")),
	Enter:        key.NewBinding(key.WithKeys("enter")),
	Test:         key.NewBinding(key.WithKeys("t")),
	TestAll:      key.NewBinding(key.WithKeys("a")),
	Refresh:      key.NewBinding(key.WithKeys("r")),
	Quit:         key.NewBinding(key.WithKeys("q", "ctrl+c")),
	NextPage:     key.NewBinding(key.WithKeys("tab")),
	PrevPage:     key.NewBinding(key.WithKeys("shift+tab")),
	Escape:       key.NewBinding(key.WithKeys("esc")),
	Save:         key.NewBinding(key.WithKeys("s")),
	Backspace:    key.NewBinding(key.WithKeys("backspace", "ctrl+h")),
	Delete:       key.NewBinding(key.WithKeys("delete")),
	Home:         key.NewBinding(key.WithKeys("home", "ctrl+a")),
	End:          key.NewBinding(key.WithKeys("end", "ctrl+e")),
	Clear:        key.NewBinding(key.WithKeys("c")),
	LogLevelDown: key.NewBinding(key.WithKeys("[")),
	LogLevelUp:   key.NewBinding(key.WithKeys("]")),
}
