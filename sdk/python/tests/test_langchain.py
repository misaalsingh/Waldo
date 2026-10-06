"""Tests for waldo.langchain.WaldoVectorStore (mocked client, no server needed)."""

from unittest.mock import MagicMock, call

import pytest

from waldo.langchain import WaldoVectorStore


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

    def test_embeddings_returns_none(self, store):
        assert store.embeddings is None


class TestAddTexts:
    def test_inserts_texts(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = (
            "id\n"
            "--\n"
            "1\n"
            "(1 rows)"
        )

        ids = store.add_texts(["hello", "world"])

        assert len(ids) == 2
        calls = mock_client.execute.call_args_list
        assert "INSERT INTO test_col" in calls[0].args[0]
        assert "'hello'" in calls[0].args[0]
        assert "'world'" in calls[1].args[0]

    def test_inserts_with_metadata(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = "(0 rows)"

        store.add_texts(["hello"], metadatas=[{"source": "test"}])

        sql = mock_client.execute.call_args_list[0].args[0]
        assert '{"source": "test"}' in sql

    def test_escapes_single_quotes(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = "(0 rows)"

        store.add_texts(["it's a test"])

        sql = mock_client.execute.call_args_list[0].args[0]
        assert "it''s a test" in sql


class TestSimilaritySearch:
    def test_returns_documents(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = (
            "id | content | metadata_json\n"
            "---+---------+--------------\n"
            "1  | hello   | {}\n"
            "2  | world   | {\"k\":\"v\"}\n"
            "(2 rows)"
        )

        docs = store.similarity_search("greetings", k=2)

        sql = mock_client.execute.call_args.args[0]
        assert "SIMILAR TO 'greetings'" in sql
        assert "LIMIT 2" in sql
        assert len(docs) == 2
        assert docs[0].page_content == "hello"
        assert docs[1].page_content == "world"
        assert docs[1].metadata["k"] == "v"

    def test_with_score(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = (
            "id | content | metadata_json\n"
            "---+---------+--------------\n"
            "1  | hello   | {}\n"
            "2  | world   | {}\n"
            "(2 rows)"
        )

        results = store.similarity_search_with_score("greetings", k=2)

        assert len(results) == 2
        doc, score = results[0]
        assert doc.page_content == "hello"
        assert score == 1.0
        _, score2 = results[1]
        assert score2 == 0.5


class TestDelete:
    def test_deletes_by_ids(self, store, mock_client):
        mock_client.execute.reset_mock()
        mock_client.execute.return_value = "(0 rows)"

        store.delete(ids=["1", "2"])

        calls = mock_client.execute.call_args_list
        assert "DELETE FROM test_col WHERE id = 1" in calls[0].args[0]
        assert "DELETE FROM test_col WHERE id = 2" in calls[1].args[0]

    def test_delete_none_returns_false(self, store):
        assert store.delete(ids=None) is False


class TestFromTexts:
    def test_creates_store_and_adds(self, mock_client):
        mock_client.execute.return_value = "(0 rows)"

        store = WaldoVectorStore.from_texts(
            texts=["a", "b"],
            embedding=None,
            collection="ft_col",
            client=mock_client,
        )

        assert isinstance(store, WaldoVectorStore)
        # 1 CREATE TABLE + 2 INSERTs
        assert mock_client.execute.call_count == 3

    def test_requires_client(self):
        with pytest.raises(ValueError, match="WaldoClient"):
            WaldoVectorStore.from_texts(texts=["a"], embedding=None)
