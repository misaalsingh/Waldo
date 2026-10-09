package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// HelpModel renders a help overlay.
type HelpModel struct {
	width  int
	height int
}

func NewHelp() HelpModel {
	return HelpModel{}
}

func (h HelpModel) View() string {
	sections := []struct {
		title string
		keys  [][]string
	}{
		{
			title: "Global",
			keys: [][]string{
				{"q / Ctrl+C", "Quit"},
				{"Tab / Shift+Tab", "Next / prev pane"},
				{"1-5", "Jump to pane"},
				{"?", "Toggle this help"},
			},
		},
		{
			title: "Table Browser (1)",
			keys: [][]string{
				{"j/k, Up/Down", "Navigate tables"},
				{"Enter", "SELECT * FROM table LIMIT 100"},
				{"d", "DESCRIBE table"},
				{"r", "Refresh table list"},
			},
		},
		{
			title: "Query Editor (2)",
			keys: [][]string{
				{"Ctrl+E", "Execute query"},
				{"Esc", "Unfocus editor (enable global keys)"},
			},
		},
		{
			title: "Result Grid (3)",
			keys: [][]string{
				{"j/k, Up/Down", "Scroll vertical"},
				{"h/l, Left/Right", "Scroll horizontal"},
				{"PgUp/PgDn", "Page scroll"},
			},
		},
		{
			title: "Vector Search (5)",
			keys: [][]string{
				{"Ctrl+E", "Execute search"},
				{"Esc", "Unfocus input"},
			},
		},
	}

	var sb strings.Builder
	sb.WriteString(TitleStyle.Render("  Waldo TUI — Key Bindings"))
	sb.WriteString("\n\n")

	for _, sec := range sections {
		sb.WriteString("  " + HeaderStyle.Render(sec.title) + "\n")
		for _, kv := range sec.keys {
			k := HelpKeyStyle.Render("  " + kv[0])
			padded := lipgloss.NewStyle().Width(28).Render(k)
			sb.WriteString(padded + HelpStyle.Render(kv[1]) + "\n")
		}
		sb.WriteString("\n")
	}

	sb.WriteString(MutedStyle.Render("  Press ? to close"))

	// Center the help overlay
	content := sb.String()
	overlay := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorPrimary).
		Padding(1, 2).
		Render(content)

	return lipgloss.Place(h.width, h.height, lipgloss.Center, lipgloss.Center, overlay)
}
