# Getting Started with VecDB

VecDB is a vector-native SQL database. It stores structured and unstructured data together, auto-embeds text columns, and lets you query semantically using standard SQL.

## Prerequisites

- **C++20 compiler** (clang++ or g++)
- **CMake 3.20+**
- **Go 1.21+**
- **OpenAI API key** (optional, for vector-native features)

## Build

```bash
# Build the C++ engine
cd VecDB/build
cmake ..
make -j4

# Build the waldo CLI
cd VecDB
go build -o waldo ./cmd/waldo
```

## Quick Start

### 1. Start the server

```bash
# Foreground
./waldo server start

# Background (daemon mode)
./waldo server start -d
```

### 2. Connect with the CLI

```bash
./waldo cli
```

### 3. Run SQL

```sql
CREATE TABLE users (id INT, name TEXT, age INT);
INSERT INTO users VALUES (1, 'Alice', 30);
INSERT INTO users VALUES (2, 'Bob', 25);
SELECT * FROM users WHERE age > 20;
```

### 4. Stop the server

```bash
./waldo server stop
```

## Configuration

```bash
# Set the server port
./waldo config set port 8080

# Set the OpenAI API key (enables vector-native features)
./waldo config set api-key sk-...

# View all config
./waldo config list
```

Config is stored in `~/.waldo/config.yaml`.

## Vector-Native Features

When an OpenAI API key is configured, VecDB can auto-embed text columns and run semantic queries.

```sql
-- Create a table with an auto-embedded text column
CREATE TABLE docs (id INT, content TEXT EMBED);

-- Inserts automatically generate embeddings
INSERT INTO docs VALUES (1, 'The quick brown fox jumps over the lazy dog');
INSERT INTO docs VALUES (2, 'A cat sat on the mat');

-- Semantic search using natural language
SELECT * FROM docs WHERE content SIMILAR TO 'animals jumping';
```

## User Authentication

```bash
# Add a user
./waldo user add alice

# List users
./waldo user list

# Remove a user
./waldo user remove alice
```

When users exist, the server requires authentication. Pass credentials via the CLI or SDK.

## Data Persistence

VecDB uses a Write-Ahead Log (WAL) to persist data across server restarts. See [wal.md](wal.md) for details.

## Supported SQL

| Statement | Example |
|---|---|
| CREATE TABLE | `CREATE TABLE t (id INT, name TEXT);` |
| DROP TABLE | `DROP TABLE t;` |
| INSERT | `INSERT INTO t VALUES (1, 'hello');` |
| SELECT | `SELECT * FROM t WHERE id > 0;` |
| UPDATE | `UPDATE t SET name = 'world' WHERE id = 1;` |
| DELETE | `DELETE FROM t WHERE id = 1;` |
| JOIN | `SELECT * FROM a JOIN b ON a.id = b.aid;` |
| ORDER BY | `SELECT * FROM t ORDER BY id DESC;` |
| GROUP BY | `SELECT age, COUNT(*) FROM t GROUP BY age;` |
| LIMIT | `SELECT * FROM t LIMIT 10;` |
| SHOW TABLES | `SHOW TABLES;` |
| DESCRIBE | `DESCRIBE t;` |
| SIMILAR TO | `SELECT * FROM t WHERE col SIMILAR TO 'text';` |

Aggregate functions: `COUNT`, `SUM`, `AVG`, `MIN`, `MAX`.


Test queries via CLI:                                                                          │
│ SELECT * FROM INFORMATION_SCHEMA.TABLES;                                                       │
│ SELECT table_name FROM INFORMATION_SCHEMA.TABLES WHERE table_type = 'BASE TABLE';              │
│ SELECT table_name FROM INFORMATION_SCHEMA.TABLES WHERE table_type = 'VIEW';                    │
│ SELECT column_name, data_type, is_nullable FROM INFORMATION_SCHEMA.COLUMNS WHERE table_name =  │
│ 'employees';                                                                                   │
│ SELECT * FROM information_schema.tables;  -- case insensitive                                  │
│ SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES;                                                │
│ SELECT * FROM INFORMATION_SCHEMA.TRIGGERS;