package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// StatusBarModel renders the bottom status bar with pane tabs and hints.
type StatusBarModel struct {
	width      int
	activePane Pane
	connected  bool
	message    string // transient message (e.g. "Query executed")
}

func NewStatusBar() StatusBarModel {
	return StatusBarModel{connected: true}
}

func (s StatusBarModel) View() string {
	paneNames := []string{"Tables", "Query", "Results", "Stats", "Vector"}

	var tabs []string
	for i, name := range paneNames {
		label := fmt.Sprintf(" %d:%s ", i+1, name)
		if Pane(i) == s.activePane {
			tabs = append(tabs, TabActiveStyle.Render(label))
		} else {
			tabs = append(tabs, TabInactiveStyle.Render(label))
		}
	}

	left := strings.Join(tabs, "")

	right := ""
	if s.message != "" {
		right = s.message
	}

	connIcon := "●"
	connStyle := StatusBarStyle.Copy().Foreground(lipgloss.Color("#22C55E"))
	if !s.connected {
		connStyle = StatusBarStyle.Copy().Foreground(lipgloss.Color("#EF4444"))
	}
	connStr := connStyle.Render(connIcon)

	rightPart := StatusBarKeyStyle.Render(" ?:help  q:quit ") + " " + connStr
	if right != "" {
		rightPart = StatusBarStyle.Render(" "+right+" ") + rightPart
	}

	gap := s.width - lipgloss.Width(left) - lipgloss.Width(rightPart)
	if gap < 0 {
		gap = 0
	}
	fill := StatusBarStyle.Render(strings.Repeat(" ", gap))

	return left + fill + rightPart
}
