# Write-Ahead Log (WAL) Persistence

VecDB uses a Write-Ahead Log to persist data across server restarts. All successful mutations are appended to a log file. On startup, the server replays the log to rebuild state.

## How It Works

1. **Client sends SQL** to the server via gRPC
2. **Rewriter** transforms vector-native syntax (e.g., `TEXT EMBED` -> `VECTOR`, `SIMILAR TO` -> `SIMILAR([...])`)
3. **C++ engine** executes the rewritten SQL
4. **If the statement succeeded and was a mutation**, the rewritten SQL is appended to the WAL
5. On next **server startup**, the WAL is replayed line by line to restore state

## WAL File Location

```
~/.waldo/data/wal.log
```

This can be overridden by setting the `WALDO_DATA_DIR` environment variable:

```bash
WALDO_DATA_DIR=/path/to/data ./waldo server start
```

The WAL file will be at `$WALDO_DATA_DIR/wal.log`.

## What Gets Logged

**Logged** (mutations that execute successfully):
- `CREATE TABLE`
- `DROP TABLE`
- `ALTER TABLE`
- `INSERT`
- `UPDATE`
- `DELETE`

**Not logged:**
- `SELECT`, `SHOW TABLES`, `DESCRIBE` (read-only queries)
- Any statement that returns an error from the engine (failed mutations are skipped)

## WAL Format

The WAL is a plain text file with one complete SQL statement per line:

```
CREATE TABLE users (id INT, name TEXT, age INT);
INSERT INTO users VALUES (1, 'Alice', 30);
INSERT INTO users VALUES (2, 'Bob', 25);
DELETE FROM users WHERE id = 2;
```

Statements are written exactly as the C++ engine receives them (after rewriting). This means vector-native syntax like `TEXT EMBED` is stored in its rewritten form.

## Replay Behavior

On startup:
- If `wal.log` exists, each line is executed through the C++ engine
- Errors during replay are printed as warnings but do not stop the replay
- After replay, the WAL is opened in append mode for new writes
- The server prints the number of statements replayed

Example startup output:
```
WAL: /Users/you/.waldo/data/wal.log
WAL: replayed 47 statement(s)
embedding: OpenAI text-embedding-3-small
vecdb server listening on :50051
```

## Log-After-Execute Design

VecDB logs statements **after** successful execution, not before. This is different from traditional databases that log before execution for crash recovery with rollback.

The tradeoff:
- **If the process crashes mid-mutation**, the un-logged statement is lost. State on restart is consistent up to the last logged statement.
- **Failed statements** (parse errors, constraint violations, missing tables) are never logged, so the WAL stays clean.
- **No rollback logic needed** since every statement in the WAL is known to have succeeded.

## Resetting the WAL

To start fresh, stop the server and delete the WAL file:

```bash
./waldo server stop
rm ~/.waldo/data/wal.log
./waldo server start
```

## Inspecting the WAL

The WAL is a plain text file. You can inspect it directly:

```bash
cat ~/.waldo/data/wal.log     # view all statements
wc -l ~/.waldo/data/wal.log   # count statements
tail -5 ~/.waldo/data/wal.log # last 5 mutations
```
