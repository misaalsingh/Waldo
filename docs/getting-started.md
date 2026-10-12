# Getting Started

## Prerequisites

- **C++20 compiler** — clang++ 14+ or g++ 12+
- **CMake 3.20+**
- **Go 1.23+**
- **OpenAI API key** (optional — only needed for vector-native features)

## Build

```bash
# Build the C++ engine
cd VecDB/build
cmake ..
make -j4
cd ..

# Build the waldo binary
go build -o waldo ./cmd/waldo
```

Or use the built-in build command:

```bash
./waldo build
```

## Start the server

```bash
# Foreground
./waldo server start

# Daemon mode (background)
./waldo server start -d
```

The server listens on port 50051 by default. Data is stored in `~/.waldo/data/`.

## Connect with the CLI

```bash
./waldo cli
```

You'll get a `vecdb>` prompt. Type SQL and press Enter.

## First queries

```sql
-- Create a table
CREATE TABLE users (
    id INT PRIMARY KEY AUTO_INCREMENT,
    name TEXT NOT NULL,
    age INT
);

-- Insert rows
INSERT INTO users (name, age) VALUES ('Alice', 30);
INSERT INTO users (name, age) VALUES ('Bob', 25);
INSERT INTO users (name, age) VALUES ('Charlie', 35);

-- Query
SELECT * FROM users WHERE age > 20 ORDER BY age DESC;

-- Aggregates
SELECT AVG(age) FROM users;

-- Join
CREATE TABLE orders (id INT, user_id INT, item TEXT);
INSERT INTO orders VALUES (1, 1, 'laptop');
INSERT INTO orders VALUES (2, 2, 'keyboard');

SELECT u.name, o.item
FROM users u
JOIN orders o ON u.id = o.user_id;

-- Inspect
SHOW TABLES;
DESCRIBE users;
```

## Stop the server

```bash
./waldo server stop
```

## Configuration

Config is stored in `~/.waldo/config.yaml`.

```bash
# Set a value
./waldo config set port 8080

# Get a value
./waldo config get port

# List all config
./waldo config list
```

Common config keys:

| Key | Description | Env var |
|-----|-------------|---------|
| `port` | Server port (default: 50051) | `VECDB_PORT` |
| `api-key` | OpenAI API key | `VECDB_OPENAI_API_KEY` |
| `tls-cert` | TLS certificate path | `VECDB_TLS_CERT` |
| `tls-key` | TLS private key path | `VECDB_TLS_KEY` |

Environment variables override config file values.

## Next steps

- [SQL Reference](sql-reference.md) — full syntax for all supported SQL
- [Vector Search](vector-search.md) — auto-embed text and search by meaning
- [Terminal UI](tui.md) — interactive database explorer
- [Python SDK](python-sdk.md) — Python client, LangChain, SQLAlchemy
- [Authentication & TLS](auth.md) — user management and encrypted connections
- [WAL Persistence](wal.md) — how data survives restarts
- [Docker](docker.md) — container deployment
