package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/tidwall/gjson"
)

const (
	asciiArt = `
  ____             _                  _   _           _         _____                 _
 |  _ \           | |                | \ | |         | |       / ____|               (_)
 | |_) | __ _  ___| | ___   _ _ __   |  \| | ___   __| | ___  | (___   ___ _ ____   ___  ___ ___
 |  _ < / _` + "`" + ` / __| |/ / | | | '_ \  | . ` + "`" + ` |/ _ \ / _` + "`" + ` |/ _ \  \___ \ / _ \ '__\ \ / / |/ __/ _ \
 | |_) | (_| | (__|   <| |_| | |_) | | |\  | (_) | (_| |  __/  ____) |  __/ |   \ V /| | (_|  __/
 |____/ \__,_|\___|_|\_\\__,_| .__/  |_| \_|\___/ \__,_|\___| |_____/ \___|_|    \_/ |_|\___\___|
                             | |
                             |_|
`
)

// Config holds all environment-based configuration
type Config struct {
	Binary       string // injectived, gaiad, etc.
	HomeDir      string // /home/injectived/.injectived
	BackupDir    string // /home/injectived/.injectived/backups
	StatusURL    string // http://localhost:26657/status
	PollInterval time.Duration
	ZabbixProxy  string
	Host         string
	KeepBackups  int // Number of backups to keep
	MetricsPort  int // Port for Prometheus metrics endpoint
}

func main() {
	fmt.Print(asciiArt)

	// Load configuration from environment
	cfg := loadConfig()

	// Setup signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		logInfo("Received shutdown signal, exiting gracefully...")
		cancel()
	}()

	// Create backup directory
	if err := os.MkdirAll(cfg.BackupDir, 0755); err != nil {
		logError(fmt.Sprintf("Failed to create backup directory: %v", err))
		os.Exit(1)
	}

	// Start metrics server
	go startMetricsServer(cfg.MetricsPort)
	logInfo(fmt.Sprintf("Metrics server started on :%d/metrics", cfg.MetricsPort))

	// Main backup loop
	runBackupLoop(ctx, cfg)

	logInfo("Shutdown complete")
}

// loadConfig reads configuration from environment variables
func loadConfig() Config {
	return Config{
		Binary:       getEnv("BINARY", "injectived"),
		HomeDir:      getEnv("HOME_DIR", "/home/injectived/.injectived"),
		BackupDir:    getEnv("BACKUP_DIR", "/home/injectived/.injectived/backups"),
		StatusURL:    getEnv("STATUS_URL", "http://localhost:26657/status"),
		PollInterval: getDuration("POLL_INTERVAL", 5*time.Second),
		ZabbixProxy:  getEnv("ZABBIX_PROXY", ""),
		Host:         getEnv("HOST", ""),
		KeepBackups:  getInt("KEEP_BACKUPS", 2),
		MetricsPort:  getInt("METRICS_PORT", 9090),
	}
}

// startMetricsServer starts the HTTP server for Prometheus metrics
func startMetricsServer(port int) {
	http.Handle("/metrics", promhttp.Handler())
	addr := fmt.Sprintf(":%d", port)
	if err := http.ListenAndServe(addr, nil); err != nil {
		logError(fmt.Sprintf("Metrics server failed: %v", err))
	}
}

// runBackupLoop executes the backup cycle in an infinite loop
func runBackupLoop(ctx context.Context, cfg Config) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
			runBackupCycle(ctx, cfg)
		}
	}
}

