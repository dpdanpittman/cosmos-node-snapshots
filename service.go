package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
)

type SnapshotService struct {
	config       *Config
	logger       *zap.Logger
	healthServer *HealthServer

	// State
	nodeProcess      *exec.Cmd
	isNodeRunning    bool
	isCreatingBackup bool
	lastBackupTime   time.Time
	lastBackupError  error
}

type NodeStatus struct {
	Result struct {
		SyncInfo struct {
			CatchingUp       bool   `json:"catching_up"`
			LatestBlockHeight string `json:"latest_block_height"`
			LatestBlockTime   string `json:"latest_block_time"`
		} `json:"sync_info"`
	} `json:"result"`
}

func NewSnapshotService(config *Config, logger *zap.Logger) (*SnapshotService, error) {
	// Create backup directory if it doesn't exist
	if err := os.MkdirAll(config.BackupDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create backup directory: %w", err)
	}

	service := &SnapshotService{
		config: config,
		logger: logger,
	}

	// Create health server
	service.healthServer = NewHealthServer(service, logger)

	// Initialize metrics
	InitMetrics(config.ChainID)

	return service, nil
}

func (s *SnapshotService) Run(ctx context.Context) error {
	s.logger.Info("Starting continuous snapshot loop")

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("Snapshot loop stopped by context")
			s.stopNode() // Clean shutdown
			return ctx.Err()
		default:
			if err := s.createSnapshot(ctx); err != nil {
				s.logger.Error("Snapshot creation failed", zap.Error(err))
				s.lastBackupError = err
				RecordSnapshotError(s.config.ChainID, categorizeError(err))
			} else {
				s.lastBackupTime = time.Now()
				s.lastBackupError = nil
				s.logger.Info("Snapshot created successfully, starting next cycle",
					zap.Time("timestamp", s.lastBackupTime),
				)
			}

			// Immediately continue to next cycle (no wait)
			// The sync process itself provides the natural delay
		}
	}
}

func (s *SnapshotService) createSnapshot(ctx context.Context) error {
	startTime := time.Now()
	s.logger.Info("Starting snapshot creation")
	defer func() {
		duration := time.Since(startTime).Seconds()
		RecordSnapshotDuration(s.config.ChainID, duration)
	}()

	// Step 1: Start the node
	if err := s.startNode(ctx); err != nil {
		return fmt.Errorf("failed to start node: %w", err)
	}

	// Step 2: Wait for node to sync
	blockHeight, blockTime, err := s.waitForSync(ctx)
	if err != nil {
		s.stopNode()
		return fmt.Errorf("failed to wait for sync: %w", err)
	}

	s.logger.Info("Node synced",
		zap.String("block_height", blockHeight),
		zap.String("block_time", blockTime),
	)

	// Wait 10 seconds to ensure stability
	s.logger.Info("Waiting 10 seconds before stopping node")
	time.Sleep(10 * time.Second)

	// Step 3: Stop the node
	if err := s.stopNode(); err != nil {
		return fmt.Errorf("failed to stop node: %w", err)
	}

	// Mark that we're creating backup (for health checks)
	s.isCreatingBackup = true
	defer func() { s.isCreatingBackup = false }()

	// Step 4: Create temp working directory for safe pruning/archiving
	timestamp := time.Now().Format("20060102-150405")
	tempWorkDir := filepath.Join(s.config.HomeDir, "tmp", fmt.Sprintf("snapshot-work-%s", timestamp))

	s.logger.Info("Creating temp working directory", zap.String("path", tempWorkDir))
	if err := os.MkdirAll(tempWorkDir, 0755); err != nil {
		return fmt.Errorf("failed to create temp working directory: %w", err)
	}

	// Ensure temp directory is cleaned up even if we fail
	defer func() {
		s.logger.Info("Cleaning up temp working directory", zap.String("path", tempWorkDir))
		if err := os.RemoveAll(tempWorkDir); err != nil {
			s.logger.Warn("Failed to cleanup temp working directory", zap.Error(err))
		}
	}()

	// Step 5: Copy database and wasm to temp directory
	if err := s.copyToTemp(tempWorkDir); err != nil {
		return fmt.Errorf("failed to copy data to temp directory: %w", err)
	}

	// Step 6: Prune (optional) - work on temp copy, not live database
	if s.config.PruneBeforeBackup {
		tempDataDir := filepath.Join(tempWorkDir, "data")
		if err := s.pruneDatabase(tempDataDir); err != nil {
			s.logger.Warn("Failed to prune database", zap.Error(err))
			// Continue anyway - pruning failure shouldn't stop backup
		}
	}

	// Step 7: Create backup from temp directory
	backupPath, err := s.backupDatabase(blockHeight, blockTime, tempWorkDir)
	if err != nil {
		return fmt.Errorf("failed to backup database: %w", err)
	}

	// Step 8: Record metrics
	s.recordBackupMetrics(backupPath)

	// Step 9: Cleanup old backups
	if err := s.cleanupOldBackups(); err != nil {
		s.logger.Warn("Failed to cleanup old backups", zap.Error(err))
		// Don't fail the whole snapshot for this
	}

	// Step 10: Notify Zabbix (if configured)
	s.notifyZabbix(blockHeight)

	RecordSnapshotSuccess(s.config.ChainID)
	UpdateLastSnapshotTime(s.config.ChainID)

	return nil
}

