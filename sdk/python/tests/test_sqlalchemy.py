"""Tests for waldo.sqlalchemy_dialect — SQLAlchemy dialect for Waldo."""

from unittest.mock import MagicMock, patch

import pytest
from sqlalchemy import create_engine, inspect, text, types as sa_types

from waldo.sqlalchemy_dialect import (
    WaldoDialect,
    _parse_describe,
    _parse_show_tables,
    _resolve_type,
)


# ---------------------------------------------------------------------------
# Type resolution
# ---------------------------------------------------------------------------

class TestResolveType:
    def test_int(self):
        assert isinstance(_resolve_type("INT"), sa_types.Integer)

    def test_integer(self):
        assert isinstance(_resolve_type("INTEGER"), sa_types.Integer)

    def test_text(self):
        assert isinstance(_resolve_type("TEXT"), sa_types.Text)

    def test_text_embed(self):
        assert isinstance(_resolve_type("TEXT EMBED"), sa_types.Text)

    def test_float(self):
        assert isinstance(_resolve_type("FLOAT"), sa_types.Float)

    def test_date(self):
        assert isinstance(_resolve_type("DATE"), sa_types.Date)

    def test_timestamp(self):
        assert isinstance(_resolve_type("TIMESTAMP"), sa_types.DateTime)

    def test_varchar(self):
        t = _resolve_type("VARCHAR(255)")
        assert isinstance(t, sa_types.String)
        assert t.length == 255

    def test_unknown_fallback(self):
        assert isinstance(_resolve_type("BLOB"), sa_types.NullType)


# ---------------------------------------------------------------------------
# SHOW TABLES parser
# ---------------------------------------------------------------------------

class TestParseShowTables:
    SHOW_OUTPUT = (
        "Tables:\n"
        "  users (table)\n"
        "  posts (table)\n"
        "  my_view (view)\n"
    )

    def test_tables_only(self):
        names = _parse_show_tables(self.SHOW_OUTPUT, kind="table")
        assert names == ["users", "posts"]

    def test_views_only(self):
        names = _parse_show_tables(self.SHOW_OUTPUT, kind="view")
        assert names == ["my_view"]

    def test_empty_output(self):
        assert _parse_show_tables("Tables:\n", kind="table") == []


# ---------------------------------------------------------------------------
# DESCRIBE parser
# ---------------------------------------------------------------------------

class TestParseDescribe:
    DESCRIBE_OUTPUT = (
        "Table 'users':\n"
        "  id INT AUTO_INCREMENT\n"
        "  name TEXT\n"
        "  email VARCHAR(255) NOT NULL\n"
        "  age INT NOT NULL\n"
        "  bio TEXT EMBED\n"
    )

    def test_column_count(self):
        cols = _parse_describe(self.DESCRIBE_OUTPUT, "users")
        assert len(cols) == 5

    def test_column_names(self):
        cols = _parse_describe(self.DESCRIBE_OUTPUT, "users")
        assert [c["name"] for c in cols] == ["id", "name", "email", "age", "bio"]

    def test_types(self):
        cols = _parse_describe(self.DESCRIBE_OUTPUT, "users")
        assert isinstance(cols[0]["type"], sa_types.Integer)   # INT
        assert isinstance(cols[1]["type"], sa_types.Text)      # TEXT
        assert isinstance(cols[2]["type"], sa_types.String)    # VARCHAR(255)
        assert isinstance(cols[3]["type"], sa_types.Integer)   # INT
        assert isinstance(cols[4]["type"], sa_types.Text)      # TEXT EMBED

    def test_nullable(self):
        cols = _parse_describe(self.DESCRIBE_OUTPUT, "users")
        assert cols[0]["nullable"] is True   # id — no NOT NULL
        assert cols[1]["nullable"] is True   # name
        assert cols[2]["nullable"] is False  # email — NOT NULL
        assert cols[3]["nullable"] is False  # age — NOT NULL

    def test_autoincrement(self):
        cols = _parse_describe(self.DESCRIBE_OUTPUT, "users")
        assert cols[0]["autoincrement"] is True
        assert cols[1]["autoincrement"] is False


# ---------------------------------------------------------------------------
# Dialect URL parsing
# ---------------------------------------------------------------------------

