"""LlamaIndex VectorStore adapter for Waldo.

Usage:
    from waldo import WaldoClient
    from waldo.llamaindex import WaldoVectorStore

    client = WaldoClient("localhost:50051")
    store = WaldoVectorStore(collection="docs", client=client)
"""

from __future__ import annotations

import json
from typing import Any, List, Optional

from llama_index.core.schema import BaseNode, TextNode
from llama_index.core.vector_stores.types import (
    BasePydanticVectorStore,
    VectorStoreQuery,
    VectorStoreQueryResult,
)

from .client import WaldoClient
from ._parse import parse_result


class WaldoVectorStore(BasePydanticVectorStore):
    """LlamaIndex VectorStore backed by Waldo's server-side embedding."""

    stores_text: bool = True
    is_embedding_query: bool = False

    _client: WaldoClient
    _collection: str

    def __init__(self, collection: str, client: WaldoClient, **kwargs: Any) -> None:
        super().__init__(**kwargs)
        object.__setattr__(self, "_client", client)
        object.__setattr__(self, "_collection", collection)
        self._client.execute(
            f"CREATE TABLE IF NOT EXISTS {self._collection} "
            f"(id INT AUTO_INCREMENT, content TEXT EMBED, metadata_json TEXT)"
        )

    @classmethod
    def class_name(cls) -> str:
        return "WaldoVectorStore"

    @property
    def client(self) -> WaldoClient:
        """Return the underlying WaldoClient."""
        return self._client

    def add(self, nodes: List[BaseNode], **kwargs: Any) -> List[str]:
        """Add nodes to the vector store. Returns list of node IDs."""
        ids: list[str] = []
        for node in nodes:
            content = node.get_content()
            metadata = json.dumps(node.metadata) if node.metadata else "{}"
            escaped_content = content.replace("'", "''")
            escaped_meta = metadata.replace("'", "''")
            result = self._client.execute(
                f"INSERT INTO {self._collection} (content, metadata_json) "
                f"VALUES ('{escaped_content}', '{escaped_meta}')"
            )
            rows = parse_result(result)
            if rows and "id" in rows[0]:
                ids.append(rows[0]["id"])
            else:
                ids.append(node.node_id)
        return ids

    def delete(self, ref_doc_id: str, **kwargs: Any) -> None:
        """Delete a document by ID."""
        self._client.execute(
            f"DELETE FROM {self._collection} WHERE id = {ref_doc_id}"
        )

    def query(self, query: VectorStoreQuery, **kwargs: Any) -> VectorStoreQueryResult:
        """Query the vector store using Waldo's SIMILAR TO."""
        query_str = query.query_str or ""
        k = query.similarity_top_k or 4
        escaped_query = query_str.replace("'", "''")
        result = self._client.execute(
            f"SELECT * FROM {self._collection} "
            f"WHERE content SIMILAR TO '{escaped_query}' LIMIT {k}"
        )
        rows = parse_result(result)

        nodes: list[TextNode] = []
        ids: list[str] = []
        similarities: list[float] = []

        for i, row in enumerate(rows):
            metadata = {}
            if "metadata_json" in row and row["metadata_json"]:
                try:
                    metadata = json.loads(row["metadata_json"])
                except (json.JSONDecodeError, TypeError):
                    pass
            node_id = row.get("id", str(i))
            node = TextNode(
                text=row.get("content", ""),
                metadata=metadata,
                id_=node_id,
            )
            nodes.append(node)
            ids.append(node_id)
            similarities.append(1.0 - (i / max(len(rows), 1)))

        return VectorStoreQueryResult(
            nodes=nodes,
            ids=ids,
            similarities=similarities,
        )
