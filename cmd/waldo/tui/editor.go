package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

// EditorModel provides a SQL query textarea with execution.
type EditorModel struct {
	client   *Client
	textarea textarea.Model
	focused  bool
	width    int
	height   int
	message  string
}

func NewEditor(client *Client) EditorModel {
	ta := textarea.New()
	ta.Placeholder = "Enter SQL query..."
	ta.CharLimit = 4096
	ta.SetWidth(80)
	ta.SetHeight(8)
	ta.ShowLineNumbers = true

	return EditorModel{
		client:   client,
		textarea: ta,
		focused:  true,
	}
}

func (e EditorModel) Focused() bool {
	return e.focused
}

func (e EditorModel) Update(msg tea.Msg) (EditorModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if key.Matches(msg, EditorKeys.Escape) {
			e.focused = false
			e.textarea.Blur()
			return e, nil
		}
		if key.Matches(msg, EditorKeys.Execute) {
			sql := strings.TrimSpace(e.textarea.Value())
			if sql == "" {
				return e, nil
			}
			// Ensure semicolon
			if !strings.HasSuffix(sql, ";") {
				sql += ";"
			}
			e.message = "Executing..."
			return e, e.client.ExecCmd(sql, "editor")
		}

		// When focused, pass all keys to textarea
		if e.focused {
			var cmd tea.Cmd
			e.textarea, cmd = e.textarea.Update(msg)
			return e, cmd
		}

		// If not focused, Enter re-focuses
		if msg.String() == "enter" {
			e.focused = true
			e.textarea.Focus()
			return e, nil
		}

	case QueryResult:
		if msg.Tag == "editor" {
			if msg.Err != nil {
				e.message = "Error: " + msg.Err.Error()
			} else if msg.IsErr {
				e.message = "Error: " + msg.Result
			} else {
				e.message = "Query executed"
			}
		}
	}

	// Pass non-key messages (e.g., blink) to textarea when focused
	if e.focused {
		var cmd tea.Cmd
		e.textarea, cmd = e.textarea.Update(msg)
		return e, cmd
	}

	return e, nil
}

func (e *EditorModel) Focus() {
	e.focused = true
	e.textarea.Focus()
}

func (e *EditorModel) Blur() {
	e.focused = false
	e.textarea.Blur()
}

func (e *EditorModel) SetSize(w, h int) {
	e.width = w
	e.height = h
	tw := w - 6
	if tw < 20 {
		tw = 20
	}
	th := h - 8
	if th < 3 {
		th = 3
	}
	e.textarea.SetWidth(tw)
	e.textarea.SetHeight(th)
}

func (e EditorModel) View() string {
	var sb strings.Builder

	sb.WriteString(TitleStyle.Render("Query Editor"))
	sb.WriteString("\n")

	sb.WriteString(e.textarea.View())
	sb.WriteString("\n\n")

	if e.message != "" {
		if strings.HasPrefix(e.message, "Error:") {
			sb.WriteString(ErrorStyle.Render("  " + e.message))
		} else {
			sb.WriteString(SuccessStyle.Render("  " + e.message))
		}
		sb.WriteString("\n")
	}

	hint := "  ctrl+e:execute"
	if e.focused {
		hint += "  esc:unfocus"
	} else {
		hint += "  enter:focus"
	}
	sb.WriteString(HelpStyle.Render(hint))

	return sb.String()
}
