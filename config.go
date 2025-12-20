package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type Config struct {
	// Chain configuration
	ChainID string
	Binary  string // e.g., "injectived"
	HomeDir string // e.g., "/home/injectived/.injectived"

	// Snapshot configuration
	SnapshotInterval  time.Duration // How often to create snapshots
	BackupDir         string        // Where to store snapshots
	RetentionCount    int           // Number of snapshots to keep
	PruneBeforeBackup bool          // Whether to run cosmprund before backup

	// Node configuration
	RPCEndpoint string // e.g., "http://localhost:26657"
	SyncTimeout time.Duration

	// Monitoring
	HealthPort  string // HTTP health check port
	MetricsPort string // Prometheus metrics port

	// Zabbix integration (optional)
	ZabbixServer string // Zabbix server/proxy address
	ZabbixHost   string // Host name in Zabbix

	// Logging
	LogLevel  string // debug, info, warn, error
	LogFormat string // json, console
}

func LoadConfig() (*Config, error) {
	// Define flags
	chainID := flag.String("chain-id", getEnv("CHAIN_ID", ""), "Chain identifier (e.g., injective-1)")
	binary := flag.String("binary", getEnv("BINARY", ""), "Chain binary name (e.g., injectived)")
	homeDir := flag.String("home-dir", getEnv("HOME_DIR", ""), "Chain home directory")
	snapshotInterval := flag.Duration("snapshot-interval", getEnvDuration("SNAPSHOT_INTERVAL", 24*time.Hour), "Snapshot creation interval")
	backupDir := flag.String("backup-dir", getEnv("BACKUP_DIR", ""), "Backup directory (defaults to {HOME_DIR}/backups/{CHAIN_ID})")
	retentionCount := flag.Int("retention-count", getEnvInt("RETENTION_COUNT", 2), "Number of snapshots to keep")
	pruneBeforeBackup := flag.Bool("prune", getEnvBool("PRUNE_BEFORE_BACKUP", true), "Run cosmprund before backup")
	rpcEndpoint := flag.String("rpc-endpoint", getEnv("RPC_ENDPOINT", "http://localhost:26657"), "Node RPC endpoint")
	syncTimeout := flag.Duration("sync-timeout", getEnvDuration("SYNC_TIMEOUT", 24*time.Hour), "Max time to wait for sync")
	healthPort := flag.String("health-port", getEnv("HEALTH_PORT", "8080"), "Health check port")
	metricsPort := flag.String("metrics-port", getEnv("METRICS_PORT", "9090"), "Prometheus metrics port")
	zabbixServer := flag.String("zabbix-server", getEnv("ZABBIX_SERVER", ""), "Zabbix server/proxy address")
	zabbixHost := flag.String("zabbix-host", getEnv("ZABBIX_HOST", ""), "Host name in Zabbix")
	logLevel := flag.String("log-level", getEnv("LOG_LEVEL", "info"), "Logging level (debug, info, warn, error)")
	logFormat := flag.String("log-format", getEnv("LOG_FORMAT", "json"), "Log format (json, console)")

	// Parse flags
	flag.Parse()

	config := &Config{
		ChainID:           *chainID,
		Binary:            *binary,
		HomeDir:           *homeDir,
		SnapshotInterval:  *snapshotInterval,
		BackupDir:         *backupDir,
		RetentionCount:    *retentionCount,
		PruneBeforeBackup: *pruneBeforeBackup,
		RPCEndpoint:       *rpcEndpoint,
		SyncTimeout:       *syncTimeout,
		HealthPort:        *healthPort,
		MetricsPort:       *metricsPort,
		ZabbixServer:      *zabbixServer,
		ZabbixHost:        *zabbixHost,
		LogLevel:          *logLevel,
		LogFormat:         *logFormat,
	}

	// Validate required fields
	if config.ChainID == "" {
		return nil, fmt.Errorf("--chain-id is required")
	}
	if config.Binary == "" {
		return nil, fmt.Errorf("--binary is required")
	}
	if config.HomeDir == "" {
		return nil, fmt.Errorf("--home-dir is required")
	}
	if config.BackupDir == "" {
		// Default to {HOME_DIR}/backups/{CHAIN_ID}
		config.BackupDir = filepath.Join(config.HomeDir, "backups", config.ChainID)
	}

	return config, nil
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intVal, err := strconv.Atoi(value); err == nil {
			return intVal
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if boolVal, err := strconv.ParseBool(value); err == nil {
			return boolVal
		}
	}
	return defaultValue
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if duration, err := time.ParseDuration(value); err == nil {
			return duration
		}
	}
	return defaultValue
}
