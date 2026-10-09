package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// BrowserModel lists tables and lets the user browse/describe them.
type BrowserModel struct {
	client   *Client
	tables   []TableInfo
	cursor   int
	width    int
	height   int
	loading  bool
	message  string // info about last action
	describe []ColumnInfo
	descName string
}

func NewBrowser(client *Client) BrowserModel {
	return BrowserModel{client: client}
}

// Init loads the table list.
func (b BrowserModel) Init() tea.Cmd {
	b.loading = true
	return b.client.ExecCmd("SHOW TABLES;", "browser.tables")
}

func (b BrowserModel) Update(msg tea.Msg) (BrowserModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, BrowserKeys.Up):
			if b.cursor > 0 {
				b.cursor--
			}
		case key.Matches(msg, BrowserKeys.Down):
			if b.cursor < len(b.tables)-1 {
				b.cursor++
			}
		case key.Matches(msg, BrowserKeys.Enter):
			if len(b.tables) > 0 {
				name := b.tables[b.cursor].Name
				b.message = fmt.Sprintf("Loading %s...", name)
				b.describe = nil
				b.descName = ""
				sql := fmt.Sprintf("SELECT * FROM %s LIMIT 100;", name)
				return b, b.client.ExecCmd(sql, "browser.select")
			}
		case key.Matches(msg, BrowserKeys.Describe):
			if len(b.tables) > 0 {
				name := b.tables[b.cursor].Name
				b.message = fmt.Sprintf("Describing %s...", name)
				sql := fmt.Sprintf("DESCRIBE %s;", name)
				return b, b.client.ExecCmd(sql, "browser.describe")
			}
		case key.Matches(msg, BrowserKeys.Refresh):
			b.loading = true
			b.message = "Refreshing..."
			b.describe = nil
			b.descName = ""
			return b, b.client.ExecCmd("SHOW TABLES;", "browser.tables")
		}

	case QueryResult:
		b.loading = false
		switch msg.Tag {
		case "browser.tables":
			if msg.Err != nil {
				b.message = "Error: " + msg.Err.Error()
			} else if msg.IsErr {
				b.message = "Error: " + msg.Result
			} else {
				b.tables = ParseShowTables(msg.Result)
				b.message = fmt.Sprintf("%d tables", len(b.tables))
				if b.cursor >= len(b.tables) && len(b.tables) > 0 {
					b.cursor = len(b.tables) - 1
				}
			}
		case "browser.describe":
			if msg.Err != nil {
				b.message = "Error: " + msg.Err.Error()
			} else if msg.IsErr {
				b.message = msg.Result
			} else {
				b.describe = ParseDescribe(msg.Result)
				if len(b.tables) > 0 {
					b.descName = b.tables[b.cursor].Name
				}
				b.message = ""
			}
		}
	}

	return b, nil
}

func (b BrowserModel) View() string {
	var sb strings.Builder

	sb.WriteString(TitleStyle.Render("Tables"))
	sb.WriteString("\n")

	if b.loading {
		sb.WriteString(MutedStyle.Render("  Loading..."))
		sb.WriteString("\n")
		return sb.String()
	}

	if len(b.tables) == 0 {
		sb.WriteString(MutedStyle.Render("  No tables found. Press r to refresh."))
		sb.WriteString("\n")
	} else {
		// Calculate visible area
		visibleHeight := b.height - 6 // title + message + describe section
		if visibleHeight < 3 {
			visibleHeight = 3
		}

		start := 0
		if b.cursor >= visibleHeight {
			start = b.cursor - visibleHeight + 1
		}
		end := start + visibleHeight
		if end > len(b.tables) {
			end = len(b.tables)
		}

		for i := start; i < end; i++ {
			t := b.tables[i]
			label := t.Name
			if t.Kind == "view" {
				label += " (view)"
			}

			if i == b.cursor {
				sb.WriteString(ListSelectedStyle.Render("▸ " + label))
			} else {
				sb.WriteString(ListItemStyle.Render("  " + label))
			}
			sb.WriteString("\n")
		}
	}

	if b.message != "" {
		sb.WriteString("\n")
		sb.WriteString(MutedStyle.Render("  " + b.message))
		sb.WriteString("\n")
	}

	// Show describe info inline
	if b.descName != "" && len(b.describe) > 0 {
		sb.WriteString("\n")
		sb.WriteString(HeaderStyle.Render(fmt.Sprintf("  DESCRIBE %s", b.descName)))
		sb.WriteString("\n")
		for _, col := range b.describe {
			line := fmt.Sprintf("    %-20s %-12s %s", col.Name, col.Type, col.Modifiers)
			sb.WriteString(RowStyle.Render(line))
			sb.WriteString("\n")
		}
	}

	sb.WriteString("\n")
	sb.WriteString(HelpStyle.Render("  enter:view  d:describe  r:refresh"))

	return sb.String()
}
