"""Tests for waldo.dbapi — PEP 249 DB-API 2.0 interface."""

import datetime
from unittest.mock import MagicMock, patch

import pytest

from waldo.dbapi import (
    Connection,
    Cursor,
    DatabaseError,
    InterfaceError,
    ProgrammingError,
    _bind_params,
    _parse_rowcount,
    connect,
)


# ---------------------------------------------------------------------------
# _bind_params
# ---------------------------------------------------------------------------

class TestBindParams:
    def test_no_params(self):
        assert _bind_params("SELECT 1", None) == "SELECT 1"

    def test_empty_params(self):
        assert _bind_params("SELECT 1", {}) == "SELECT 1"

    def test_string_param(self):
        sql = _bind_params("SELECT * FROM t WHERE name = :name", {"name": "Alice"})
        assert sql == "SELECT * FROM t WHERE name = 'Alice'"

    def test_string_with_single_quote(self):
        sql = _bind_params("INSERT INTO t (v) VALUES (:v)", {"v": "it's"})
        assert sql == "INSERT INTO t (v) VALUES ('it''s')"

    def test_int_param(self):
        sql = _bind_params("SELECT * FROM t WHERE id = :id", {"id": 42})
        assert sql == "SELECT * FROM t WHERE id = 42"

    def test_float_param(self):
        sql = _bind_params("SELECT * FROM t WHERE score > :s", {"s": 3.14})
        assert sql == "SELECT * FROM t WHERE score > 3.14"

    def test_none_param(self):
        sql = _bind_params("INSERT INTO t (v) VALUES (:v)", {"v": None})
        assert sql == "INSERT INTO t (v) VALUES (NULL)"

    def test_bool_true(self):
        sql = _bind_params("SELECT * FROM t WHERE flag = :f", {"f": True})
        assert sql == "SELECT * FROM t WHERE flag = 1"

    def test_bool_false(self):
        sql = _bind_params("SELECT * FROM t WHERE flag = :f", {"f": False})
        assert sql == "SELECT * FROM t WHERE flag = 0"

    def test_date_param(self):
        d = datetime.date(2024, 3, 15)
        sql = _bind_params("SELECT * FROM t WHERE d = :d", {"d": d})
        assert sql == "SELECT * FROM t WHERE d = '2024-03-15'"

    def test_datetime_param(self):
        dt = datetime.datetime(2024, 3, 15, 10, 30, 45)
        sql = _bind_params("SELECT * FROM t WHERE ts = :ts", {"ts": dt})
        assert sql == "SELECT * FROM t WHERE ts = '2024-03-15 10:30:45'"

    def test_multiple_params(self):
        sql = _bind_params(
            "SELECT * FROM t WHERE name = :name AND age = :age",
            {"name": "Bob", "age": 25},
        )
        assert sql == "SELECT * FROM t WHERE name = 'Bob' AND age = 25"

    def test_missing_param_raises(self):
        with pytest.raises(ProgrammingError, match="Missing parameter: name"):
            _bind_params("SELECT * FROM t WHERE name = :name", {"id": 1})


# ---------------------------------------------------------------------------
# _parse_rowcount
# ---------------------------------------------------------------------------

class TestParseRowcount:
    def test_inserted(self):
        assert _parse_rowcount("Inserted 1 row(s) into 'users'") == 1

    def test_updated(self):
        assert _parse_rowcount("Updated 3 row(s) in 'users'") == 3

    def test_deleted(self):
        assert _parse_rowcount("Deleted 2 row(s) from 'users'") == 2

    def test_no_match(self):
        assert _parse_rowcount("Table created") == -1

    def test_zero_rows(self):
        assert _parse_rowcount("Updated 0 row(s) in 'users'") == 0


# ---------------------------------------------------------------------------
# Cursor
# ---------------------------------------------------------------------------