func (s *SnapshotService) startNode(ctx context.Context) error {
	s.logger.Info("Starting node", zap.String("binary", s.config.Binary))

	cmd := exec.CommandContext(ctx, s.config.Binary, "start", "--home", s.config.HomeDir)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start node: %w", err)
	}

	s.nodeProcess = cmd
	s.isNodeRunning = true

	// Give node time to start
	time.Sleep(5 * time.Second)

	return nil
}

func (s *SnapshotService) waitForSync(ctx context.Context) (string, string, error) {
	s.logger.Info("Waiting for node to sync")

	timeout := time.After(s.config.SyncTimeout)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-timeout:
			return "", "", fmt.Errorf("sync timeout after %v", s.config.SyncTimeout)
		case <-ticker.C:
			status, err := s.getNodeStatus()
			if err != nil {
				// Node might not be ready yet, keep trying
				continue
			}

			if !status.Result.SyncInfo.CatchingUp {
				s.logger.Info("Node finished syncing")
				return status.Result.SyncInfo.LatestBlockHeight,
					status.Result.SyncInfo.LatestBlockTime,
					nil
			}

			s.logger.Debug("Node still catching up",
				zap.String("height", status.Result.SyncInfo.LatestBlockHeight),
			)
		}
	}
}

func (s *SnapshotService) getNodeStatus() (*NodeStatus, error) {
	resp, err := http.Get(s.config.RPCEndpoint + "/status")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var status NodeStatus
	if err := json.Unmarshal(body, &status); err != nil {
		return nil, err
	}

	return &status, nil
}

func (s *SnapshotService) stopNode() error {
	s.logger.Info("Stopping node")

	if s.nodeProcess == nil || !s.isNodeRunning {
		return nil
	}

	// Send SIGTERM for graceful shutdown
	if err := s.nodeProcess.Process.Signal(os.Interrupt); err != nil {
		s.logger.Warn("Failed to send interrupt signal", zap.Error(err))
	}

	// Wait for process to exit (with timeout)
	done := make(chan error, 1)
	go func() {
		done <- s.nodeProcess.Wait()
	}()

	select {
	case err := <-done:
		if err != nil && !strings.Contains(err.Error(), "signal: interrupt") {
			s.logger.Warn("Node process exited with error", zap.Error(err))
		}
	case <-time.After(30 * time.Second):
		s.logger.Warn("Node didn't stop gracefully, killing")
		s.nodeProcess.Process.Kill()
		s.nodeProcess.Wait()
	}

	s.isNodeRunning = false
	s.nodeProcess = nil

	s.logger.Info("Node stopped")
	return nil
}

