package tui

import "github.com/charmbracelet/bubbles/key"

// GlobalKeys are active in all panes.
type GlobalKeyMap struct {
	Quit      key.Binding
	Tab       key.Binding
	ShiftTab  key.Binding
	Pane1     key.Binding
	Pane2     key.Binding
	Pane3     key.Binding
	Pane4     key.Binding
	Pane5     key.Binding
	Help      key.Binding
}

var GlobalKeys = GlobalKeyMap{
	Quit: key.NewBinding(
		key.WithKeys("q", "ctrl+c"),
		key.WithHelp("q/ctrl+c", "quit"),
	),
	Tab: key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "next pane"),
	),
	ShiftTab: key.NewBinding(
		key.WithKeys("shift+tab"),
		key.WithHelp("shift+tab", "prev pane"),
	),
	Pane1: key.NewBinding(
		key.WithKeys("1"),
		key.WithHelp("1", "tables"),
	),
	Pane2: key.NewBinding(
		key.WithKeys("2"),
		key.WithHelp("2", "query"),
	),
	Pane3: key.NewBinding(
		key.WithKeys("3"),
		key.WithHelp("3", "results"),
	),
	Pane4: key.NewBinding(
		key.WithKeys("4"),
		key.WithHelp("4", "stats"),
	),
	Pane5: key.NewBinding(
		key.WithKeys("5"),
		key.WithHelp("5", "vector"),
	),
	Help: key.NewBinding(
		key.WithKeys("?"),
		key.WithHelp("?", "help"),
	),
}

// BrowserKeys are active in the table browser pane.
type BrowserKeyMap struct {
	Up       key.Binding
	Down     key.Binding
	Enter    key.Binding
	Describe key.Binding
	Refresh  key.Binding
}

var BrowserKeys = BrowserKeyMap{
	Up: key.NewBinding(
		key.WithKeys("up", "k"),
		key.WithHelp("j/k", "navigate"),
	),
	Down: key.NewBinding(
		key.WithKeys("down", "j"),
	),
	Enter: key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "select * from table"),
	),
	Describe: key.NewBinding(
		key.WithKeys("d"),
		key.WithHelp("d", "describe table"),
	),
	Refresh: key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	),
}

// GridKeys are active in the result grid pane.
type GridKeyMap struct {
	Up       key.Binding
	Down     key.Binding
	Left     key.Binding
	Right    key.Binding
	PageUp   key.Binding
	PageDown key.Binding
}

var GridKeys = GridKeyMap{
	Up: key.NewBinding(
		key.WithKeys("up", "k"),
		key.WithHelp("j/k", "scroll vertical"),
	),
	Down: key.NewBinding(
		key.WithKeys("down", "j"),
	),
	Left: key.NewBinding(
		key.WithKeys("left", "h"),
		key.WithHelp("h/l", "scroll horizontal"),
	),
	Right: key.NewBinding(
		key.WithKeys("right", "l"),
	),
	PageUp: key.NewBinding(
		key.WithKeys("pgup"),
		key.WithHelp("pgup/pgdn", "page scroll"),
	),
	PageDown: key.NewBinding(
		key.WithKeys("pgdown"),
	),
}

// EditorKeys are active in the query editor pane.
type EditorKeyMap struct {
	Execute key.Binding
	Escape  key.Binding
}

var EditorKeys = EditorKeyMap{
	Execute: key.NewBinding(
		key.WithKeys("ctrl+e"),
		key.WithHelp("ctrl+e", "execute query"),
	),
	Escape: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "unfocus editor"),
	),
}

// VectorKeys are active in the vector search pane.
type VectorKeyMap struct {
	Execute key.Binding
	Escape  key.Binding
	Up      key.Binding
	Down    key.Binding
}

var VectorKeys = VectorKeyMap{
	Execute: key.NewBinding(
		key.WithKeys("ctrl+e"),
		key.WithHelp("ctrl+e", "search"),
	),
	Escape: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "unfocus"),
	),
	Up: key.NewBinding(
		key.WithKeys("up", "k"),
	),
	Down: key.NewBinding(
		key.WithKeys("down", "j"),
	),
}
