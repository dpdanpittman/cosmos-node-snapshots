# Build stage
FROM golang:1.22-alpine AS builder

WORKDIR /build

# Install build dependencies
RUN apk add --no-cache git

# Copy go mod files
COPY go.mod go.sum* ./
RUN go mod download

# Copy source code
COPY main.go metrics.go ./

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo \
    -ldflags '-extldflags "-static"' \
    -o backup-service .

# Runtime stage
FROM alpine:latest

# Install runtime dependencies
RUN apk add --no-cache \
    curl \
    tar \
    gzip \
    ca-certificates \
    zabbix-utils

# Install cosmprund (if available in a repo, otherwise you'll need to COPY it)
# For now, assuming it's copied or installed separately
# COPY --from=builder /path/to/cosmprund /usr/local/bin/cosmprund

# Install injectived (copy from another image or build separately)
# COPY --from=injective-builder /usr/local/bin/injectived /usr/local/bin/injectived

# Create user and directories
RUN adduser -D -u 1000 injectived && \
    mkdir -p /home/injectived/.injectived/backups && \
    chown -R injectived:injectived /home/injectived

USER injectived
WORKDIR /home/injectived

# Copy the backup service binary
COPY --from=builder /build/backup-service /usr/local/bin/backup-service

# Environment variables (can be overridden)
ENV BINARY=injectived
ENV HOME_DIR=/home/injectived/.injectived
ENV BACKUP_DIR=/home/injectived/.injectived/backups
ENV STATUS_URL=http://localhost:26657/status
ENV POLL_INTERVAL=5s
ENV KEEP_BACKUPS=2
ENV METRICS_PORT=9090
ENV ZABBIX_PROXY=""
ENV HOST=""

# Expose metrics port
EXPOSE 9090

# Health check
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 \
    CMD test -d /home/injectived/.injectived/backups || exit 1

ENTRYPOINT ["/usr/local/bin/backup-service"]