// runBackupCycle performs one complete backup cycle
func runBackupCycle(ctx context.Context, cfg Config) {
	cycleStart := time.Now()

	// Step 1: Start the node
	logInfo("Starting backup node...")
	cmd, err := startNode(ctx, cfg)
	if err != nil {
		logError(fmt.Sprintf("Failed to start node: %v", err))
		RecordFailure("node_start_failed")
		return
	}

	// Step 2: Wait for node to catch up
	logInfo("Waiting for node to finish catching up...")
	syncStart := time.Now()
	if !waitForSync(ctx, cfg) {
		logWarn("Node sync check interrupted")
		stopNode(cmd)
		RecordFailure("sync_interrupted")
		return
	}
	NodeSyncDuration.Observe(time.Since(syncStart).Seconds())

	logInfo("Node has finished catching up")
	time.Sleep(10 * time.Second)

	// Step 3: Get block info for backup filename
	blockHeight, blockTime := getBlockInfo(cfg)
	blockHeightInt, _ := strconv.ParseInt(blockHeight, 10, 64)

	// Step 4: Stop the node
	logInfo("Stopping backup node...")
	stopNode(cmd)
	logInfo("Backup node stopped")

	// Step 5: Prune the database
	logInfo("Pruning database...")
	pruneStart := time.Now()
	pruneDatabase(cfg)
	PruneDuration.Observe(time.Since(pruneStart).Seconds())

	// Step 6: Create backup
	logInfo("Creating backup archive...")
	archiveStart := time.Now()
	backupFile, backupSize := createBackup(cfg, blockHeight, blockTime)
	if backupFile == "" {
		logError("Backup creation failed")
		RecordFailure("archive_creation_failed")
		return
	}
	ArchiveCreationDuration.Observe(time.Since(archiveStart).Seconds())

	// Step 7: Cleanup old backups and update disk metrics
	logInfo("Cleaning up old backups...")
	cleanupOldBackups(cfg)
	updateDiskMetrics(cfg)

	// Step 8: Notify Zabbix
	notifyZabbix(cfg)

	// Record success metrics
	BackupDuration.Observe(time.Since(cycleStart).Seconds())
	RecordSuccess(blockHeightInt, backupSize)

	logInfo(fmt.Sprintf("Backup cycle completed: %s", backupFile))
}

// startNode starts the blockchain node process
func startNode(ctx context.Context, cfg Config) (*exec.Cmd, error) {
	cmd := exec.CommandContext(ctx, cfg.Binary, "start", "--home", cfg.HomeDir)
	cmd.Stdout = nil // Suppress stdout
	cmd.Stderr = nil // Suppress stderr

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	return cmd, nil
}

// waitForSync polls the node status until catching_up is false
func waitForSync(ctx context.Context, cfg Config) bool {
	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			// Try to fetch status
			cmd := exec.Command("curl", "-s", "-m", "5", cfg.StatusURL)
			output, err := cmd.Output()
			if err != nil {
				continue // Ignore errors, keep polling
			}

			// Parse catching_up field
			catchingUp := gjson.GetBytes(output, "result.sync_info.catching_up")
			if catchingUp.Exists() && catchingUp.String() == "false" {
				return true
			}
		}
	}
}

// getBlockInfo retrieves the current block height and time
func getBlockInfo(cfg Config) (string, string) {
	cmd := exec.Command("curl", "-s", cfg.StatusURL)
	output, err := cmd.Output()
	if err != nil {
		return "unknown", "unknown"
	}

	height := gjson.GetBytes(output, "result.sync_info.latest_block_height").String()
	blockTime := gjson.GetBytes(output, "result.sync_info.latest_block_time").String()

	return height, blockTime
}

// stopNode gracefully terminates the node process
func stopNode(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}

	// Send SIGTERM
	cmd.Process.Signal(syscall.SIGTERM)

	// Wait for process to exit (with timeout)
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	select {
	case <-done:
		// Process exited
	case <-time.After(30 * time.Second):
		// Force kill if not stopped after 30s
		cmd.Process.Kill()
		<-done
	}
}

// pruneDatabase runs cosmprund to prune the database
func pruneDatabase(cfg Config) {
	dataDir := filepath.Join(cfg.HomeDir, "data")
	cmd := exec.Command("cosmprund", "prune", dataDir)
	if err := cmd.Run(); err != nil {
		logWarn(fmt.Sprintf("Pruning failed (non-critical): %v", err))
	}
}

