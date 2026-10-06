"""Unit tests for WaldoClient — no running server needed."""

from unittest.mock import MagicMock, patch
import pytest

from waldo import WaldoClient, WaldoError
from waldo.proto import vecdb_pb2


class FakeResponse:
    def __init__(self, result, is_error=False):
        self.result = result
        self.is_error = is_error


@pytest.fixture
def mock_client():
    with patch("waldo.client.grpc.insecure_channel") as mock_channel, \
         patch("waldo.client.vecdb_pb2_grpc.VecDBStub") as mock_stub_cls:
        stub_instance = MagicMock()
        mock_stub_cls.return_value = stub_instance
        client = WaldoClient("localhost:50051")
        yield client, stub_instance


def test_execute_success(mock_client):
    client, stub = mock_client
    stub.Execute.return_value = FakeResponse("Created table 'users'")

    result = client.execute("CREATE TABLE users (id INT, name TEXT)")
    assert result == "Created table 'users'"
    stub.Execute.assert_called_once()


def test_execute_error_raises(mock_client):
    client, stub = mock_client
    stub.Execute.return_value = FakeResponse("Table 'foo' does not exist", is_error=True)

    with pytest.raises(WaldoError, match="does not exist"):
        client.execute("SELECT * FROM foo")


def test_close(mock_client):
    client, stub = mock_client
    client.close()
    # Channel should be closed (we patched it, so just verify no crash)


def test_context_manager():
    with patch("waldo.client.grpc.insecure_channel") as mock_channel, \
         patch("waldo.client.vecdb_pb2_grpc.VecDBStub"):
        channel_instance = MagicMock()
        mock_channel.return_value = channel_instance

        with WaldoClient("localhost:50051") as client:
            pass

        channel_instance.close.assert_called_once()


def test_auth_metadata():
    with patch("waldo.client.grpc.insecure_channel"), \
         patch("waldo.client.vecdb_pb2_grpc.VecDBStub") as mock_stub_cls:
        stub_instance = MagicMock()
        mock_stub_cls.return_value = stub_instance
        stub_instance.Execute.return_value = FakeResponse("ok")

        client = WaldoClient("localhost:50051", username="admin", password="secret")
        client.execute("SELECT 1")

        _, kwargs = stub_instance.Execute.call_args
        assert ("x-waldo-user", "admin") in kwargs["metadata"]
        assert ("x-waldo-pass", "secret") in kwargs["metadata"]