class TestCursor:
    def _make_cursor(self, execute_return: str = ""):
        client = MagicMock()
        client.execute.return_value = execute_return
        return Cursor(client), client

    def test_select_fetchall(self):
        result = (
            "id | name  | age\n"
            "---+-------+----\n"
            "1  | Alice | 30\n"
            "2  | Bob   | 25\n"
            "(2 rows)"
        )
        cur, _ = self._make_cursor(result)
        cur.execute("SELECT * FROM users")

        assert cur.description is not None
        assert len(cur.description) == 3
        assert cur.description[0][0] == "id"
        assert cur.description[1][0] == "name"
        assert cur.description[2][0] == "age"
        assert cur.rowcount == 2

        rows = cur.fetchall()
        assert rows == [("1", "Alice", "30"), ("2", "Bob", "25")]

    def test_select_fetchone(self):
        result = (
            "id | name\n"
            "---+-----\n"
            "1  | Alice\n"
            "2  | Bob\n"
            "(2 rows)"
        )
        cur, _ = self._make_cursor(result)
        cur.execute("SELECT id, name FROM users")

        assert cur.fetchone() == ("1", "Alice")
        assert cur.fetchone() == ("2", "Bob")
        assert cur.fetchone() is None

    def test_select_fetchmany(self):
        result = (
            "id\n"
            "---\n"
            "1\n"
            "2\n"
            "3\n"
            "(3 rows)"
        )
        cur, _ = self._make_cursor(result)
        cur.execute("SELECT id FROM t")

        rows = cur.fetchmany(2)
        assert rows == [("1",), ("2",)]
        rows = cur.fetchmany(2)
        assert rows == [("3",)]

    def test_select_empty_result(self):
        result = (
            "id | name\n"
            "---+-----\n"
            "(0 rows)"
        )
        cur, _ = self._make_cursor(result)
        cur.execute("SELECT id, name FROM users")

        assert cur.description is not None
        assert len(cur.description) == 2
        assert cur.rowcount == 0
        assert cur.fetchall() == []

    def test_insert_sets_rowcount(self):
        cur, _ = self._make_cursor("Inserted 1 row(s) into 'users'")
        cur.execute("INSERT INTO users (name) VALUES ('Alice')")

        assert cur.description is None
        assert cur.rowcount == 1

    def test_update_sets_rowcount(self):
        cur, _ = self._make_cursor("Updated 5 row(s) in 'users'")
        cur.execute("UPDATE users SET name = 'X'")
        assert cur.rowcount == 5

    def test_param_binding(self):
        cur, client = self._make_cursor("Inserted 1 row(s) into 'users'")
        cur.execute(
            "INSERT INTO users (name, age) VALUES (:name, :age)",
            {"name": "Alice", "age": 30},
        )
        client.execute.assert_called_once_with(
            "INSERT INTO users (name, age) VALUES ('Alice', 30)"
        )

    def test_cursor_iteration(self):
        result = (
            "id\n"
            "---\n"
            "1\n"
            "2\n"
            "(2 rows)"
        )
        cur, _ = self._make_cursor(result)
        cur.execute("SELECT id FROM t")
        assert list(cur) == [("1",), ("2",)]

    def test_close_prevents_operations(self):
        cur, _ = self._make_cursor()
        cur.close()
        with pytest.raises(InterfaceError):
            cur.execute("SELECT 1")

    def test_execute_wraps_client_error(self):
        client = MagicMock()
        client.execute.side_effect = Exception("server down")
        cur = Cursor(client)
        with pytest.raises(DatabaseError, match="server down"):
            cur.execute("SELECT 1")


# ---------------------------------------------------------------------------
# Connection
# ---------------------------------------------------------------------------

class TestConnection:
    @patch("waldo.dbapi.WaldoClient")
    def test_connect_and_close(self, mock_client_cls):
        conn = connect("myhost", 9999, username="u", password="p")
        mock_client_cls.assert_called_once_with("myhost:9999", username="u", password="p")

        cur = conn.cursor()
        assert isinstance(cur, Cursor)

        conn.close()
        mock_client_cls.return_value.close.assert_called_once()

    @patch("waldo.dbapi.WaldoClient")
    def test_close_prevents_cursor(self, mock_client_cls):
        conn = connect()
        conn.close()
        with pytest.raises(InterfaceError):
            conn.cursor()

    @patch("waldo.dbapi.WaldoClient")
    def test_context_manager(self, mock_client_cls):
        with connect() as conn:
            conn.cursor()
        mock_client_cls.return_value.close.assert_called_once()

    @patch("waldo.dbapi.WaldoClient")
    def test_commit_rollback_noop(self, mock_client_cls):
        conn = connect()
        conn.commit()   # should not raise
        conn.rollback()  # should not raise
