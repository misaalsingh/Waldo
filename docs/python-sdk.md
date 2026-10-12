# Python SDK

The `waldo-db` Python package provides a gRPC client, DB-API 2.0 interface, and adapters for LangChain, LlamaIndex, and SQLAlchemy.

## Install

```bash
pip install waldo-db
```

Optional extras:

```bash
pip install waldo-db[langchain]      # LangChain vector store
pip install waldo-db[llamaindex]     # LlamaIndex vector store
pip install waldo-db[sqlalchemy]     # SQLAlchemy dialect
```

Requires Python 3.9+.

## WaldoClient

The core client for executing SQL over gRPC.

```python
from waldo import WaldoClient

# Basic connection
client = WaldoClient("localhost:50051")
result = client.execute("SELECT * FROM users")
print(result)
client.close()

# Context manager
with WaldoClient("localhost:50051") as client:
    client.execute("CREATE TABLE test (id INT, name TEXT)")
    client.execute("INSERT INTO test VALUES (1, 'hello')")
    print(client.execute("SELECT * FROM test"))
```

### With authentication

```python
client = WaldoClient("localhost:50051", username="alice", password="secret")
```

### With TLS

```python
client = WaldoClient("localhost:50051", tls_cert="/path/to/ca.crt")
```

### Error handling

```python
from waldo import WaldoClient, WaldoError

try:
    client.execute("SELECT * FROM nonexistent")
except WaldoError as e:
    print(f"Query failed: {e}")
```

## DB-API 2.0

PEP 249-compliant interface for standard Python database access.

```python
import waldo.dbapi as dbapi

conn = dbapi.connect(host="localhost", port=50051)
cur = conn.cursor()

cur.execute("SELECT * FROM users WHERE age > :age", {"age": 25})
rows = cur.fetchall()  # list of dicts
for row in rows:
    print(row["name"], row["age"])

cur.close()
conn.close()
```

### With authentication

```python
conn = dbapi.connect(
    host="localhost",
    port=50051,
    username="alice",
    password="secret"
)
```

### Exceptions

The DB-API module provides PEP 249 exceptions:

- `Error` — base exception
- `DatabaseError` — errors from the database
- `OperationalError` — connection or operational issues
- `ProgrammingError` — SQL syntax errors
- `InterfaceError` — interface-level errors
- `IntegrityError` — constraint violations
- `NotSupportedError` — unsupported operations

## LangChain

Vector store adapter for LangChain. Embeddings are generated server-side — no local embedding model needed.

```bash
pip install waldo-db[langchain]
```

```python
from waldo import WaldoClient
from waldo.langchain import WaldoVectorStore

client = WaldoClient("localhost:50051")
store = WaldoVectorStore(collection="documents", client=client)

# Add documents
store.add_texts(
    ["First document", "Second document"],
    metadatas=[{"source": "a"}, {"source": "b"}]
)

# Similarity search
docs = store.similarity_search("find related content", k=4)
for doc in docs:
    print(doc.page_content, doc.metadata)
```

The adapter auto-creates a collection table with columns `id INT AUTO_INCREMENT`, `content TEXT EMBED`, and `metadata_json TEXT`.

## LlamaIndex

Vector store adapter for LlamaIndex.

```bash
pip install waldo-db[llamaindex]
```

```python
from waldo import WaldoClient
from waldo.llamaindex import WaldoVectorStore

client = WaldoClient("localhost:50051")
store = WaldoVectorStore(collection="documents", client=client)

# Add nodes
store.add(nodes)

# Query
results = store.query(query)
```

## SQLAlchemy

SQLAlchemy dialect for using Waldo with the SQLAlchemy ORM and expression language.

```bash
pip install waldo-db[sqlalchemy]
```

```python
from sqlalchemy import create_engine, text

engine = create_engine("waldo://localhost:50051/db")

with engine.connect() as conn:
    result = conn.execute(text("SELECT * FROM users"))
    for row in result:
        print(row)
```

### Table reflection

```python
from sqlalchemy import MetaData

metadata = MetaData()
metadata.reflect(bind=engine)

users = metadata.tables["users"]
print(users.columns.keys())
```

### Type mapping

| Waldo type | SQLAlchemy type |
|------------|-----------------|
| INT | `Integer` |
| TEXT | `Text` |
| FLOAT | `Float` |
| DATE | `Date` |
| TIMESTAMP | `DateTime` |
| VARCHAR(n) | `String(n)` |
