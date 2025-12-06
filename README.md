# Cosmos Chain Backup Service

A production-ready Go service for automated backups of Cosmos SDK full nodes with automatic pruning and cleanup.

## Features

- **Node lifecycle management** - Starts node, waits for sync, stops gracefully
- **Automatic sync detection** - Polls RPC endpoint until node is caught up
- **Database pruning** - Runs `cosmprund` after each backup
- **Automated backups** - Creates timestamped tar.gz archives
- **Cleanup** - Maintains only N most recent backups
- **Prometheus metrics** - Comprehensive metrics endpoint for monitoring
- **Zabbix integration** - Sends success notifications + metrics scraping
- **Signal handling** - Graceful shutdown on SIGTERM/SIGINT
- **Scalable** - Easily configurable for any Cosmos SDK chain

## Quick Start

### Build

```bash
go mod download
go build -o backup-service .
```

### Run

```bash
export BINARY=injectived
export HOME_DIR=/home/injectived/.injectived
export BACKUP_DIR=/home/injectived/.injectived/backups
export ZABBIX_PROXY=zabbix.example.com
export HOST=injective-backup-01

./backup-service
```

### Docker Build

```bash
docker build -t cosmos-backup-service:latest .
```

**Note:** You'll need to provide `injectived` and `cosmprund` binaries in the Docker image. Update the Dockerfile to copy them from your build images.

## Configuration

All configuration is via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `BINARY` | `injectived` | Binary name (injectived, gaiad, osmosisd, etc.) |
| `HOME_DIR` | `/home/injectived/.injectived` | Node home directory |
| `BACKUP_DIR` | `/home/injectived/.injectived/backups` | Backup destination |
| `STATUS_URL` | `http://localhost:26657/status` | RPC status endpoint |
| `POLL_INTERVAL` | `5s` | Sync check interval |
| `KEEP_BACKUPS` | `2` | Number of backups to retain |
| `METRICS_PORT` | `9090` | Port for Prometheus metrics endpoint |
| `ZABBIX_PROXY` | (empty) | Zabbix proxy server |
| `HOST` | (empty) | Zabbix host identifier |

## How It Works

### Backup Cycle

1. **Start Node** - Launches the blockchain binary with `--home` flag
2. **Wait for Sync** - Polls `http://localhost:26657/status` every 5s until `catching_up` is `false`
3. **Get Block Info** - Retrieves block height and time for filename
4. **Stop Node** - Sends SIGTERM, waits up to 30s, then SIGKILL if needed
5. **Prune Database** - Runs `cosmprund prune <data-dir>`
6. **Create Backup** - Archives `data` and `wasm` directories: `<binary>-<height>-<time>.tar.gz`
7. **Cleanup** - Removes old backups, keeping only N newest
8. **Notify Zabbix** - Sends `backup.<binary>.status = 1` to Zabbix

### Infinite Loop

The service runs continuously, repeating the backup cycle indefinitely until stopped with SIGTERM/SIGINT.

## Adapting for Other Chains

To use with other Cosmos SDK chains (e.g., Osmosis, Cosmos Hub):

```bash
# Osmosis example
export BINARY=osmosisd
export HOME_DIR=/home/osmosis/.osmosisd
export BACKUP_DIR=/home/osmosis/.osmosisd/backups
export HOST=osmosis-backup-01

./backup-service
```

```bash
# Cosmos Hub example
export BINARY=gaiad
export HOME_DIR=/home/gaia/.gaia
export BACKUP_DIR=/home/gaia/.gaia/backups
export HOST=cosmoshub-backup-01

./backup-service
```

**Requirements:**
- The binary must be in `$PATH`
- `cosmprund` must be in `$PATH`
- RPC endpoint must be accessible at `STATUS_URL`

## Dependencies

- Go 1.22+
- `github.com/tidwall/gjson` for JSON parsing
- `github.com/prometheus/client_golang` for metrics
- `curl` (runtime)
- `tar` and `gzip` (runtime)
- `cosmprund` (runtime)
- `zabbix_sender` (runtime, optional)

## Logging

Logs are written to stdout in the format:

```
[2025-12-06T10:30:45Z] [INFO] Starting backup node...
[2025-12-06T10:30:50Z] [INFO] Waiting for node to finish catching up...
[2025-12-06T10:35:12Z] [INFO] Node has finished catching up
[2025-12-06T10:35:22Z] [INFO] Stopping backup node...
[2025-12-06T10:35:25Z] [INFO] Backup node stopped
[2025-12-06T10:35:25Z] [INFO] Pruning database...
[2025-12-06T10:35:30Z] [INFO] Creating backup archive...
[2025-12-06T10:40:15Z] [INFO] Cleaning up old backups...
[2025-12-06T10:40:15Z] [INFO] Removed old backup: injectived-12345678-2025-12-05T10-30-00Z.tar.gz
[2025-12-06T10:40:15Z] [INFO] Backup cycle completed: injectived-12345680-2025-12-06T10-35-20Z.tar.gz
```

## Error Handling

- Non-critical errors (pruning, zabbix) are logged as warnings but don't stop the cycle
- Critical errors (node start failure) are logged and skip to the next cycle
- The service continues running even after errors

## Signal Handling

The service handles SIGTERM and SIGINT gracefully:

```bash
# Graceful shutdown
kill <pid>

# Or with Docker
docker stop <container>
```

The service will:
1. Stop accepting new backup cycles
2. Wait for current cycle to complete (if running)
3. Exit cleanly

## Production Deployment

### Nomad Example

```hcl
job "injective-backup" {
  datacenters = ["dc1"]
  type = "service"

  group "backup" {
    count = 1

    network {
      port "metrics" {
        static = 9090
        to     = 9090
      }
    }

    task "backup-service" {
      driver = "docker"

      config {
        image = "cosmos-backup-service:latest"

        volumes = [
          "/path/to/node/data:/home/injectived/.injectived"
        ]

        ports = ["metrics"]
      }

      env {
        BINARY = "injectived"
        HOME_DIR = "/home/injectived/.injectived"
        BACKUP_DIR = "/home/injectived/.injectived/backups"
        METRICS_PORT = "${NOMAD_PORT_metrics}"
        ZABBIX_PROXY = "zabbix.example.com"
        HOST = "injective-backup-01"
        KEEP_BACKUPS = "3"
      }

      resources {
        cpu    = 2000
        memory = 4096
      }

      service {
        name = "injective-backup-metrics"
        port = "metrics"

        tags = [
          "metrics",
          "prometheus"
        ]

        check {
          type     = "http"
          path     = "/metrics"
          interval = "30s"
          timeout  = "5s"
        }
      }
    }
  }
}
```

### Systemd Example

```ini
[Unit]
Description=Injective Backup Service
After=network.target

[Service]
Type=simple
User=injectived
WorkingDirectory=/home/injectived
Environment="BINARY=injectived"
Environment="HOME_DIR=/home/injectived/.injectived"
Environment="BACKUP_DIR=/home/injectived/.injectived/backups"
Environment="ZABBIX_PROXY=zabbix.example.com"
Environment="HOST=injective-backup-01"
ExecStart=/usr/local/bin/backup-service
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```

## Monitoring

### Prometheus Metrics

The service exposes a Prometheus metrics endpoint at `http://localhost:9090/metrics` (configurable via `METRICS_PORT`).

#### Available Metrics

**Critical Metrics (for alerting):**

| Metric | Type | Description |
|--------|------|-------------|
| `backup_last_success_timestamp` | Gauge | Unix timestamp of last successful backup |
| `backup_last_failure_timestamp` | Gauge | Unix timestamp of last backup failure |
| `backup_total_failures` | Counter | Total failed backups (labeled by reason) |

**Backup Information:**

| Metric | Type | Description |
|--------|------|-------------|
| `backup_last_success_block_height` | Gauge | Block height of last successful backup |
| `backup_last_size_bytes` | Gauge | Size of last backup file in bytes |
| `backup_total_success` | Counter | Total number of successful backups |

**Performance Metrics:**

| Metric | Type | Description |
|--------|------|-------------|
| `backup_duration_seconds` | Histogram | Total backup cycle duration |
| `backup_node_sync_duration_seconds` | Histogram | Node sync duration |
| `backup_prune_duration_seconds` | Histogram | Database pruning duration |
| `backup_archive_duration_seconds` | Histogram | Archive creation duration |

**Storage Metrics:**

