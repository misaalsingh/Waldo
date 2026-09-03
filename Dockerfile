# ---- Stage 1: Build ----
FROM golang:1.23-bookworm AS builder

# Install C++ build tools
RUN apt-get update && apt-get install -y --no-install-recommends \
    cmake g++ make \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src

# Copy source tree
COPY . .

# Build C++ shared library
RUN cmake -B build -DCMAKE_BUILD_TYPE=Release && cmake --build build

# Build Go server binary (CGo links against libvecdb.so in build/lib)
RUN CGO_ENABLED=1 go build -o vecdb-server ./server

# Build waldo CLI binary
RUN CGO_ENABLED=1 go build -o waldo ./cmd/waldo

# ---- Stage 2: Runtime ----
FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    libstdc++6 ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Copy binaries
COPY --from=builder /src/vecdb-server /usr/local/bin/vecdb-server
COPY --from=builder /src/waldo /usr/local/bin/waldo

# Copy shared library
COPY --from=builder /src/build/lib/libvecdb.so /usr/local/lib/libvecdb.so
RUN ldconfig

# Environment
ENV VECDB_PORT=50051
ENV WALDO_DATA_DIR=/data
ENV VECDB_SERVER_BIN=/usr/local/bin/vecdb-server

EXPOSE 50051
VOLUME /data

ENTRYPOINT ["vecdb-server"]