func (s *SnapshotService) copyToTemp(tempWorkDir string) error {
	s.logger.Info("Copying data and wasm directories to temp location",
		zap.String("source", s.config.HomeDir),
		zap.String("dest", tempWorkDir),
	)

	// Copy data directory
	dataSource := filepath.Join(s.config.HomeDir, "data")
	dataDest := filepath.Join(tempWorkDir, "data")

	if _, err := os.Stat(dataSource); err == nil {
		s.logger.Info("Copying data directory", zap.String("source", dataSource))
		// Use cp -a to preserve permissions and copy recursively
		cmd := exec.Command("cp", "-a", dataSource, dataDest)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("failed to copy data directory: %w (output: %s)", err, string(output))
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to stat data directory: %w", err)
	} else {
		s.logger.Warn("Data directory does not exist, skipping", zap.String("path", dataSource))
	}

	// Copy wasm directory (if it exists)
	wasmSource := filepath.Join(s.config.HomeDir, "wasm")
	wasmDest := filepath.Join(tempWorkDir, "wasm")

	if _, err := os.Stat(wasmSource); err == nil {
		s.logger.Info("Copying wasm directory", zap.String("source", wasmSource))
		cmd := exec.Command("cp", "-a", wasmSource, wasmDest)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("failed to copy wasm directory: %w (output: %s)", err, string(output))
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to stat wasm directory: %w", err)
	} else {
		s.logger.Info("Wasm directory does not exist, skipping", zap.String("path", wasmSource))
	}

	s.logger.Info("Successfully copied directories to temp location")
	return nil
}

func (s *SnapshotService) pruneDatabase(dataDir string) error {
	s.logger.Info("Pruning database with cosmprund", zap.String("data_dir", dataDir))

	// Verify data directory exists
	if _, err := os.Stat(dataDir); os.IsNotExist(err) {
		return fmt.Errorf("data directory does not exist: %s", dataDir)
	}

	// Run cosmprund prune <data-dir>
	// Note: This now operates on the temp copy, not the live database
	cmd := exec.Command("cosmprund", "prune", dataDir)

	// Capture output for better error messages
	output, err := cmd.CombinedOutput()
	if err != nil {
		s.logger.Error("cosmprund failed",
			zap.Error(err),
			zap.String("output", string(output)),
			zap.String("data_dir", dataDir),
		)
		return fmt.Errorf("cosmprund failed: %w (output: %s)", err, string(output))
	}

	s.logger.Info("Database pruned successfully", zap.String("output", string(output)))
	return nil
}

func (s *SnapshotService) backupDatabase(blockHeight, blockTime, sourceDir string) (string, error) {
	// Clean block time for filename (remove special chars)
	cleanTime := strings.ReplaceAll(blockTime, ":", "-")
	cleanTime = strings.ReplaceAll(cleanTime, ".", "-")

	filename := fmt.Sprintf("%s-%s-%s.tar.gz", s.config.ChainID, blockHeight, cleanTime)
	backupPath := filepath.Join(s.config.BackupDir, filename)

	// Create temp directory for in-progress archives
	tempDir := filepath.Join(s.config.HomeDir, "tmp")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create temp directory: %w", err)
	}
	tempPath := filepath.Join(tempDir, filename)

	s.logger.Info("Creating backup archive",
		zap.String("source_dir", sourceDir),
		zap.String("temp_path", tempPath),
		zap.String("final_path", backupPath),
		zap.String("height", blockHeight),
	)

	// Create tar.gz from temp working directory (already contains pruned data/wasm)
	cmd := exec.Command("tar", "-czf", tempPath,
		"-C", sourceDir,
		"data", "wasm",
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		// Clean up temp file if tar failed
		os.Remove(tempPath)
		return "", fmt.Errorf("tar failed: %w", err)
	}

	// Move completed archive to backups directory
	if err := os.Rename(tempPath, backupPath); err != nil {
		os.Remove(tempPath)
		return "", fmt.Errorf("failed to move archive to backups directory: %w", err)
	}

	s.logger.Info("Backup archive created successfully", zap.String("path", backupPath))
	return backupPath, nil
}