| Metric | Type | Description |
|--------|------|-------------|
| `backup_disk_usage_bytes` | Gauge | Total disk usage of all backups |
| `backup_count` | Gauge | Current number of backup files |
| `backup_oldest_age_seconds` | Gauge | Age of oldest backup in seconds |

#### Failure Reasons

The `backup_total_failures` metric includes these reason labels:
- `node_start_failed` - Failed to start the blockchain node
- `sync_interrupted` - Node sync was interrupted (shutdown signal)
- `archive_creation_failed` - Failed to create tar.gz archive

### Zabbix Integration

#### Option 1: Direct Metrics Scraping (Recommended)

Use Zabbix's HTTP agent to scrape Prometheus metrics:

**Item: Backup Failure Detection**
```
Name: Backup Last Success Time
Type: HTTP agent
Key: backup.last_success
URL: http://localhost:9090/metrics
Request type: GET
Preprocessing:
  1. Prometheus pattern: backup_last_success_timestamp
  2. JavaScript: return (Date.now()/1000 - value)
Type of information: Numeric (float)
Units: s
Update interval: 1m

Trigger:
Expression: last(/host/backup.last_success) > 7200
Severity: High
Description: No successful backup in 2 hours
```

**Item: Last Backup Block Height**
```
Name: Backup Block Height
Type: HTTP agent
Key: backup.block_height
URL: http://localhost:9090/metrics
Preprocessing: Prometheus pattern: backup_last_success_block_height
Update interval: 5m
```

**Item: Last Backup Size**
```
Name: Backup Size
Type: HTTP agent
Key: backup.size_bytes
URL: http://localhost:9090/metrics
Preprocessing: Prometheus pattern: backup_last_size_bytes
Units: B
Update interval: 5m
```

**Item: Total Disk Usage**
```
Name: Backup Disk Usage
Type: HTTP agent
Key: backup.disk_usage
URL: http://localhost:9090/metrics
Preprocessing: Prometheus pattern: backup_disk_usage_bytes
Units: B
Update interval: 5m

Trigger:
Expression: last(/host/backup.disk_usage) > 500G
Severity: Warning
Description: Backup directory exceeds 500GB
```

**Item: Backup Failure Count**
```
Name: Backup Failures
Type: HTTP agent
Key: backup.failures
URL: http://localhost:9090/metrics
Preprocessing:
  Prometheus pattern: backup_total_failures
  Change per second
Update interval: 1m

Trigger:
Expression: last(/host/backup.failures) > 0
Severity: High
Description: Backup failures detected
```

#### Option 2: Legacy Zabbix Sender

The service also supports legacy `zabbix_sender` (if `ZABBIX_PROXY` and `HOST` are configured):

```bash
export ZABBIX_PROXY=zabbix.example.com
export HOST=injective-backup-01
```

This sends a single item on success:
- `backup.injectived.status = 1`

**Note:** Prometheus metrics are more comprehensive and recommended for production monitoring.

### Example Zabbix Template

Create a Zabbix template with these items and triggers for complete monitoring:

1. **Critical Alerts:**
   - No backup success in 2+ hours
   - Backup failure rate > 0
   - Disk usage > threshold

2. **Performance Monitoring:**
   - Backup cycle duration trends
   - Node sync time trends
   - Archive creation time trends

3. **Storage Tracking:**
   - Total backup disk usage
   - Number of backups retained
   - Age of oldest backup

### Health Checks

**Manual checks:**

```bash
# Check metrics endpoint
curl http://localhost:9090/metrics | grep backup_

# View last backup info
curl -s http://localhost:9090/metrics | grep backup_last_success

# Check backup directory
ls -lh /home/injectived/.injectived/backups/

# Monitor logs
docker logs -f <container-id>
```

**Automated health check script:**

```bash
#!/bin/bash
# Check if last backup was within 2 hours
LAST_SUCCESS=$(curl -s http://localhost:9090/metrics | grep backup_last_success_timestamp | awk '{print $2}')
NOW=$(date +%s)
AGE=$((NOW - ${LAST_SUCCESS%.*}))

if [ $AGE -gt 7200 ]; then
  echo "CRITICAL: No backup in $((AGE/3600)) hours"
  exit 2
fi

echo "OK: Last backup $((AGE/60)) minutes ago"
exit 0
```

## License

MIT