class TestDialectURL:
    @patch("waldo.dbapi.WaldoClient")
    def test_default_url(self, mock_client_cls):
        engine = create_engine("waldo://localhost:50051")
        assert engine.dialect.name == "waldo"

    @patch("waldo.dbapi.WaldoClient")
    def test_url_with_auth(self, mock_client_cls):
        engine = create_engine("waldo://user:pass@myhost:9999")
        dialect = engine.dialect
        _, kwargs = dialect.create_connect_args(engine.url)
        assert kwargs["host"] == "myhost"
        assert kwargs["port"] == 9999
        assert kwargs["username"] == "user"
        assert kwargs["password"] == "pass"


# ---------------------------------------------------------------------------
# Dialect execution (mocked)
# ---------------------------------------------------------------------------

class TestDialectExecution:
    @patch("waldo.dbapi.WaldoClient")
    def test_select_returns_rows(self, mock_client_cls):
        mock_client = mock_client_cls.return_value
        mock_client.execute.return_value = (
            "id | name\n"
            "---+-----\n"
            "1  | Alice\n"
            "(1 rows)"
        )

        engine = create_engine("waldo://localhost:50051")
        with engine.connect() as conn:
            result = conn.execute(text("SELECT * FROM users"))
            rows = result.fetchall()
            assert len(rows) == 1
            assert rows[0] == ("1", "Alice")

    @patch("waldo.dbapi.WaldoClient")
    def test_param_binding(self, mock_client_cls):
        mock_client = mock_client_cls.return_value
        mock_client.execute.return_value = (
            "id | name\n"
            "---+-----\n"
            "1  | Alice\n"
            "(1 rows)"
        )

        engine = create_engine("waldo://localhost:50051")
        with engine.connect() as conn:
            conn.execute(text("SELECT * FROM users WHERE id = :id"), {"id": 1})
            # The bound SQL should have 1 substituted in
            call_args = mock_client.execute.call_args[0][0]
            assert ":id" not in call_args
            assert "1" in call_args


# ---------------------------------------------------------------------------
# Reflection (mocked)
# ---------------------------------------------------------------------------

class TestDialectReflection:
    @patch("waldo.dbapi.WaldoClient")
    def test_get_table_names(self, mock_client_cls):
        mock_client = mock_client_cls.return_value
        mock_client.execute.return_value = (
            "Tables:\n"
            "  users (table)\n"
            "  posts (table)\n"
            "  my_view (view)\n"
        )

        engine = create_engine("waldo://localhost:50051")
        with engine.connect() as conn:
            names = inspect(conn).get_table_names()
        assert names == ["users", "posts"]

    @patch("waldo.dbapi.WaldoClient")
    def test_get_view_names(self, mock_client_cls):
        mock_client = mock_client_cls.return_value
        mock_client.execute.return_value = (
            "Tables:\n"
            "  users (table)\n"
            "  my_view (view)\n"
        )

        engine = create_engine("waldo://localhost:50051")
        with engine.connect() as conn:
            names = inspect(conn).get_view_names()
        assert names == ["my_view"]

    @patch("waldo.dbapi.WaldoClient")
    def test_has_table(self, mock_client_cls):
        mock_client = mock_client_cls.return_value
        mock_client.execute.return_value = (
            "Tables:\n"
            "  users (table)\n"
        )

        engine = create_engine("waldo://localhost:50051")
        with engine.connect() as conn:
            assert inspect(conn).has_table("users") is True
            assert inspect(conn).has_table("nonexistent") is False

    @patch("waldo.dbapi.WaldoClient")
    def test_get_columns(self, mock_client_cls):
        mock_client = mock_client_cls.return_value

        def side_effect(sql):
            if sql.startswith("SHOW"):
                return "Tables:\n  users (table)\n"
            if sql.startswith("DESCRIBE"):
                return (
                    "Table 'users':\n"
                    "  id INT AUTO_INCREMENT\n"
                    "  name TEXT\n"
                    "  age INT NOT NULL\n"
                )
            return ""

        mock_client.execute.side_effect = side_effect

        engine = create_engine("waldo://localhost:50051")
        with engine.connect() as conn:
            cols = inspect(conn).get_columns("users")

        assert len(cols) == 3
        assert cols[0]["name"] == "id"
        assert isinstance(cols[0]["type"], sa_types.Integer)
        assert cols[0]["autoincrement"] is True
        assert cols[2]["name"] == "age"
        assert cols[2]["nullable"] is False
