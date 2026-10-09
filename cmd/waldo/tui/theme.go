package tui

import "github.com/charmbracelet/lipgloss"

// Colors
var (
	colorPrimary   = lipgloss.Color("#7C3AED") // purple
	colorSecondary = lipgloss.Color("#06B6D4") // cyan
	colorSuccess   = lipgloss.Color("#22C55E") // green
	colorWarning   = lipgloss.Color("#F59E0B") // amber
	colorError     = lipgloss.Color("#EF4444") // red
	colorMuted     = lipgloss.Color("#6B7280") // gray
	colorText      = lipgloss.Color("#E5E7EB") // light gray
	colorBg        = lipgloss.Color("#111827") // dark bg
	colorBgAlt     = lipgloss.Color("#1F2937") // slightly lighter
	colorHighlight = lipgloss.Color("#374151") // selection bg
)

// Styles
var (
	// Status bar at the bottom
	StatusBarStyle = lipgloss.NewStyle().
			Background(colorPrimary).
			Foreground(lipgloss.Color("#FFFFFF")).
			Padding(0, 1)

	StatusBarKeyStyle = lipgloss.NewStyle().
				Background(colorPrimary).
				Foreground(lipgloss.Color("#E0D4FF")).
				Bold(true).
				Padding(0, 1)

	// Tab labels in status bar
	TabActiveStyle = lipgloss.NewStyle().
			Background(lipgloss.Color("#FFFFFF")).
			Foreground(colorPrimary).
			Bold(true).
			Padding(0, 1)

	TabInactiveStyle = lipgloss.NewStyle().
				Background(colorPrimary).
				Foreground(lipgloss.Color("#C4B5FD")).
				Padding(0, 1)

	// Pane title
	TitleStyle = lipgloss.NewStyle().
			Foreground(colorPrimary).
			Bold(true).
			MarginBottom(1)

	// Table grid
	HeaderStyle = lipgloss.NewStyle().
			Foreground(colorSecondary).
			Bold(true)

	RowStyle = lipgloss.NewStyle().
			Foreground(colorText)

	SelectedRowStyle = lipgloss.NewStyle().
				Background(colorHighlight).
				Foreground(lipgloss.Color("#FFFFFF"))

	// Browser list
	ListItemStyle = lipgloss.NewStyle().
			Foreground(colorText).
			PaddingLeft(2)

	ListSelectedStyle = lipgloss.NewStyle().
				Foreground(colorPrimary).
				Bold(true).
				PaddingLeft(1)

	// Help overlay
	HelpStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	HelpKeyStyle = lipgloss.NewStyle().
			Foreground(colorSecondary).
			Bold(true)

	// Errors and info
	ErrorStyle = lipgloss.NewStyle().
			Foreground(colorError)

	SuccessStyle = lipgloss.NewStyle().
			Foreground(colorSuccess)

	MutedStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	// Stats
	StatLabelStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Width(20)

	StatValueStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Bold(true)
)
