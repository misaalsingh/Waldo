"""Integration tests — require a running Waldo server on localhost:50051.

Run with: pytest tests/test_integration.py -v
Skip with: pytest tests/ -v -k "not integration"
"""

import pytest
from waldo import WaldoClient, WaldoError

SERVER_ADDR = "localhost:50051"


@pytest.fixture
def client():
    c = WaldoClient(SERVER_ADDR)
    yield c
    c.close()


@pytest.mark.integration
def test_create_and_insert(client):
    result = client.execute("CREATE TABLE py_test_users (id INT, name TEXT, age INT)")
    assert "Created table" in result

    result = client.execute("INSERT INTO py_test_users VALUES (1, 'Alice', 30)")
    assert "Inserted 1 row" in result

    result = client.execute("INSERT INTO py_test_users VALUES (2, 'Bob', 25)")
    assert "Inserted 1 row" in result

    result = client.execute("SELECT * FROM py_test_users")
    assert "Alice" in result
    assert "Bob" in result
    assert "2 rows" in result

    result = client.execute("SELECT name FROM py_test_users WHERE age > 27")
    assert "Alice" in result

    client.execute("DROP TABLE py_test_users")


@pytest.mark.integration
def test_error_handling(client):
    with pytest.raises(WaldoError, match="does not exist"):
        client.execute("SELECT * FROM no_such_table")


@pytest.mark.integration
def test_update_and_delete(client):
    client.execute("CREATE TABLE py_test_crud (id INT, name TEXT, score INT)")
    client.execute("INSERT INTO py_test_crud VALUES (1, 'Carol', 80)")
    client.execute("INSERT INTO py_test_crud VALUES (2, 'Dave', 90)")

    result = client.execute("UPDATE py_test_crud SET score = 85 WHERE name = 'Carol'")
    assert "Updated 1 row" in result

    result = client.execute("DELETE FROM py_test_crud WHERE id = 2")
    assert "Deleted 1 row" in result

    result = client.execute("SELECT * FROM py_test_crud")
    assert "Dave" not in result
    assert "1 rows" in result

    client.execute("DROP TABLE py_test_crud")
