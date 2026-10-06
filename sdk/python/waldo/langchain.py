"""LangChain VectorStore adapter for Waldo.

Usage:
    from waldo import WaldoClient
    from waldo.langchain import WaldoVectorStore

    client = WaldoClient("localhost:50051")
    store = WaldoVectorStore(collection="docs", client=client)
    store.add_texts(["hello world", "machine learning"])
    docs = store.similarity_search("AI", k=2)
"""

from __future__ import annotations

import json
from typing import Any, Iterable, Optional, Type

from langchain_core.documents import Document
from langchain_core.embeddings import Embeddings
from langchain_core.vectorstores import VectorStore

from .client import WaldoClient
from ._parse import parse_result


class WaldoVectorStore(VectorStore):
    """LangChain VectorStore backed by Waldo's server-side embedding."""

    def __init__(self, collection: str, client: WaldoClient) -> None:
        self._client = client
        self._collection = collection
        self._client.execute(
            f"CREATE TABLE IF NOT EXISTS {self._collection} "
            f"(id INT AUTO_INCREMENT, content TEXT EMBED, metadata_json TEXT)"
        )

    @property
    def embeddings(self) -> Optional[Embeddings]:
        """Return None — Waldo handles embedding server-side."""
        return None

    def add_texts(
        self,
        texts: Iterable[str],
        metadatas: Optional[list[dict]] = None,
        ids: Optional[list[str]] = None,
        **kwargs: Any,
    ) -> list[str]:
        """Add texts to the vector store. Returns list of IDs."""
        metadatas = metadatas or []
        inserted_ids: list[str] = []

        for i, text in enumerate(texts):
            meta = json.dumps(metadatas[i]) if i < len(metadatas) else "{}"
            escaped_text = text.replace("'", "''")
            escaped_meta = meta.replace("'", "''")
            result = self._client.execute(
                f"INSERT INTO {self._collection} (content, metadata_json) "
                f"VALUES ('{escaped_text}', '{escaped_meta}')"
            )
            # Extract inserted ID from result if available
            rows = parse_result(result)
            if rows and "id" in rows[0]:
                inserted_ids.append(rows[0]["id"])
            else:
                inserted_ids.append(str(i))

        return inserted_ids

    def similarity_search(
        self,
        query: str,
        k: int = 4,
        **kwargs: Any,
    ) -> list[Document]:
        """Return docs most similar to query using Waldo's SIMILAR TO."""
        escaped_query = query.replace("'", "''")
        result = self._client.execute(
            f"SELECT * FROM {self._collection} "
            f"WHERE content SIMILAR TO '{escaped_query}' LIMIT {k}"
        )
        rows = parse_result(result)
        docs: list[Document] = []
        for row in rows:
            metadata = {}
            if "metadata_json" in row and row["metadata_json"]:
                try:
                    metadata = json.loads(row["metadata_json"])
                except (json.JSONDecodeError, TypeError):
                    pass
            if "id" in row:
                metadata["id"] = row["id"]
            docs.append(Document(page_content=row.get("content", ""), metadata=metadata))
        return docs

    def similarity_search_with_score(
        self,
        query: str,
        k: int = 4,
        **kwargs: Any,
    ) -> list[tuple[Document, float]]:
        """Return docs with position-based scores (1.0 for first, decreasing)."""
        docs = self.similarity_search(query, k=k, **kwargs)
        results: list[tuple[Document, float]] = []
        for i, doc in enumerate(docs):
            score = 1.0 - (i / max(len(docs), 1))
            results.append((doc, score))
        return results

    def delete(self, ids: Optional[list[str]] = None, **kwargs: Any) -> Optional[bool]:
        """Delete documents by IDs."""
        if not ids:
            return False
        for doc_id in ids:
            self._client.execute(
                f"DELETE FROM {self._collection} WHERE id = {doc_id}"
            )
        return True

    @classmethod
    def from_texts(
        cls: Type[WaldoVectorStore],
        texts: list[str],
        embedding: Optional[Embeddings] = None,
        metadatas: Optional[list[dict]] = None,
        *,
        collection: str = "langchain",
        client: Optional[WaldoClient] = None,
        **kwargs: Any,
    ) -> WaldoVectorStore:
        """Create a WaldoVectorStore from a list of texts."""
        if client is None:
            raise ValueError("A WaldoClient instance is required via the 'client' kwarg.")
        store = cls(collection=collection, client=client)
        store.add_texts(texts, metadatas=metadatas)
        return store