func (s *SnapshotService) recordBackupMetrics(backupPath string) {
	// Get backup file size
	info, err := os.Stat(backupPath)
	if err != nil {
		s.logger.Warn("Failed to get backup file size", zap.Error(err))
		return
	}

	sizeMB := float64(info.Size()) / 1024 / 1024
	RecordSnapshotSize(s.config.ChainID, sizeMB)

	s.logger.Info("Backup metrics recorded",
		zap.Float64("size_mb", sizeMB),
	)
}

func (s *SnapshotService) cleanupOldBackups() error {
	s.logger.Info("Cleaning up old backups",
		zap.Int("retention_count", s.config.RetentionCount),
	)

	// List all backup files
	files, err := filepath.Glob(filepath.Join(s.config.BackupDir, "*.tar.gz"))
	if err != nil {
		return err
	}

	if len(files) <= s.config.RetentionCount {
		s.logger.Info("No cleanup needed",
			zap.Int("current_count", len(files)),
		)
		return nil
	}

	// Sort by modification time (oldest first)
	sort.Slice(files, func(i, j int) bool {
		infoI, _ := os.Stat(files[i])
		infoJ, _ := os.Stat(files[j])
		return infoI.ModTime().Before(infoJ.ModTime())
	})

	// Delete oldest files
	toDelete := len(files) - s.config.RetentionCount
	for i := 0; i < toDelete; i++ {
		s.logger.Info("Deleting old backup", zap.String("file", files[i]))
		if err := os.Remove(files[i]); err != nil {
			s.logger.Warn("Failed to delete old backup", zap.Error(err))
		}
	}

	return nil
}

func (s *SnapshotService) notifyZabbix(blockHeight string) {
	if s.config.ZabbixServer == "" || s.config.ZabbixHost == "" {
		return
	}

	s.logger.Info("Sending status to Zabbix")

	cmd := exec.Command("zabbix_sender",
		"-z", s.config.ZabbixServer,
		"-s", s.config.ZabbixHost,
		"-k", fmt.Sprintf("snapshot.%s.status", s.config.ChainID),
		"-o", "1",
	)

	if err := cmd.Run(); err != nil {
		s.logger.Warn("Failed to send Zabbix update", zap.Error(err))
	}
}

func (s *SnapshotService) StartHealthServer() error {
	return s.healthServer.Start(s.config.HealthPort, s.config.MetricsPort)
}

func (s *SnapshotService) IsHealthy() bool {
	// Service is healthy if:
	// 1. Node is running (syncing) OR creating backup (actively working)
	// 2. OR if idle, last backup was successful and recent

	// If actively working, we're healthy
	if s.isNodeRunning || s.isCreatingBackup {
		return true
	}

	// If idle and last backup failed, we're unhealthy
	if s.lastBackupError != nil {
		return false
	}

	// If idle and we've never completed a backup, we're still healthy (just started)
	if s.lastBackupTime.IsZero() {
		return true
	}

	// If idle, check that last backup wasn't too long ago
	// In continuous mode, a full cycle (sync + backup) could take hours
	// Allow up to 48 hours since last successful backup
	timeSinceBackup := time.Since(s.lastBackupTime)
	if timeSinceBackup > 48*time.Hour {
		return false
	}

	return true
}

func categorizeError(err error) string {
	errStr := err.Error()

	if strings.Contains(errStr, "timeout") {
		return "timeout"
	}
	if strings.Contains(errStr, "connection") || strings.Contains(errStr, "dial") {
		return "connection_error"
	}
	if strings.Contains(errStr, "no such file") || strings.Contains(errStr, "not found") {
		return "file_error"
	}
	if strings.Contains(errStr, "disk") || strings.Contains(errStr, "space") {
		return "disk_error"
	}

	return "unknown"
}
