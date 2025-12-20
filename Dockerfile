# ------------------------------------------------------------------
# 1. Build stage – compile the Go binary
# ------------------------------------------------------------------
FROM golang:1.22-bookworm AS build

# Make a dedicated build directory (keeps the image tidy)
WORKDIR /build

# Copy the rest of the code
COPY . .

# Download dependencies and tidy
RUN go mod download && go mod tidy

# Build the binary
RUN mkdir -p bin && go build -o bin/snapshot-service .

# ------------------------------------------------------------------
# 2. Build cosmprund
# ------------------------------------------------------------------
FROM golang:1.22-bookworm AS build-cosmprund

WORKDIR /build
RUN git clone https://github.com/binaryholdings/cosmprund.git \
    && cd cosmprund \
    && make build

# ------------------------------------------------------------------
# 3. Build Injective binary
# ------------------------------------------------------------------
FROM golang:1.23-bookworm AS build-injective

ARG INJECTIVE_TAG=v1.17.2

WORKDIR /root
RUN git clone -b $INJECTIVE_TAG https://github.com/OpenDeFiFoundation/injective-core.git
RUN cd injective-core && LEDGER_ENABLED=false make install
RUN cp $(find /go -name libwasmvm.x86_64.so) /root

# ------------------------------------------------------------------
# 4. Runtime stage – minimal image with required tools
# ------------------------------------------------------------------
FROM debian:bookworm-slim

# Install runtime dependencies
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        jq \
        tar \
        gzip \
        unzip \
        zabbix-sender \
        wget \
    && rm -rf /var/lib/apt/lists/*

# Copy cosmprund from build stage
COPY --from=build-cosmprund /build/cosmprund/build/cosmprund /usr/local/bin/cosmprund
RUN chmod +x /usr/local/bin/cosmprund && cosmprund --help

# ------------------------------------------------------------------
# Install Other Chain Binaries
# ------------------------------------------------------------------
# Add more chain build stages as needed

# ------------------------------------------------------------------
# Create non-root user (do this AFTER installing binaries)
# ------------------------------------------------------------------
RUN useradd -m -s /bin/bash snapshot
USER snapshot:snapshot

# Copy the compiled binary from the build stage (built to bin/snapshot-service)
COPY --from=build --chown=snapshot:snapshot /build/bin/snapshot-service /usr/bin/snapshot-service

# Copy injective binary and wasm library from build-injective stage
COPY --chown=0:0 --from=build-injective /go/bin/injectived /usr/local/bin/injectived
COPY --chown=0:0 --from=build-injective /root/libwasmvm.x86_64.so /lib/libwasmvm.x86_64.so

# Verify the binary works
RUN snapshot-service --help

# Persist snapshot data between runs
VOLUME ["/home/snapshot/.snapshot"]

# Entrypoint
ENTRYPOINT ["/usr/bin/snapshot-service"]
