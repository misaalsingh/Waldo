"""Tests for waldo.llamaindex.WaldoVectorStore (mocked client, no server needed)."""

from unittest.mock import MagicMock

import pytest

from llama_index.core.schema import TextNode
from llama_index.core.vector_stores.types import VectorStoreQuery

from waldo.llamaindex import WaldoVectorStore


@pytest.fixture
def mock_client():
    client = MagicMock()
    client.execute.return_value = "(0 rows)"
    return client


@pytest.fixture
def store(mock_client):
    return WaldoVectorStore(collection="test_col", client=mock_client)


class TestInit:
    def test_creates_table(self, mock_client):
        WaldoVectorStore(collection="my_table", client=mock_client)
        mock_client.execute.assert_called_once_with(
            "CREATE TABLE IF NOT EXISTS my_table "
            "(id INT AUTO_INCREMENT, content TEXT EMBED, metadata_json TEXT)"
        )

    def test_client_property(self, store, mock_client):
        assert store.client is mock_client

    def test_class_name(self):
        assert WaldoVectorStore.class_name() == "WaldoVectorStore"


class TestAdd:
    def test_inserts_nodes(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = (
            "id\n"
            "--\n"
            "1\n"
            "(1 rows)"
        )

        nodes = [
            TextNode(text="hello", metadata={"source": "test"}),
            TextNode(text="world", metadata={}),
        ]
        ids = store.add(nodes)

        assert len(ids) == 2
        calls = mock_client.execute.call_args_list
        assert "INSERT INTO test_col" in calls[0].args[0]
        assert "'hello'" in calls[0].args[0]
        assert "'world'" in calls[1].args[0]

    def test_escapes_single_quotes(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = "(0 rows)"

        nodes = [TextNode(text="it's a test")]
        store.add(nodes)

        sql = mock_client.execute.call_args_list[0].args[0]
        assert "it''s a test" in sql


class TestDelete:
    def test_deletes_by_id(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = "(0 rows)"

        store.delete("42")

        mock_client.execute.assert_called_once_with(
            "DELETE FROM test_col WHERE id = 42"
        )


class TestQuery:
    def test_returns_query_result(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = (
            "id | content | metadata_json\n"
            "---+---------+--------------\n"
            "1  | hello   | {}\n"
            "2  | world   | {\"k\":\"v\"}\n"
            "(2 rows)"
        )

        query = VectorStoreQuery(query_str="greetings", similarity_top_k=2)
        result = store.query(query)

        sql = mock_client.execute.call_args.args[0]
        assert "SIMILAR TO 'greetings'" in sql
        assert "LIMIT 2" in sql

        assert len(result.nodes) == 2
        assert result.nodes[0].text == "hello"
        assert result.nodes[1].text == "world"
        assert result.nodes[1].metadata["k"] == "v"
        assert len(result.ids) == 2
        assert result.ids[0] == "1"
        assert len(result.similarities) == 2
        assert result.similarities[0] == 1.0

    def test_empty_result(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = (
            "id | content | metadata_json\n"
            "---+---------+--------------\n"
            "(0 rows)"
        )

        query = VectorStoreQuery(query_str="nothing", similarity_top_k=4)
        result = store.query(query)

        assert result.nodes == []
        assert result.ids == []
        assert result.similarities == []
