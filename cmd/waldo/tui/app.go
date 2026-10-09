package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// Pane identifies which view is active.
type Pane int

const (
	PaneBrowser Pane = iota
	PaneEditor
	PaneGrid
	PaneStats
	PaneVector
)

const paneCount = 5

// App is the root bubbletea model.
type App struct {
	client    *Client
	activePane Pane
	browser   BrowserModel
	editor    EditorModel
	grid      GridModel
	stats     StatsModel
	vector    VectorModel
	statusbar StatusBarModel
	help      HelpModel
	showHelp  bool
	width     int
	height    int
	ready     bool
}

// NewApp creates the root model with all sub-models.
func NewApp(client *Client) App {
	return App{
		client:    client,
		activePane: PaneBrowser,
		browser:   NewBrowser(client),
		editor:    NewEditor(client),
		grid:      NewGrid(),
		stats:     NewStats(client),
		vector:    NewVector(client),
		statusbar: NewStatusBar(),
		help:      NewHelp(),
	}
}

func (a App) Init() tea.Cmd {
	return tea.Batch(
		a.browser.Init(),
		a.stats.Init(),
		a.vector.Init(),
	)
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.ready = true
		a.statusbar.width = msg.Width
		a.help.width = msg.Width
		a.help.height = msg.Height
		a.browser.width = msg.Width
		a.browser.height = msg.Height - 1
		a.grid.width = msg.Width
		a.grid.height = msg.Height - 1
		a.editor.SetSize(msg.Width, msg.Height-1)
		a.stats.width = msg.Width
		a.stats.height = msg.Height - 1
		a.vector.SetSize(msg.Width, msg.Height-1)
		return a, nil

	case tea.KeyMsg:
		// Help toggle works everywhere
		if key.Matches(msg, GlobalKeys.Help) && !a.isEditorFocused() {
			a.showHelp = !a.showHelp
			return a, nil
		}

		// If help is showing, any key closes it
		if a.showHelp {
			a.showHelp = false
			return a, nil
		}

		// If editor or vector input is focused, pass keys to them
		if a.isEditorFocused() {
			return a.updateActivePane(msg)
		}

		// Global navigation
		if key.Matches(msg, GlobalKeys.Quit) {
			return a, tea.Quit
		}
		if key.Matches(msg, GlobalKeys.Tab) {
			a.activePane = Pane((int(a.activePane) + 1) % paneCount)
			a.statusbar.activePane = a.activePane
			a.blurEditors()
			return a, nil
		}
		if key.Matches(msg, GlobalKeys.ShiftTab) {
			a.activePane = Pane((int(a.activePane) - 1 + paneCount) % paneCount)
			a.statusbar.activePane = a.activePane
			a.blurEditors()
			return a, nil
		}
		if key.Matches(msg, GlobalKeys.Pane1) {
			a.switchPane(PaneBrowser)
			return a, nil
		}
		if key.Matches(msg, GlobalKeys.Pane2) {
			a.switchPane(PaneEditor)
			return a, nil
		}
		if key.Matches(msg, GlobalKeys.Pane3) {
			a.switchPane(PaneGrid)
			return a, nil
		}
		if key.Matches(msg, GlobalKeys.Pane4) {
			a.switchPane(PaneStats)
			return a, nil
		}
		if key.Matches(msg, GlobalKeys.Pane5) {
			a.switchPane(PaneVector)
			return a, nil
		}

		// Pass to active pane
		return a.updateActivePane(msg)

	case QueryResult:
		return a.routeQueryResult(msg)

	case statsTickMsg:
		var cmd tea.Cmd
		a.stats, cmd = a.stats.Update(msg)
		return a, cmd
	}

	// Pass other messages to active pane (blink timers, etc.)
	return a.updateActivePane(msg)
}

func (a App) View() string {
	if !a.ready {
		return "Initializing..."
	}

	if a.showHelp {
		return a.help.View()
	}

	var content string
	switch a.activePane {
	case PaneBrowser:
		content = a.browser.View()
	case PaneEditor:
		content = a.editor.View()
	case PaneGrid:
		content = a.grid.View()
	case PaneStats:
		content = a.stats.View()
	case PaneVector:
		content = a.vector.View()
	}

	// Fill remaining height
	contentLines := countLines(content)
	remaining := a.height - contentLines - 1 // -1 for status bar
	if remaining > 0 {
		for i := 0; i < remaining; i++ {
			content += "\n"
		}
	}

	return content + "\n" + a.statusbar.View()
}

func (a *App) switchPane(p Pane) {
	a.activePane = p
	a.statusbar.activePane = p
	a.blurEditors()
	if p == PaneEditor {
		a.editor.Focus()
	}
}

func (a *App) blurEditors() {
	a.editor.Blur()
	a.vector.Blur()
}

func (a App) isEditorFocused() bool {
	return (a.activePane == PaneEditor && a.editor.Focused()) ||
		(a.activePane == PaneVector && a.vector.Focused())
}

func (a App) updateActivePane(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch a.activePane {
	case PaneBrowser:
		a.browser, cmd = a.browser.Update(msg)
	case PaneEditor:
		a.editor, cmd = a.editor.Update(msg)
	case PaneGrid:
		a.grid, cmd = a.grid.Update(msg)
	case PaneStats:
		a.stats, cmd = a.stats.Update(msg)
	case PaneVector:
		a.vector, cmd = a.vector.Update(msg)
	}
	return a, cmd
}

func (a App) routeQueryResult(msg QueryResult) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch {
	case msg.Tag == "browser.tables" || msg.Tag == "browser.describe":
		var cmd tea.Cmd
		a.browser, cmd = a.browser.Update(msg)
		cmds = append(cmds, cmd)

	case msg.Tag == "browser.select":
		// Send data to grid and switch to grid pane
		if msg.Err == nil && !msg.IsErr {
			data, ok := ParseSelectResult(msg.Result)
			if ok {
				a.grid.SetData(data, "Browser: "+msg.SQL)
				a.switchPane(PaneGrid)
			} else {
				a.grid.SetMessage(msg.Result)
			}
		} else {
			errMsg := msg.Result
			if msg.Err != nil {
				errMsg = msg.Err.Error()
			}
			a.statusbar.message = "Error: " + errMsg
		}
		// Also update browser
		var cmd tea.Cmd
		a.browser, cmd = a.browser.Update(msg)
		cmds = append(cmds, cmd)

	case msg.Tag == "editor":
		// Editor results go to grid
		if msg.Err == nil && !msg.IsErr {
			data, ok := ParseSelectResult(msg.Result)
			if ok {
				a.grid.SetData(data, msg.SQL)
				a.statusbar.message = "Query returned " + formatRowCount(data.RowCount)
			} else {
				// Non-SELECT result (e.g., "Table created")
				a.statusbar.message = msg.Result
			}
		}
		var cmd tea.Cmd
		a.editor, cmd = a.editor.Update(msg)
		cmds = append(cmds, cmd)

	case msg.Tag == "vector.tables" || msg.Tag == "vector.search":
		var cmd tea.Cmd
		a.vector, cmd = a.vector.Update(msg)
		cmds = append(cmds, cmd)

	default:
		// Stats and other tags
		var cmd tea.Cmd
		a.stats, cmd = a.stats.Update(msg)
		cmds = append(cmds, cmd)
	}

	return a, tea.Batch(cmds...)
}

func countLines(s string) int {
	n := 1
	for _, c := range s {
		if c == '\n' {
			n++
		}
	}
	return n
}

func formatRowCount(n int) string {
	if n == 1 {
		return "1 row"
	}
	return fmt.Sprintf("%d rows", n)
}
