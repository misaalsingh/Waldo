"""Tests for waldo._parse.parse_result()."""

from waldo._parse import parse_result


def test_basic_table():
    result = (
        "id | content | metadata_json\n"
        "---+---------+--------------\n"
        "1  | hello   | {}\n"
        "2  | world   | {\"k\":\"v\"}\n"
        "(2 rows)"
    )
    rows = parse_result(result)
    assert len(rows) == 2
    assert rows[0] == {"id": "1", "content": "hello", "metadata_json": "{}"}
    assert rows[1] == {"id": "2", "content": "world", "metadata_json": "{\"k\":\"v\"}"}


def test_single_row():
    result = (
        "id | content\n"
        "---+--------\n"
        "1  | hello\n"
        "(1 rows)"
    )
    rows = parse_result(result)
    assert len(rows) == 1
    assert rows[0] == {"id": "1", "content": "hello"}


def test_empty_result_no_rows():
    result = (
        "id | content\n"
        "---+--------\n"
        "(0 rows)"
    )
    rows = parse_result(result)
    assert rows == []


def test_empty_string():
    assert parse_result("") == []


def test_header_only():
    result = "id | content"
    rows = parse_result(result)
    assert rows == []


def test_whitespace_trimming():
    result = (
        " id  |  name  |  age \n"
        "-----+--------+------\n"
        " 1   |  Alice |  30  \n"
        " 2   |  Bob   |  25  \n"
        "(2 rows)"
    )
    rows = parse_result(result)
    assert len(rows) == 2
    assert rows[0] == {"id": "1", "name": "Alice", "age": "30"}
    assert rows[1] == {"id": "2", "name": "Bob", "age": "25"}


def test_no_footer():
    """Result without the (N rows) footer line."""
    result = (
        "id | content\n"
        "---+--------\n"
        "1  | hello\n"
    )
    rows = parse_result(result)
    assert len(rows) == 1
    assert rows[0] == {"id": "1", "content": "hello"}
