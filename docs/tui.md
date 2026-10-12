# Terminal UI

Waldo includes a k9s-style terminal UI for browsing tables, running queries, and viewing results interactively.

## Launch

```bash
./waldo tui
```

The TUI connects to the server over gRPC. If authentication is configured, it prompts for credentials on launch.

## Panes

The interface has five panes. Press `Tab` / `Shift+Tab` to cycle between them, or press `1`–`5` to jump directly.

### 1 — Browser

Lists all tables and views. Navigate with `j`/`k` or arrow keys.

| Key | Action |
|-----|--------|
| `Enter` | Run `SELECT * FROM table LIMIT 100` |
| `d` | Run `DESCRIBE table` |
| `r` | Refresh table list |

Results appear in the Grid pane.

### 2 — Editor

Multi-line SQL editor. Type your query and execute it.

| Key | Action |
|-----|--------|
| `Ctrl+E` | Execute query |
| `Esc` | Unfocus editor (return to pane navigation) |

Results appear in the Grid pane.

### 3 — Grid

Displays query results in a scrollable table.

| Key | Action |
|-----|--------|
| `j`/`k` or `Up`/`Down` | Scroll rows |
| `h`/`l` or `Left`/`Right` | Scroll columns |
| `PgUp`/`PgDn` | Page scroll |

### 4 — Stats

Live dashboard showing row counts per table and connection status. Refreshes periodically.

### 5 — Vector

Dedicated pane for similarity search. Select a table with a `TEXT EMBED` column, type a query, and search.

| Key | Action |
|-----|--------|
| `Ctrl+E` | Execute similarity search |
| `j`/`k` or `Up`/`Down` | Navigate table picker |
| `Esc` | Unfocus input |

## Global keys

| Key | Action |
|-----|--------|
| `q` or `Ctrl+C` | Quit |
| `Tab` / `Shift+Tab` | Next / previous pane |
| `1`–`5` | Jump to pane |
| `?` | Toggle help overlay |
