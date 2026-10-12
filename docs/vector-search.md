# Vector Search

Waldo is vector-native: mark a text column with `TEXT EMBED`, and inserts automatically generate vector embeddings. Query with `SIMILAR TO` to search by meaning instead of exact match.

## How it works

1. You create a table with a `TEXT EMBED` column
2. On `INSERT`, the server sends the text to an embedding model and stores the resulting vector alongside the row
3. `SIMILAR TO` queries embed the search text and find the closest vectors

The SQL you write stays standard — the server handles all embedding and rewriting transparently.

## Quick example

```sql
CREATE TABLE docs (id INT, content TEXT EMBED);

INSERT INTO docs VALUES (1, 'The quick brown fox jumps over the lazy dog');
INSERT INTO docs VALUES (2, 'A fast orange cat leaps across the sleepy hound');
INSERT INTO docs VALUES (3, 'Database indexing improves query performance');

-- Semantic search
SELECT * FROM docs WHERE content SIMILAR TO 'animals jumping' LIMIT 5;
```

## Setting up embeddings

You need an embedding model configured before `TEXT EMBED` columns will work.

### Option 1: OpenAI API key (quickest)

```bash
./waldo config set api-key sk-...
```

This uses `text-embedding-3-small` (1536 dimensions) by default.

### Option 2: Model registry

Register any supported model with full control over provider, model ID, and dimensions.

```bash
./waldo model register
```

The command prompts interactively for:
- **Name** — a label for this model (e.g. `openai-large`)
- **Provider** — `openai` or `ollama`
- **Model ID** — the provider's model name (e.g. `text-embedding-3-large`)
- **Dimensions** — vector size (e.g. 3072)
- **API key** — for OpenAI models
- **Endpoint** — for Ollama models (e.g. `http://localhost:11434`)

### Option 3: Ollama (local embeddings)

Run Ollama locally, then register it:

```bash
# Start Ollama with an embedding model
ollama pull nomic-embed-text

# Register in Waldo
./waldo model register
# Provider: ollama
# Model: nomic-embed-text
# Dimensions: 768
# Endpoint: http://localhost:11434
```

## Model registry

### Managing models

```bash
# List registered models
./waldo model list

# Set the default model
./waldo model default openai-small

# Remove a model
./waldo model remove old-model
```

### models.yaml format

Models are stored in `~/.waldo/models.yaml`:

```yaml
models:
  - name: openai-small
    provider: openai
    model: text-embedding-3-small
    dimensions: 1536
    api-key: sk-...
  - name: ollama-local
    provider: ollama
    model: nomic-embed-text
    dimensions: 768
    endpoint: http://localhost:11434
default: openai-small
```

The `default` field determines which model is used for `TEXT EMBED` columns. If no models are registered but an API key is set via `waldo config set api-key`, the server falls back to OpenAI `text-embedding-3-small`.

## SQL reference

### CREATE TABLE with TEXT EMBED

```sql
CREATE TABLE articles (
    id INT PRIMARY KEY AUTO_INCREMENT,
    title TEXT,
    body TEXT EMBED
);
```

Only one `TEXT EMBED` column per table.

### INSERT (auto-embeds)

```sql
INSERT INTO articles (title, body) VALUES ('Intro to SQL', 'SQL is a language for querying databases...');
```

The server embeds the `body` value before storing the row. The original text is preserved alongside its vector.

### SIMILAR TO query

```sql
SELECT title, body FROM articles
WHERE body SIMILAR TO 'how to query data'
LIMIT 10;
```

Returns rows ordered by semantic similarity to the search text.

## Environment variables

| Variable | Description |
|----------|-------------|
| `VECDB_OPENAI_API_KEY` | OpenAI API key (overrides config) |
| `WALDO_MODELS_PATH` | Custom path to `models.yaml` |
