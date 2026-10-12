# Waldo

A vector-native SQL database engine built from scratch in C++ and Go.

## What is this

A SQL database engine built from the ground up — lexer, parser, query executor, vector index — in C++ with a Go API layer on top. It stores structured and unstructured data together, auto-embeds text columns, and lets you run semantic similarity searches using plain SQL. No special vector syntax, no separate vector store — just SQL.

## Architecture

```
┌─────────────┐     gRPC      ┌──────────────┐     CGo      ┌──────────────┐
│   Clients    │ ──────────── │  Go Server    │ ──────────── │  C++ Engine  │
│ CLI/TUI/SDK  │              │ Auth/WAL/TLS  │              │ Lexer/Parser │
└─────────────┘              │ Embeddings    │              │  Executor    │
                              └──────────────┘              │ Vector Index │
                                                            │ B-Tree Index │
                                                            └──────────────┘
```

## Quick Start

```bash
# Build the C++ engine
cd VecDB/build && cmake .. && make -j4 && cd ..

# Build the waldo binary
go build -o waldo ./cmd/waldo

# Start the server
./waldo server start

# Connect with the CLI
./waldo cli

# Run SQL
CREATE TABLE users (id INT PRIMARY KEY, name TEXT, age INT);
INSERT INTO users VALUES (1, 'Alice', 30);
SELECT * FROM users WHERE age > 20;
```

### Docker

```bash
docker compose up -d
./waldo cli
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

## Features

- **[SQL Engine](docs/sql-reference.md)** — Full SQL support: SELECT, INSERT, UPDATE, DELETE, JOINs, GROUP BY, ORDER BY, LIMIT, subqueries, views, set operations, transactions
- **[Vector-Native Mode](docs/vector-search.md)** — `TEXT EMBED` columns auto-embed on INSERT; query with `SIMILAR TO` for semantic search
- **[Model Registry](docs/vector-search.md#model-registry)** — Register OpenAI, Ollama, or custom embedding models
- **[Interactive CLI](docs/getting-started.md#connect-with-the-cli)** — psql-style REPL over gRPC
- **[Terminal UI](docs/tui.md)** — k9s-style database explorer with table browser, query editor, result grid, and live stats
- **[Python SDK](docs/python-sdk.md)** — gRPC client, DB-API 2.0, LangChain, LlamaIndex, and SQLAlchemy adapters
- **[Authentication](docs/auth.md)** — bcrypt-hashed user management with gRPC auth enforcement
- **[TLS](docs/auth.md#tls)** — Encrypted gRPC connections
- **[Persistence](docs/wal.md)** — Write-ahead log + snapshots for crash recovery
- **[B-Tree Indexes](docs/sql-reference.md#indexes)** — `CREATE INDEX` on scalar columns for faster queries
- **[Constraints](docs/sql-reference.md#constraints)** — PRIMARY KEY, NOT NULL, UNIQUE, FOREIGN KEY, CHECK, DEFAULT
- **[Transactions](docs/sql-reference.md#transactions)** — BEGIN, COMMIT, ROLLBACK
- **[Docker Deployment](docs/docker.md)** — Multi-stage Dockerfile and docker-compose
- **[Data Import](docs/sql-reference.md#data-import)** — CSV and JSON import via `waldo import`

## Tech Stack

- **C++20** — database engine (lexer, parser, executor, vector index, SIMD distance kernels)
- **Go** — gRPC server, WAL, auth, CLI, TUI, SDK
- **gRPC / Protobuf** — client-server protocol
- **OpenAI / Ollama** — embedding generation for vector-native mode

## Project Structure

```
VecDB/
├── src/              # C++ engine source
├── include/          # C++ headers
├── api/              # CGo bridge between Go and C++
├── server/           # Go gRPC server
│   ├── startup/      #   Server bootstrap + TLS
│   ├── engine/       #   C++ engine wrapper + WAL + snapshots
│   ├── auth/         #   User authentication
│   ├── embedding/    #   Model registry + embedders
│   ├── rewriter/     #   TEXT EMBED / SIMILAR TO rewriting
│   └── importer/     #   CSV/JSON data import
├── cmd/
│   ├── waldo/        # CLI binary (server, config, auth, REPL, TUI)
│   │   └── tui/      #   Terminal UI (bubbletea)
│   └── cli/          # Standalone CLI client
├── sdk/
│   ├── client.go     # Go client SDK
│   └── python/       # Python SDK (waldo-db)
├── proto/            # Protobuf definitions
├── tests/            # C++ tests
├── docs/             # Documentation
├── Dockerfile
└── docker-compose.yml
```

## Documentation

| Guide | Description |
|-------|-------------|
| [Getting Started](docs/getting-started.md) | Build, run, and first queries |
| [SQL Reference](docs/sql-reference.md) | Complete SQL syntax and features |
| [Vector Search](docs/vector-search.md) | TEXT EMBED, SIMILAR TO, model registry |
| [Terminal UI](docs/tui.md) | Interactive database explorer |
| [Python SDK](docs/python-sdk.md) | Python client, DB-API, LangChain, SQLAlchemy |
| [Authentication & TLS](docs/auth.md) | User management and encryption |
| [WAL Persistence](docs/wal.md) | Write-ahead log and snapshots |
| [Docker](docs/docker.md) | Container deployment |
