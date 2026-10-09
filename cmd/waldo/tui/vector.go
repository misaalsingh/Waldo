package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

// VectorModel provides a vector similarity search interface.
// User picks a table, enters a text query, and runs SIMILAR TO.
type VectorModel struct {
	client      *Client
	tables      []TableInfo
	tableCursor int
	textarea    textarea.Model
	focused     bool // textarea focused
	result      TableData
	hasResult   bool
	width       int
	height      int
	message     string
	loading     bool
	mode        vectorMode // which part has focus
}

type vectorMode int

const (
	vectorModeTable vectorMode = iota
	vectorModeInput
)

func NewVector(client *Client) VectorModel {
	ta := textarea.New()
	ta.Placeholder = "Enter search text..."
	ta.CharLimit = 1024
	ta.SetWidth(60)
	ta.SetHeight(3)
	ta.ShowLineNumbers = false

	return VectorModel{
		client:   client,
		textarea: ta,
		mode:     vectorModeTable,
	}
}

// Init loads tables for the picker.
func (v VectorModel) Init() tea.Cmd {
	return v.client.ExecCmd("SHOW TABLES;", "vector.tables")
}

func (v VectorModel) Update(msg tea.Msg) (VectorModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if v.mode == vectorModeInput {
			if key.Matches(msg, VectorKeys.Escape) {
				v.mode = vectorModeTable
				v.textarea.Blur()
				v.focused = false
				return v, nil
			}
			if key.Matches(msg, VectorKeys.Execute) {
				return v, v.executeSearch()
			}
			// Pass to textarea
			var cmd tea.Cmd
			v.textarea, cmd = v.textarea.Update(msg)
			return v, cmd
		}

		// Table selection mode
		switch {
		case key.Matches(msg, VectorKeys.Up):
			if v.tableCursor > 0 {
				v.tableCursor--
			}
		case key.Matches(msg, VectorKeys.Down):
			if v.tableCursor < len(v.tables)-1 {
				v.tableCursor++
			}
		case msg.String() == "enter":
			// Switch to text input mode
			v.mode = vectorModeInput
			v.focused = true
			v.textarea.Focus()
			return v, nil
		}

	case QueryResult:
		v.loading = false
		switch msg.Tag {
		case "vector.tables":
			if msg.Err != nil {
				v.message = "Error: " + msg.Err.Error()
			} else if msg.IsErr {
				v.message = msg.Result
			} else {
				v.tables = ParseShowTables(msg.Result)
			}
		case "vector.search":
			if msg.Err != nil {
				v.message = "Error: " + msg.Err.Error()
			} else if msg.IsErr {
				v.message = msg.Result
			} else {
				data, ok := ParseSelectResult(msg.Result)
				if ok {
					v.result = data
					v.hasResult = true
					v.message = fmt.Sprintf("%d results", data.RowCount)
				} else {
					v.message = msg.Result
					v.hasResult = false
				}
			}
		}
	}

	// Pass non-key messages to textarea if in input mode
	if v.mode == vectorModeInput {
		var cmd tea.Cmd
		v.textarea, cmd = v.textarea.Update(msg)
		return v, cmd
	}

	return v, nil
}

func (v VectorModel) Focused() bool {
	return v.mode == vectorModeInput
}

func (v *VectorModel) Blur() {
	v.mode = vectorModeTable
	v.focused = false
	v.textarea.Blur()
}

func (v *VectorModel) SetSize(w, h int) {
	v.width = w
	v.height = h
	tw := w - 6
	if tw < 20 {
		tw = 20
	}
	v.textarea.SetWidth(tw)
}

func (v VectorModel) executeSearch() tea.Cmd {
	if len(v.tables) == 0 {
		return nil
	}
	query := strings.TrimSpace(v.textarea.Value())
	if query == "" {
		return nil
	}

	table := v.tables[v.tableCursor].Name
	sql := fmt.Sprintf("SELECT * FROM %s WHERE SIMILAR TO '%s' LIMIT 10;",
		table, strings.ReplaceAll(query, "'", "''"))

	v.loading = true
	v.message = "Searching..."
	return v.client.ExecCmd(sql, "vector.search")
}

func (v VectorModel) View() string {
	var sb strings.Builder

	sb.WriteString(TitleStyle.Render("Vector Search"))
	sb.WriteString("\n\n")

	// Table picker
	sb.WriteString(HeaderStyle.Render("  Select Table:"))
	sb.WriteString("\n")

	if len(v.tables) == 0 {
		sb.WriteString(MutedStyle.Render("  No tables available"))
		sb.WriteString("\n")
	} else {
		for i, t := range v.tables {
			label := t.Name
			if t.Kind == "view" {
				label += " (view)"
			}
			if i == v.tableCursor {
				if v.mode == vectorModeTable {
					sb.WriteString(ListSelectedStyle.Render("▸ " + label))
				} else {
					sb.WriteString(SuccessStyle.Render("✓ " + label))
				}
			} else {
				sb.WriteString(ListItemStyle.Render("  " + label))
			}
			sb.WriteString("\n")
		}
	}

	sb.WriteString("\n")
	sb.WriteString(HeaderStyle.Render("  Search Query:"))
	sb.WriteString("\n")
	sb.WriteString("  " + v.textarea.View())
	sb.WriteString("\n")

	if v.loading {
		sb.WriteString("\n")
		sb.WriteString(MutedStyle.Render("  Searching..."))
		sb.WriteString("\n")
	}

	if v.message != "" && !v.loading {
		sb.WriteString("\n")
		if strings.HasPrefix(v.message, "Error:") {
			sb.WriteString(ErrorStyle.Render("  " + v.message))
		} else {
			sb.WriteString(SuccessStyle.Render("  " + v.message))
		}
		sb.WriteString("\n")
	}

	// Inline results
	if v.hasResult && v.result.RowCount > 0 {
		sb.WriteString("\n")
		// Render a simple inline table
		var parts []string
		for _, h := range v.result.Headers {
			parts = append(parts, fmt.Sprintf("%-15s", h))
		}
		sb.WriteString("  " + HeaderStyle.Render(strings.Join(parts, " │ ")))
		sb.WriteString("\n")

		maxRows := 10
		if v.result.RowCount < maxRows {
			maxRows = v.result.RowCount
		}
		for i := 0; i < maxRows; i++ {
			var rp []string
			for _, cell := range v.result.Rows[i] {
				if len(cell) > 15 {
					cell = cell[:14] + "…"
				}
				rp = append(rp, fmt.Sprintf("%-15s", cell))
			}
			sb.WriteString("  " + RowStyle.Render(strings.Join(rp, " │ ")))
			sb.WriteString("\n")
		}
	}

	sb.WriteString("\n")
	if v.mode == vectorModeTable {
		sb.WriteString(HelpStyle.Render("  j/k:select table  enter:type query"))
	} else {
		sb.WriteString(HelpStyle.Render("  ctrl+e:search  esc:back to tables"))
	}

	return sb.String()
}
