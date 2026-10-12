# Authentication & TLS

## User management

Waldo uses bcrypt-hashed credentials stored in `~/.waldo/users.yaml`.

### Create a user

```bash
./waldo user create alice
# Prompts for password (hidden input)
```

### List users

```bash
./waldo user list
```

### Delete a user

```bash
./waldo user delete alice
```

## How authentication works

- **No users configured** — the server allows all connections without auth
- **One or more users exist** — the server requires valid credentials on every gRPC request

Credentials are sent as gRPC metadata with each request. The server verifies the password against the stored bcrypt hash.

### users.yaml format

```yaml
users:
  - username: alice
    password_hash: $2a$10$...
  - username: bob
    password_hash: $2a$10$...
```

This file is created automatically by `waldo user create`. The path can be overridden with the `WALDO_USERS_PATH` environment variable.

## Connecting with auth

### CLI

The CLI prompts for username and password when auth is enabled:

```bash
./waldo cli
# Username: alice
# Password: ****
```

### Go SDK

```go
// Auth is sent via gRPC metadata
client, _ := sdk.Connect("localhost:50051")
```

### Python SDK

```python
from waldo import WaldoClient

client = WaldoClient("localhost:50051", username="alice", password="secret")
```

### DB-API

```python
import waldo.dbapi as dbapi

conn = dbapi.connect(host="localhost", port=50051, username="alice", password="secret")
```

## TLS

Encrypt gRPC connections with TLS certificates.

### Server-side setup

Provide a certificate and private key:

```bash
./waldo config set tls-cert /path/to/server.crt
./waldo config set tls-key /path/to/server.key
```

Or use environment variables:

```bash
export VECDB_TLS_CERT=/path/to/server.crt
export VECDB_TLS_KEY=/path/to/server.key
./waldo server start
```

When both `tls-cert` and `tls-key` are set, the server serves gRPC over TLS.

### Client-side setup

Clients need the CA certificate to verify the server.

**CLI:**

The CLI reads TLS config from `~/.waldo/config.yaml` automatically.

**Go SDK:**

```go
client, _ := sdk.ConnectWithTLS("localhost:50051", "/path/to/ca.crt")
```

**Python SDK:**

```python
client = WaldoClient("localhost:50051", tls_cert="/path/to/ca.crt")
```

### Self-signed certificates

For development, generate a self-signed certificate:

```bash
openssl req -x509 -newkey rsa:4096 -keyout server.key -out server.crt \
    -days 365 -nodes -subj '/CN=localhost'
```

Then configure the server:

```bash
./waldo config set tls-cert ./server.crt
./waldo config set tls-key ./server.key
```

And connect with the cert:

```bash
# Python
client = WaldoClient("localhost:50051", tls_cert="./server.crt")
```

## Environment variables

| Variable | Description |
|----------|-------------|
| `VECDB_TLS_CERT` | TLS certificate file path |
| `VECDB_TLS_KEY` | TLS private key file path |
| `WALDO_USERS_PATH` | Custom path to `users.yaml` |
