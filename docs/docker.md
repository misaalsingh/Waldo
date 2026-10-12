# Running VecDB with Docker

## Build the image

```bash
docker build -t vecdb .
```

## Run

### Basic

```bash
docker run -d -p 50051:50051 --name vecdb vecdb
```

### With persistent data

```bash
docker run -d -p 50051:50051 -v vecdb-data:/data --name vecdb vecdb
```

### With OpenAI embeddings (vector-native mode)

```bash
docker run -d -p 50051:50051 -v vecdb-data:/data \
  -e VECDB_OPENAI_API_KEY=sk-... \
  --name vecdb vecdb
```

### Using docker compose

```bash
# Set your API key (optional, only needed for vector-native mode)
export VECDB_OPENAI_API_KEY=sk-...

docker compose up -d
```

## Connect from host

Use the `waldo` CLI built locally:

```bash
./waldo cli
vecdb> CREATE TABLE test (id INT, name TEXT);
vecdb> INSERT INTO test VALUES (1, 'hello');
vecdb> SELECT * FROM test;
```

Or use the Go SDK:

```go
client, _ := sdk.Connect("localhost:50051")
```

Or the Python SDK:

```python
from waldo import WaldoClient

with WaldoClient("localhost:50051") as client:
    print(client.execute("SELECT * FROM test"))
```

See [Python SDK](python-sdk.md) for full usage.

## Verify persistence

```bash
docker restart vecdb
./waldo cli
vecdb> SELECT * FROM test;
-- row should still be there
```

## Stop and clean up

```bash
docker stop vecdb && docker rm vecdb

# Remove the data volume too (destroys all data)
docker volume rm vecdb-data
```
