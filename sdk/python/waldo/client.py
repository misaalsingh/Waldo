import grpc

from .proto import vecdb_pb2, vecdb_pb2_grpc
from .exceptions import WaldoError


class WaldoClient:
    """Client for connecting to a Waldo/VecDB server over gRPC.

    Usage:
        client = WaldoClient("localhost:50051")
        result = client.execute("SELECT * FROM users")
        client.close()

    Or as a context manager:
        with WaldoClient("localhost:50051") as client:
            result = client.execute("SELECT * FROM users")
    """

    def __init__(self, addr="localhost:50051", *, username=None, password=None, tls_cert=None):
        if tls_cert:
            with open(tls_cert, 'rb') as f:
                creds = grpc.ssl_channel_credentials(root_certificates=f.read())
            self._channel = grpc.secure_channel(addr, creds)
        else:
            self._channel = grpc.insecure_channel(addr)
        self._stub = vecdb_pb2_grpc.VecDBStub(self._channel)
        self._metadata = ()
        if username and password:
            self._metadata = (
                ("x-waldo-user", username),
                ("x-waldo-pass", password),
            )

    def execute(self, sql):
        """Execute a SQL statement and return the result string.

        Raises WaldoError if the server returns an error response.
        Raises grpc.RpcError on connection/transport failures.
        """
        request = vecdb_pb2.QueryRequest(sql=sql)
        response = self._stub.Execute(request, metadata=self._metadata)
        if response.is_error:
            raise WaldoError(response.result)
        return response.result

    def close(self):
        """Close the gRPC channel."""
        self._channel.close()

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc_val, exc_tb):
        self.close()
        return False
