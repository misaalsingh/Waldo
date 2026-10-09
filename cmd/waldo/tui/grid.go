package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// GridModel displays query results in a scrollable table.
type GridModel struct {
	data      TableData
	cursorY   int // vertical scroll position (row)
	scrollX   int // horizontal scroll offset in characters
	width     int
	height    int
	colWidths []int
	hasData   bool
	title     string
	message   string
}

func NewGrid() GridModel {
	return GridModel{
		title: "Results",
	}
}

func (g *GridModel) SetData(data TableData, title string) {
	g.data = data
	g.hasData = true
	g.cursorY = 0
	g.scrollX = 0
	g.title = title
	g.message = ""
	g.computeWidths()
}

func (g *GridModel) SetMessage(msg string) {
	g.message = msg
	g.hasData = false
}

func (g *GridModel) computeWidths() {
	g.colWidths = make([]int, len(g.data.Headers))
	for i, h := range g.data.Headers {
		g.colWidths[i] = len(h)
	}
	for _, row := range g.data.Rows {
		for i, cell := range row {
			if i < len(g.colWidths) && len(cell) > g.colWidths[i] {
				g.colWidths[i] = len(cell)
			}
		}
	}
	// Cap column widths to something reasonable
	for i := range g.colWidths {
		if g.colWidths[i] > 50 {
			g.colWidths[i] = 50
		}
		g.colWidths[i] += 2 // padding
	}
}

func (g GridModel) Update(msg tea.Msg) (GridModel, tea.Cmd) {
	if !g.hasData {
		return g, nil
	}

	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, GridKeys.Up):
			if g.cursorY > 0 {
				g.cursorY--
			}
		case key.Matches(msg, GridKeys.Down):
			if g.cursorY < g.data.RowCount-1 {
				g.cursorY++
			}
		case key.Matches(msg, GridKeys.Left):
			if g.scrollX > 0 {
				g.scrollX -= 4
				if g.scrollX < 0 {
					g.scrollX = 0
				}
			}
		case key.Matches(msg, GridKeys.Right):
			g.scrollX += 4
		case key.Matches(msg, GridKeys.PageUp):
			pageSize := g.visibleRows()
			g.cursorY -= pageSize
			if g.cursorY < 0 {
				g.cursorY = 0
			}
		case key.Matches(msg, GridKeys.PageDown):
			pageSize := g.visibleRows()
			g.cursorY += pageSize
			if g.cursorY >= g.data.RowCount {
				g.cursorY = g.data.RowCount - 1
			}
			if g.cursorY < 0 {
				g.cursorY = 0
			}
		}
	}

	return g, nil
}

func (g GridModel) visibleRows() int {
	h := g.height - 5 // title + header + separator + footer
	if h < 1 {
		h = 1
	}
	return h
}

func (g GridModel) View() string {
	var sb strings.Builder

	sb.WriteString(TitleStyle.Render(g.title))
	sb.WriteString("\n")

	if g.message != "" {
		sb.WriteString(MutedStyle.Render("  " + g.message))
		sb.WriteString("\n")
		return sb.String()
	}

	if !g.hasData {
		sb.WriteString(MutedStyle.Render("  No results. Execute a query or select a table."))
		sb.WriteString("\n")
		return sb.String()
	}

	// Render header
	headerLine := g.renderRow(g.data.Headers, true)
	sb.WriteString(headerLine)
	sb.WriteString("\n")

	// Separator
	sep := g.renderSeparator()
	sb.WriteString(MutedStyle.Render(sep))
	sb.WriteString("\n")

	// Data rows
	visible := g.visibleRows()
	start := 0
	if g.cursorY >= visible {
		start = g.cursorY - visible + 1
	}
	end := start + visible
	if end > g.data.RowCount {
		end = g.data.RowCount
	}

	for i := start; i < end; i++ {
		style := RowStyle
		if i == g.cursorY {
			style = SelectedRowStyle
		}
		line := g.renderRowStyled(g.data.Rows[i], style)
		sb.WriteString(line)
		sb.WriteString("\n")
	}

	// Footer
	sb.WriteString("\n")
	footer := fmt.Sprintf("  %d rows | row %d/%d", g.data.RowCount, g.cursorY+1, g.data.RowCount)
	if g.scrollX > 0 {
		footer += fmt.Sprintf(" | scroll: %d", g.scrollX)
	}
	sb.WriteString(MutedStyle.Render(footer))

	return sb.String()
}

func (g GridModel) renderRow(cells []string, isHeader bool) string {
	var parts []string
	for i, cell := range cells {
		w := 10
		if i < len(g.colWidths) {
			w = g.colWidths[i]
		}
		if len(cell) > w {
			cell = cell[:w-1] + "…"
		}
		padded := fmt.Sprintf("%-*s", w, cell)
		parts = append(parts, padded)
	}
	line := "  " + strings.Join(parts, " │ ")

	// Apply horizontal scroll
	line = g.applyScrollX(line)

	if isHeader {
		return HeaderStyle.Render(line)
	}
	return RowStyle.Render(line)
}

func (g GridModel) renderRowStyled(cells []string, style lipgloss.Style) string {
	var parts []string
	for i, cell := range cells {
		w := 10
		if i < len(g.colWidths) {
			w = g.colWidths[i]
		}
		if len(cell) > w {
			cell = cell[:w-1] + "…"
		}
		padded := fmt.Sprintf("%-*s", w, cell)
		parts = append(parts, padded)
	}
	line := "  " + strings.Join(parts, " │ ")
	line = g.applyScrollX(line)
	// Pad to full width for selection highlight
	if g.width > 0 && len(line) < g.width {
		line += strings.Repeat(" ", g.width-len(line))
	}
	return style.Render(line)
}

func (g GridModel) renderSeparator() string {
	var parts []string
	for _, w := range g.colWidths {
		parts = append(parts, strings.Repeat("─", w))
	}
	line := "  " + strings.Join(parts, "─┼─")
	return g.applyScrollX(line)
}

func (g GridModel) applyScrollX(line string) string {
	if g.scrollX <= 0 {
		return line
	}
	runes := []rune(line)
	if g.scrollX >= len(runes) {
		return ""
	}
	return string(runes[g.scrollX:])
}