// createBackup creates a tar.gz archive of data and wasm directories
// Returns filename and file size in bytes
func createBackup(cfg Config, blockHeight, blockTime string) (string, int64) {
	// Sanitize blockTime for filename (remove colons, etc.)
	sanitized := strings.ReplaceAll(blockTime, ":", "-")
	sanitized = strings.ReplaceAll(sanitized, ".", "-")

	filename := fmt.Sprintf("%s-%s-%s.tar.gz", cfg.Binary, blockHeight, sanitized)
	backupPath := filepath.Join(cfg.BackupDir, filename)

	// Create tar archive
	cmd := exec.Command("tar", "-czvf", backupPath,
		"-C", cfg.HomeDir,
		"data", "wasm")

	if err := cmd.Run(); err != nil {
		logError(fmt.Sprintf("Backup creation failed: %v", err))
		return "", 0
	}

	// Get file size
	fileInfo, err := os.Stat(backupPath)
	if err != nil {
		logWarn(fmt.Sprintf("Failed to get backup file size: %v", err))
		return filename, 0
	}

	return filename, fileInfo.Size()
}

// cleanupOldBackups keeps only the N newest backup files
func cleanupOldBackups(cfg Config) {
	files, err := os.ReadDir(cfg.BackupDir)
	if err != nil {
		logError(fmt.Sprintf("Failed to read backup directory: %v", err))
		return
	}

	// Filter tar.gz files and sort by modification time
	type fileInfo struct {
		name    string
		modTime time.Time
	}

	var backups []fileInfo
	for _, f := range files {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".tar.gz") {
			info, err := f.Info()
			if err != nil {
				continue
			}
			backups = append(backups, fileInfo{
				name:    f.Name(),
				modTime: info.ModTime(),
			})
		}
	}

	// Sort by modification time (newest first)
	sort.Slice(backups, func(i, j int) bool {
		return backups[i].modTime.After(backups[j].modTime)
	})

	// Delete old backups (keep only N newest)
	for i := cfg.KeepBackups; i < len(backups); i++ {
		path := filepath.Join(cfg.BackupDir, backups[i].name)
		if err := os.Remove(path); err != nil {
			logWarn(fmt.Sprintf("Failed to remove old backup %s: %v", backups[i].name, err))
		} else {
			logInfo(fmt.Sprintf("Removed old backup: %s", backups[i].name))
		}
	}
}

// updateDiskMetrics calculates and updates disk usage metrics
func updateDiskMetrics(cfg Config) {
	files, err := os.ReadDir(cfg.BackupDir)
	if err != nil {
		logWarn(fmt.Sprintf("Failed to read backup directory for metrics: %v", err))
		return
	}

	var totalSize int64
	var oldestTime time.Time
	count := 0

	for _, f := range files {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".tar.gz") {
			info, err := f.Info()
			if err != nil {
				continue
			}

			count++
			totalSize += info.Size()

			if oldestTime.IsZero() || info.ModTime().Before(oldestTime) {
				oldestTime = info.ModTime()
			}
		}
	}

	// Update metrics
	TotalBackupDiskUsage.Set(float64(totalSize))
	BackupCount.Set(float64(count))

	if !oldestTime.IsZero() {
		ageSeconds := time.Since(oldestTime).Seconds()
		OldestBackupAge.Set(ageSeconds)
	}
}

// notifyZabbix sends a notification to Zabbix
func notifyZabbix(cfg Config) {
	if cfg.ZabbixProxy == "" || cfg.Host == "" {
		return // Skip if not configured
	}

	key := fmt.Sprintf("backup.%s.status", cfg.Binary)
	cmd := exec.Command("zabbix_sender",
		"-z", cfg.ZabbixProxy,
		"-s", cfg.Host,
		"-k", key,
		"-o", "1")

	if err := cmd.Run(); err != nil {
		logWarn(fmt.Sprintf("Zabbix notification failed (non-critical): %v", err))
	}
}

// Logging functions
func logInfo(msg string) {
	log("INFO", msg)
}

func logWarn(msg string) {
	log("WARN", msg)
}

func logError(msg string) {
	log("ERROR", msg)
}

func log(level, msg string) {
	timestamp := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	fmt.Printf("[%s] [%s] %s\n", timestamp, level, msg)
}

// Helper functions for environment variables
func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getDuration(key string, defaultVal time.Duration) time.Duration {
	if val := os.Getenv(key); val != "" {
		if d, err := time.ParseDuration(val); err == nil {
			return d
		}
	}
	return defaultVal
}

func getInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		var i int
		if _, err := fmt.Sscanf(val, "%d", &i); err == nil {
			return i
		}
	}
	return defaultVal
}
