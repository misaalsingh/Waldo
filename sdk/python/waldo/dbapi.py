"""PEP 249 DB-API 2.0 interface for Waldo.

Usage:
    import waldo.dbapi as dbapi
    conn = dbapi.connect("localhost", 50051)
    cur = conn.cursor()
    cur.execute("SELECT * FROM users")
    rows = cur.fetchall()
    cur.close()
    conn.close()
"""

from __future__ import annotations

import datetime
import re
from typing import Any, Optional, Sequence

from .client import WaldoClient
from ._parse import parse_result

# ---------------------------------------------------------------------------
# Module-level DB-API constants
# ---------------------------------------------------------------------------

apilevel = "2.0"
threadsafety = 1  # threads may share the module but not connections
paramstyle = "named"  # :name style parameters

# ---------------------------------------------------------------------------
# PEP 249 exception hierarchy
# ---------------------------------------------------------------------------


class Error(Exception):
    """Base DB-API error."""


class DatabaseError(Error):
    """Error related to the database itself."""


class OperationalError(DatabaseError):
    """Error related to database operation (connection lost, etc.)."""


class ProgrammingError(DatabaseError):
    """Error related to programming (bad SQL, wrong params, etc.)."""


class InterfaceError(Error):
    """Error related to the database interface, not the database."""


class IntegrityError(DatabaseError):
    """Error related to relational integrity (constraint violation, etc.)."""


class NotSupportedError(DatabaseError):
    """Operation not supported by the database."""


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def _bind_params(sql: str, params: dict[str, Any] | None) -> str:
    """Substitute :name placeholders with literal SQL values."""
    if not params:
        return sql

    def _quote(value: Any) -> str:
        if value is None:
            return "NULL"
        if isinstance(value, bool):
            return "1" if value else "0"
        if isinstance(value, int):
            return str(value)
        if isinstance(value, float):
            return str(value)
        if isinstance(value, datetime.datetime):
            return "'" + value.strftime("%Y-%m-%d %H:%M:%S") + "'"
        if isinstance(value, datetime.date):
            return "'" + value.strftime("%Y-%m-%d") + "'"
        # str — escape single quotes
        escaped = str(value).replace("'", "''")
        return "'" + escaped + "'"

    def _replacer(match: re.Match) -> str:
        name = match.group(1)
        if name not in params:
            raise ProgrammingError(f"Missing parameter: {name}")
        return _quote(params[name])

    return re.sub(r":([a-zA-Z_]\w*)", _replacer, sql)


_ROWCOUNT_RE = re.compile(r"(\d+)\s+row")


def _parse_rowcount(result: str) -> int:
    """Extract affected row count from Waldo's DML result messages.

    Examples:
        "Inserted 1 row(s) into 'users'" → 1
        "Updated 3 row(s) in 'users'"    → 3
        "Deleted 2 row(s) from 'users'"   → 2
    """
    m = _ROWCOUNT_RE.search(result)
    return int(m.group(1)) if m else -1


# ---------------------------------------------------------------------------
# Connection
# ---------------------------------------------------------------------------

class Connection:
    """DB-API 2.0 Connection wrapping a WaldoClient."""

    def __init__(self, host: str, port: int, username: str | None = None,
                 password: str | None = None):
        addr = f"{host}:{port}"
        self._client = WaldoClient(addr, username=username, password=password)
        self._closed = False

    def cursor(self) -> "Cursor":
        if self._closed:
            raise InterfaceError("Connection is closed")
        return Cursor(self._client)

    def commit(self) -> None:
        """No-op — Waldo has no transactions."""

    def rollback(self) -> None:
        """No-op — Waldo has no transactions."""

    def close(self) -> None:
        if not self._closed:
            self._client.close()
            self._closed = True

    def __enter__(self) -> "Connection":
        return self

    def __exit__(self, exc_type, exc_val, exc_tb):
        self.close()
        return False


# ---------------------------------------------------------------------------
# Cursor
# ---------------------------------------------------------------------------

class Cursor:
    """DB-API 2.0 Cursor."""

    def __init__(self, client: WaldoClient):
        self._client = client
        self.description: Optional[list[tuple]] = None
        self.rowcount: int = -1
        self._rows: list[tuple] = []
        self._pos: int = 0
        self.arraysize: int = 1
        self._closed = False

    def execute(self, operation: str, parameters: dict[str, Any] | None = None) -> None:
        if self._closed:
            raise InterfaceError("Cursor is closed")

        sql = _bind_params(operation, parameters)

        try:
            result = self._client.execute(sql)
        except Exception as exc:
            raise DatabaseError(str(exc)) from exc

        # Reset state
        self._rows = []
        self._pos = 0
        self.description = None
        self.rowcount = -1

        sql_upper = sql.strip().upper()

        if sql_upper.startswith("SELECT") or sql_upper.startswith("SHOW") or sql_upper.startswith("DESCRIBE"):
            self._handle_select(result)
        else:
            self.rowcount = _parse_rowcount(result)

    def _handle_select(self, result: str) -> None:
        """Parse a pipe-delimited SELECT result into rows and description."""
        rows_dicts = parse_result(result)
        if not rows_dicts:
            # Could be an empty result set — try to parse just headers
            lines = result.strip().split("\n")
            if len(lines) >= 2 and "|" in lines[0]:
                headers = [h.strip() for h in lines[0].split("|")]
                self.description = [
                    (name, None, None, None, None, None, None)
                    for name in headers
                ]
            self._rows = []
            self.rowcount = 0
            return

        # Build description from column names
        columns = list(rows_dicts[0].keys())
        self.description = [
            (name, None, None, None, None, None, None)
            for name in columns
        ]

        # Convert dicts to tuples
        self._rows = [tuple(row[c] for c in columns) for row in rows_dicts]
        self.rowcount = len(self._rows)

    def fetchone(self) -> tuple | None:
        if self._closed:
            raise InterfaceError("Cursor is closed")
        if self._pos >= len(self._rows):
            return None
        row = self._rows[self._pos]
        self._pos += 1
        return row

    def fetchall(self) -> list[tuple]:
        if self._closed:
            raise InterfaceError("Cursor is closed")
        rows = self._rows[self._pos:]
        self._pos = len(self._rows)
        return rows

    def fetchmany(self, size: int | None = None) -> list[tuple]:
        if self._closed:
            raise InterfaceError("Cursor is closed")
        if size is None:
            size = self.arraysize
        end = min(self._pos + size, len(self._rows))
        rows = self._rows[self._pos:end]
        self._pos = end
        return rows

    def close(self) -> None:
        self._closed = True
        self._rows = []
        self.description = None

    def __iter__(self):
        return self

    def __next__(self):
        row = self.fetchone()
        if row is None:
            raise StopIteration
        return row


# ---------------------------------------------------------------------------
# Module-level connect()
# ---------------------------------------------------------------------------

def connect(host: str = "localhost", port: int = 50051,
            username: str | None = None, password: str | None = None) -> Connection:
    """Create a DB-API 2.0 connection to a Waldo server."""
    return Connection(host, port, username=username, password=password)
