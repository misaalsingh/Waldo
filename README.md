# Waldo

A vector-native SQL database engine built from scratch in C++ and Go.

## What is this

I built a SQL database engine from the ground up — lexer, parser, query executor, vector index, the whole thing — in C++ (learning it along the way) with a Go API layer on top. It stores structured and unstructured data together, auto-embeds text columns via OpenAI, and lets you run semantic similarity searches using plain SQL. No special vector syntax, no separate vector store — just SQL.

## Features

**SQL Engine** — Hand-written lexer and parser, AST-based query executor. Supports SELECT, INSERT, UPDATE, DELETE, JOINs, GROUP BY with aggregates, ORDER BY, LIMIT, subqueries, and views.

**Vector-Native Mode** — Mark a column as `TEXT EMBED` and inserts automatically generate vector embeddings. Query with `SIMILAR TO 'some text'` to search by meaning, not exact match.

**Persistence** — Write-ahead log (WAL) ensures data survives server restarts. Mutations are logged and replayed on startup.

**Authentication** — bcrypt-hashed user management. When users exist, the server enforces auth over gRPC.

**gRPC API + Go SDK** — Protobuf-defined API. The Go SDK wraps it for programmatic access.

**Docker Deployment** — Multi-stage Dockerfile and docker-compose for single-command deployment.

**Interactive CLI** — psql-style REPL that connects to the server over gRPC.

## Architecture

```
┌─────────┐     gRPC      ┌────────────┐     CGo      ┌──────────────┐
│  Client  │ ──────────── │  Go Server  │ ──────────── │  C++ Engine  │
│ CLI / SDK│              │  API Layer  │              │ Lexer/Parser │
└─────────┘              │  Auth / WAL │              │  Executor    │
                          └────────────┘              │ Vector Index │
                                                      └──────────────┘
```

## Quick Start

### Build

```bash
# C++ engine
cd build && cmake .. && make -j4 && cd ..

# Waldo binary
go build -o waldo ./cmd/waldo
```

### Run

```bash
# Start the server
./waldo server start

# Connect
./waldo cli

# Query
CREATE TABLE users (id INT, name TEXT, age INT);
INSERT INTO users VALUES (1, 'Alice', 30);
SELECT * FROM users WHERE age > 20;
```

### Docker

```bash
docker compose up
```

### Vector Search

```bash
./waldo config set api-key sk-...
```

```sql
CREATE TABLE docs (id INT, content TEXT EMBED);
INSERT INTO docs VALUES (1, 'The quick brown fox jumps over the lazy dog');
SELECT * FROM docs WHERE content SIMILAR TO 'animals jumping';
```

## Supported SQL

| Category | Statements |
|---|---|
| DDL | `CREATE TABLE`, `DROP TABLE`, `CREATE VIEW`, `DROP VIEW` |
| DML | `INSERT`, `SELECT`, `UPDATE`, `DELETE` |
| Queries | `WHERE`, `JOIN`, `ORDER BY`, `GROUP BY`, `LIMIT`, subqueries |
| Aggregates | `COUNT`, `SUM`, `AVG`, `MIN`, `MAX` |
| Vector | `SIMILAR TO` (semantic similarity search) |
| Utility | `SHOW TABLES`, `DESCRIBE` |

## Tech Stack

- **C++20** — database engine (lexer, parser, executor, vector index, SIMD distance kernels)
- **Go** — gRPC server, WAL, auth, CLI, SDK
- **gRPC / Protobuf** — client-server protocol
- **OpenAI API** — embedding generation for vector-native mode

## Project Structure

```
VecDB/
├── src/            # C++ engine source
├── include/        # C++ headers
├── api/            # CGo bridge between Go and C++
├── server/         # Go gRPC server
├── cmd/
│   ├── waldo/      # CLI binary (server, config, auth, REPL)
│   └── cli/        # Standalone CLI client
├── sdk/            # Go client SDK
├── proto/          # Protobuf definitions
├── tests/          # C++ tests
├── docs/           # Documentation
├── Dockerfile      # Multi-stage build
└── docker-compose.yml
```
