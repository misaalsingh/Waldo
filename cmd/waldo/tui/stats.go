package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const statsRefreshInterval = 5 * time.Second

// statsTickMsg triggers a stats refresh.
type statsTickMsg time.Time

// StatsModel displays live database stats with periodic polling.
type StatsModel struct {
	client    *Client
	tables    []TableInfo
	counts    map[string]int
	connected bool
	loading   bool
	lastFetch time.Time
	width     int
	height    int
	message   string
}

func NewStats(client *Client) StatsModel {
	return StatsModel{
		client:    client,
		counts:    make(map[string]int),
		connected: true,
	}
}

// Init starts the periodic tick and initial data load.
func (s StatsModel) Init() tea.Cmd {
	return tea.Batch(
		s.client.ExecCmd("SHOW TABLES;", "stats.tables"),
		s.tickCmd(),
	)
}

func (s StatsModel) tickCmd() tea.Cmd {
	return tea.Tick(statsRefreshInterval, func(t time.Time) tea.Msg {
		return statsTickMsg(t)
	})
}

func (s StatsModel) Update(msg tea.Msg) (StatsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case statsTickMsg:
		// Periodic refresh
		s.loading = true
		return s, tea.Batch(
			s.client.ExecCmd("SHOW TABLES;", "stats.tables"),
			s.tickCmd(),
		)

	case QueryResult:
		s.loading = false
		switch msg.Tag {
		case "stats.tables":
			if msg.Err != nil {
				s.connected = false
				s.message = "Connection error: " + msg.Err.Error()
			} else if msg.IsErr {
				s.message = msg.Result
			} else {
				s.connected = true
				s.tables = ParseShowTables(msg.Result)
				s.lastFetch = time.Now()
				s.message = ""
				// Fetch counts for each table
				var cmds []tea.Cmd
				for _, t := range s.tables {
					sql := fmt.Sprintf("SELECT COUNT(*) FROM %s;", t.Name)
					cmds = append(cmds, s.client.ExecCmd(sql, "stats.count."+t.Name))
				}
				return s, tea.Batch(cmds...)
			}

		default:
			// Handle count results: tag = "stats.count.<tablename>"
			if strings.HasPrefix(msg.Tag, "stats.count.") {
				tableName := strings.TrimPrefix(msg.Tag, "stats.count.")
				if msg.Err == nil && !msg.IsErr {
					count := parseCount(msg.Result)
					s.counts[tableName] = count
				}
			}
		}
	}

	return s, nil
}

func (s StatsModel) View() string {
	var sb strings.Builder

	sb.WriteString(TitleStyle.Render("Live Stats"))
	sb.WriteString("\n\n")

	// Connection status
	connLabel := StatLabelStyle.Render("  Connection:")
	if s.connected {
		sb.WriteString(connLabel + SuccessStyle.Render(" Connected"))
	} else {
		sb.WriteString(connLabel + ErrorStyle.Render(" Disconnected"))
	}
	sb.WriteString("\n")

	// Last refresh
	if !s.lastFetch.IsZero() {
		refreshLabel := StatLabelStyle.Render("  Last refresh:")
		sb.WriteString(refreshLabel + StatValueStyle.Render(" "+s.lastFetch.Format("15:04:05")))
		sb.WriteString("\n")
	}

	// Table count
	tableLabel := StatLabelStyle.Render("  Tables:")
	sb.WriteString(tableLabel + StatValueStyle.Render(fmt.Sprintf(" %d", len(s.tables))))
	sb.WriteString("\n\n")

	// Per-table row counts
	if len(s.tables) > 0 {
		sb.WriteString(HeaderStyle.Render("  Table Row Counts"))
		sb.WriteString("\n")
		sb.WriteString(MutedStyle.Render("  " + strings.Repeat("─", 40)))
		sb.WriteString("\n")

		for _, t := range s.tables {
			name := t.Name
			if t.Kind == "view" {
				name += " (view)"
			}
			nameStyle := StatLabelStyle.Copy().Width(25)
			count, ok := s.counts[t.Name]
			countStr := "..."
			if ok {
				countStr = fmt.Sprintf("%d", count)
			}
			sb.WriteString("  " + nameStyle.Render(name) + StatValueStyle.Render(countStr))
			sb.WriteString("\n")
		}
	}

	if s.message != "" {
		sb.WriteString("\n")
		sb.WriteString(ErrorStyle.Render("  " + s.message))
	}

	if s.loading {
		sb.WriteString("\n")
		sb.WriteString(MutedStyle.Render("  Refreshing..."))
	}

	sb.WriteString("\n\n")
	sb.WriteString(HelpStyle.Render("  Auto-refreshes every 5s"))

	return sb.String()
}

// parseCount extracts the count from a "SELECT COUNT(*)" result.
// The result format is a table with one row: "count(*)\n---\nN\n(1 row)"
func parseCount(result string) int {
	data, ok := ParseSelectResult(result)
	if !ok || data.RowCount == 0 || len(data.Rows[0]) == 0 {
		return 0
	}
	var n int
	fmt.Sscanf(data.Rows[0][0], "%d", &n)
	return n
}
