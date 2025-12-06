package main

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// LastSuccessTimestamp records the Unix timestamp of the last successful backup
	LastSuccessTimestamp = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "backup_last_success_timestamp",
		Help: "Unix timestamp of the last successful backup",
	})

	// LastSuccessBlockHeight records the block height of the last successful backup
	LastSuccessBlockHeight = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "backup_last_success_block_height",
		Help: "Block height of the last successful backup",
	})

	// LastBackupSizeBytes records the size of the last backup file in bytes
	LastBackupSizeBytes = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "backup_last_size_bytes",
		Help: "Size of the last backup file in bytes",
	})

	// TotalSuccessfulBackups counts total successful backups
	TotalSuccessfulBackups = promauto.NewCounter(prometheus.CounterOpts{
		Name: "backup_total_success",
		Help: "Total number of successful backups",
	})

	// TotalFailedBackups counts total failed backups with reason label
	TotalFailedBackups = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "backup_total_failures",
		Help: "Total number of failed backups by reason",
	}, []string{"reason"})

	// BackupDuration tracks how long each backup cycle takes
	BackupDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "backup_duration_seconds",
		Help:    "Duration of backup cycle in seconds",
		Buckets: []float64{60, 300, 600, 1200, 1800, 3600, 7200}, // 1m to 2h
	})

	// NodeSyncDuration tracks how long the node takes to sync
	NodeSyncDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "backup_node_sync_duration_seconds",
		Help:    "Duration for node to complete sync in seconds",
		Buckets: []float64{60, 300, 600, 1200, 1800, 3600, 7200}, // 1m to 2h
	})

	// PruneDuration tracks how long pruning takes
	PruneDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "backup_prune_duration_seconds",
		Help:    "Duration of database pruning in seconds",
		Buckets: []float64{10, 30, 60, 120, 300, 600}, // 10s to 10m
	})

	// ArchiveCreationDuration tracks how long tar.gz creation takes
	ArchiveCreationDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "backup_archive_duration_seconds",
		Help:    "Duration of tar.gz archive creation in seconds",
		Buckets: []float64{60, 300, 600, 1200, 1800, 3600}, // 1m to 1h
	})

	// TotalBackupDiskUsage tracks total disk usage of all backups
	TotalBackupDiskUsage = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "backup_disk_usage_bytes",
		Help: "Total disk usage of all backup files in bytes",
	})

	// OldestBackupAge tracks the age of the oldest backup
	OldestBackupAge = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "backup_oldest_age_seconds",
		Help: "Age of the oldest backup in seconds",
	})

	// BackupCount tracks the current number of backup files
	BackupCount = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "backup_count",
		Help: "Current number of backup files",
	})

	// LastFailureTimestamp records when the last failure occurred
	LastFailureTimestamp = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "backup_last_failure_timestamp",
		Help: "Unix timestamp of the last backup failure",
	})
)

// RecordSuccess updates metrics for a successful backup
func RecordSuccess(blockHeight int64, backupSizeBytes int64) {
	LastSuccessTimestamp.SetToCurrentTime()
	LastSuccessBlockHeight.Set(float64(blockHeight))
	LastBackupSizeBytes.Set(float64(backupSizeBytes))
	TotalSuccessfulBackups.Inc()
}

// RecordFailure updates metrics for a failed backup
func RecordFailure(reason string) {
	TotalFailedBackups.WithLabelValues(reason).Inc()
	LastFailureTimestamp.SetToCurrentTime()
}
