package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const banner = `
  ____             _                  _   _           _         _____                 _
 |  _ \           | |                | \ | |         | |       / ____|               (_)
 | |_) | __ _  ___| | ___   _ _ __   |  \| | ___   __| | ___  | (___   ___ _ ____   ___  ___ ___
 |  _ < / _` +
	` / __| |/ / | | | '_ \  | . ` + "`" + ` |/ _ \ / _` + "`" + ` |/ _ \  \___ \ / _ \ '__\ \ / / |/ __/ _ \
 | |_) | (_| | (__|   <| |_| | |_) | | |\  | (_) | (_| |  __/  ____) |  __/ |   \ V /| | (_|  __/
 |____/ \__,_|\___|_|\_\\__,_| .__/  |_| \_|\___/ \__,_|\___| |_____/ \___|_|    \_/ |_|\___\___|
                             | |
                             |_|
`

func main() {
	// Handle --help flag
	if len(os.Args) > 1 && (os.Args[1] == "--help" || os.Args[1] == "-h" || os.Args[1] == "help") {
		showHelp()
		os.Exit(0)
	}

	fmt.Println(banner)

	// Load configuration
	config, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	// Setup logger
	logger := setupLogger(config.LogLevel, config.LogFormat)
	defer logger.Sync()

	logger.Info("Starting Cosmos Snapshot Service",
		zap.String("chain_id", config.ChainID),
		zap.String("binary", config.Binary),
		zap.String("home_dir", config.HomeDir),
		zap.Duration("snapshot_interval", config.SnapshotInterval),
	)

	// Create snapshot service
	service, err := NewSnapshotService(config, logger)
	if err != nil {
		logger.Fatal("Failed to create snapshot service", zap.Error(err))
	}

	// Create context with cancellation
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle shutdown signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Start health/metrics server
	go func() {
		if err := service.StartHealthServer(); err != nil {
			logger.Error("Health server failed", zap.Error(err))
		}
	}()

	// Give health server time to start
	time.Sleep(100 * time.Millisecond)
	logger.Info("Health and metrics servers started",
		zap.String("health_port", config.HealthPort),
		zap.String("metrics_port", config.MetricsPort),
	)

	// Start snapshot loop in background
	errChan := make(chan error, 1)
	go func() {
		errChan <- service.Run(ctx)
	}()

	// Wait for shutdown signal or error
	select {
	case <-sigChan:
		logger.Info("Received shutdown signal, stopping gracefully...")
		cancel()
		// Give service time to cleanup
		time.Sleep(2 * time.Second)
	case err := <-errChan:
		if err != nil {
			logger.Error("Snapshot service failed", zap.Error(err))
			os.Exit(1)
		}
	}

	logger.Info("Snapshot service stopped")
}

func setupLogger(level, format string) *zap.Logger {
	var config zap.Config

	if format == "json" {
		config = zap.NewProductionConfig()
	} else {
		config = zap.NewDevelopmentConfig()
		config.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}

	// Parse log level
	var zapLevel zapcore.Level
	switch level {
	case "debug":
		zapLevel = zapcore.DebugLevel
	case "info":
		zapLevel = zapcore.InfoLevel
	case "warn":
		zapLevel = zapcore.WarnLevel
	case "error":
		zapLevel = zapcore.ErrorLevel
	default:
		zapLevel = zapcore.InfoLevel
	}
	config.Level = zap.NewAtomicLevelAt(zapLevel)

	logger, err := config.Build()
	if err != nil {
		panic(fmt.Sprintf("Failed to build logger: %v", err))
	}

	return logger
}

func showHelp() {
	fmt.Println(banner)
	fmt.Println("Cosmos Snapshot Service")
	fmt.Println("Automated snapshot creation for Cosmos SDK blockchain nodes")
	fmt.Println()
	fmt.Println("USAGE:")
	fmt.Println("  snapshot-service [flags]")
	fmt.Println()
	fmt.Println("FLAGS:")
	fmt.Println()
	fmt.Println("  Required:")
	fmt.Println("    --chain-id string        Chain identifier (e.g., injective-1)")
	fmt.Println("    --binary string          Chain binary name (e.g., injectived)")
	fmt.Println("    --home-dir string        Chain home directory (e.g., /home/injectived/.injectived)")
	fmt.Println()
	fmt.Println("  Snapshot Configuration:")
	fmt.Println("    --snapshot-interval duration   How often to create snapshots (default: 24h)")
	fmt.Println("    --backup-dir string           Where to store snapshots (default: {HOME_DIR}/backups/{CHAIN_ID})")
	fmt.Println("    --retention-count int         Number of snapshots to keep (default: 2)")
	fmt.Println("    --prune                       Run cosmprund before backup (default: true)")
	fmt.Println()
	fmt.Println("  Node Configuration:")
	fmt.Println("    --rpc-endpoint string    Node RPC endpoint (default: http://localhost:26657)")
	fmt.Println("    --sync-timeout duration  Max time to wait for sync (default: 24h)")
	fmt.Println()
	fmt.Println("  Monitoring:")
	fmt.Println("    --health-port string     Health check port (default: 8080)")
	fmt.Println("    --metrics-port string    Prometheus metrics port (default: 9090)")
	fmt.Println("    --zabbix-server string   Zabbix server/proxy address (optional)")
	fmt.Println("    --zabbix-host string     Host name in Zabbix (optional)")
	fmt.Println()
	fmt.Println("  Logging:")
	fmt.Println("    --log-level string       Logging level: debug, info, warn, error (default: info)")
	fmt.Println("    --log-format string      Log format: json, console (default: json)")
	fmt.Println()
	fmt.Println("  Help:")
	fmt.Println("    --help, -h               Show this help message")
	fmt.Println()
	fmt.Println("ENVIRONMENT VARIABLES:")
	fmt.Println("  All flags can also be set via environment variables (uppercase, with underscores).")
	fmt.Println("  Flags take precedence over environment variables.")
	fmt.Println()
	fmt.Println("  Examples:")
	fmt.Println("    --chain-id      → CHAIN_ID")
	fmt.Println("    --home-dir      → HOME_DIR")
	fmt.Println("    --snapshot-interval → SNAPSHOT_INTERVAL")
	fmt.Println()
	fmt.Println("ENDPOINTS:")
	fmt.Println("  Health:   http://localhost:{HEALTH_PORT}/health")
	fmt.Println("  Status:   http://localhost:{HEALTH_PORT}/status")
	fmt.Println("  Metrics:  http://localhost:{METRICS_PORT}/metrics")
	fmt.Println()
	fmt.Println("EXAMPLES:")
	fmt.Println()
	fmt.Println("  # Using flags")
	fmt.Println("  snapshot-service \\")
	fmt.Println("    --chain-id injective-1 \\")
	fmt.Println("    --binary injectived \\")
	fmt.Println("    --home-dir /home/injectived/.injectived")
	fmt.Println()
	fmt.Println("  # Using environment variables")
	fmt.Println("  export CHAIN_ID=injective-1")
	fmt.Println("  export BINARY=injectived")
	fmt.Println("  export HOME_DIR=/home/injectived/.injectived")
	fmt.Println("  snapshot-service")
	fmt.Println()
	fmt.Println("  # Mix of both (flags override env vars)")
	fmt.Println("  export CHAIN_ID=injective-1")
	fmt.Println("  snapshot-service --binary injectived --home-dir /data")
	fmt.Println()
}
