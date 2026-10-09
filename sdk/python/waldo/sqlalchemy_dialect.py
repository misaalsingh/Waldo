"""SQLAlchemy dialect for Waldo.

Register via entry point so that ``create_engine("waldo://host:port")`` works.
"""

from __future__ import annotations

import re
from typing import Any

from sqlalchemy import types as sa_types
from sqlalchemy.engine import default

from . import dbapi as waldo_dbapi


# ---------------------------------------------------------------------------
# Type helpers
# ---------------------------------------------------------------------------

_VARCHAR_RE = re.compile(r"VARCHAR\((\d+)\)", re.IGNORECASE)

_TYPE_MAP: dict[str, type[sa_types.TypeEngine]] = {
    "INT": sa_types.Integer,
    "INTEGER": sa_types.Integer,
    "TEXT": sa_types.Text,
    "FLOAT": sa_types.Float,
    "DATE": sa_types.Date,
    "TIMESTAMP": sa_types.DateTime,
}


def _resolve_type(type_str: str) -> sa_types.TypeEngine:
    """Map a Waldo type string to a SQLAlchemy type instance."""
    upper = type_str.upper().strip()

    # VARCHAR(n)
    m = _VARCHAR_RE.match(upper)
    if m:
        return sa_types.String(int(m.group(1)))

    # TEXT EMBED — treat as Text
    if upper.startswith("TEXT"):
        return sa_types.Text()

    cls = _TYPE_MAP.get(upper)
    if cls is not None:
        return cls()

    # Fallback
    return sa_types.NullType()


# ---------------------------------------------------------------------------
# DESCRIBE parser
# ---------------------------------------------------------------------------

_DESCRIBE_RE = re.compile(
    r"^\s+"            # leading whitespace
    r"(\S+)"           # column name
    r"\s+"             # separator
    r"(\S+(?:\(\d+\))?(?:\s+EMBED)?)"  # type (e.g. INT, VARCHAR(50), TEXT EMBED)
    r"(.*)?$"          # rest: modifiers like AUTO_INCREMENT, NOT NULL
)


def _parse_describe(result: str, table_name: str) -> list[dict[str, Any]]:
    """Parse DESCRIBE output into column dicts for SQLAlchemy reflection."""
    columns: list[dict[str, Any]] = []
    for line in result.strip().split("\n"):
        m = _DESCRIBE_RE.match(line)
        if not m:
            continue
        name = m.group(1)
        raw_type = m.group(2)
        modifiers = (m.group(3) or "").strip()

        # Check for NOT NULL in modifiers
        nullable = "NOT NULL" not in modifiers.upper()
        autoincrement = "AUTO_INCREMENT" in modifiers.upper()

        # If the type token is just the first word but EMBED follows in modifiers
        if "EMBED" in modifiers.upper() and "EMBED" not in raw_type.upper():
            raw_type = raw_type + " EMBED"

        columns.append({
            "name": name,
            "type": _resolve_type(raw_type),
            "nullable": nullable,
            "default": None,
            "autoincrement": autoincrement,
        })
    return columns


# ---------------------------------------------------------------------------
# SHOW TABLES parser
# ---------------------------------------------------------------------------

_TABLE_LINE_RE = re.compile(r"^\s+(\S+)\s+\((table|view)\)\s*$")


def _parse_show_tables(result: str, kind: str = "table") -> list[str]:
    """Parse SHOW TABLES output, filtering by kind ('table' or 'view')."""
    names: list[str] = []
    for line in result.strip().split("\n"):
        m = _TABLE_LINE_RE.match(line)
        if m and m.group(2) == kind:
            names.append(m.group(1))
    return names


# ---------------------------------------------------------------------------
# Dialect
# ---------------------------------------------------------------------------

class WaldoDialect(default.DefaultDialect):
    name = "waldo"
    driver = "waldo"

    # Feature flags
    supports_alter = False
    supports_sequences = False
    supports_native_boolean = False
    supports_statement_cache = True
    default_paramstyle = "named"
    implicit_returning = False
    insert_returning = False
    update_returning = False
    delete_returning = False
    postfetch_lastrowid = False

    @classmethod
    def import_dbapi(cls):
        return waldo_dbapi

    @classmethod
    def dbapi(cls):
        return waldo_dbapi

    def create_connect_args(self, url):
        """Translate a SQLAlchemy URL to dbapi.connect() kwargs."""
        kwargs: dict[str, Any] = {
            "host": url.host or "localhost",
            "port": url.port or 50051,
        }
        if url.username:
            kwargs["username"] = url.username
        if url.password:
            kwargs["password"] = url.password
        return ([], kwargs)

    def do_rollback(self, dbapi_connection):
        """No-op — Waldo has no transactions."""

    # ------------------------------------------------------------------
    # Reflection
    # ------------------------------------------------------------------

    def _raw_execute(self, connection, sql: str) -> str:
        """Execute SQL via the raw DBAPI connection and return the result string.

        Used for SHOW TABLES / DESCRIBE which return custom text formats
        that don't fit SQLAlchemy's row-based result handling.
        """
        dbapi_conn = connection.connection.dbapi_connection
        cursor = dbapi_conn.cursor()
        cursor.execute(sql)
        # The raw result is stored on the client — re-execute returns it
        # Actually, we need to get the raw text. The cursor parsed it,
        # but for non-SELECT the _rows are empty and raw text is lost.
        # Better: call the client directly.
        return dbapi_conn._client.execute(sql)

    def get_table_names(self, connection, schema=None, **kw) -> list[str]:
        result = self._raw_execute(connection, "SHOW TABLES")
        return _parse_show_tables(result, kind="table")

    def get_view_names(self, connection, schema=None, **kw) -> list[str]:
        result = self._raw_execute(connection, "SHOW TABLES")
        return _parse_show_tables(result, kind="view")

    def has_table(self, connection, table_name, schema=None, **kw) -> bool:
        return table_name in self.get_table_names(connection, schema=schema)

    def get_columns(self, connection, table_name, schema=None, **kw) -> list[dict]:
        result = self._raw_execute(connection, f"DESCRIBE {table_name}")
        return _parse_describe(result, table_name)

    def get_pk_constraint(self, connection, table_name, schema=None, **kw) -> dict:
        return {"constrained_columns": [], "name": None}

    def get_foreign_keys(self, connection, table_name, schema=None, **kw) -> list:
        return []

    def get_indexes(self, connection, table_name, schema=None, **kw) -> list:
        return []

    def get_unique_constraints(self, connection, table_name, schema=None, **kw) -> list:
        return []
