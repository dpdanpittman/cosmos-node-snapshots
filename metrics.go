package main

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// Snapshot success counter
	SnapshotSuccessTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "snapshot_success_total",
			Help: "Total number of successful snapshots created",
		},
		[]string{"chain_id"},
	)

	// Snapshot error counter
	SnapshotErrorTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "snapshot_error_total",
			Help: "Total number of snapshot failures",
		},
		[]string{"chain_id", "error_type"},
	)

	// Last successful snapshot timestamp
	LastSnapshotTimestamp = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "snapshot_last_success_timestamp",
			Help: "Unix timestamp of last successful snapshot",
		},
		[]string{"chain_id"},
	)

	// Snapshot duration
	SnapshotDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "snapshot_duration_seconds",
			Help:    "Time taken to create snapshot (full cycle)",
			Buckets: []float64{60, 300, 600, 1800, 3600, 7200}, // 1min to 2hrs
		},
		[]string{"chain_id"},
	)

	// Snapshot size
	SnapshotSize = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "snapshot_size_megabytes",
			Help: "Size of last created snapshot in MB",
		},
		[]string{"chain_id"},
	)

	// Service health
	SnapshotServiceHealth = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "snapshot_service_health_status",
			Help: "Health status of snapshot service (1=healthy, 0=unhealthy)",
		},
		[]string{"chain_id"},
	)

	// Node running status
	NodeRunningStatus = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "snapshot_node_running",
			Help: "Whether the backup node is currently running (1=running, 0=stopped)",
		},
		[]string{"chain_id"},
	)

	// Backup creation status
	BackupCreationStatus = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "snapshot_backup_creating",
			Help: "Whether a backup is currently being created (1=creating, 0=idle)",
		},
		[]string{"chain_id"},
	)
)

func InitMetrics(chainID string) {
	// Initialize all metrics with default values so they appear immediately
	SnapshotSuccessTotal.WithLabelValues(chainID).Add(0)
	SnapshotErrorTotal.WithLabelValues(chainID, "unknown").Add(0)
	LastSnapshotTimestamp.WithLabelValues(chainID).Set(0)
	SnapshotSize.WithLabelValues(chainID).Set(0)
	SnapshotServiceHealth.WithLabelValues(chainID).Set(1)
	NodeRunningStatus.WithLabelValues(chainID).Set(0)
	BackupCreationStatus.WithLabelValues(chainID).Set(0)
}

func RecordSnapshotSuccess(chainID string) {
	SnapshotSuccessTotal.WithLabelValues(chainID).Inc()
}

func RecordSnapshotError(chainID, errorType string) {
	SnapshotErrorTotal.WithLabelValues(chainID, errorType).Inc()
}

func UpdateLastSnapshotTime(chainID string) {
	LastSnapshotTimestamp.WithLabelValues(chainID).SetToCurrentTime()
}

func RecordSnapshotDuration(chainID string, seconds float64) {
	SnapshotDuration.WithLabelValues(chainID).Observe(seconds)
}

func RecordSnapshotSize(chainID string, sizeMB float64) {
	SnapshotSize.WithLabelValues(chainID).Set(sizeMB)
}

func UpdateServiceHealth(chainID string, healthy bool) {
	if healthy {
		SnapshotServiceHealth.WithLabelValues(chainID).Set(1)
	} else {
		SnapshotServiceHealth.WithLabelValues(chainID).Set(0)
	}
}

func UpdateNodeRunning(chainID string, running bool) {
	if running {
		NodeRunningStatus.WithLabelValues(chainID).Set(1)
	} else {
		NodeRunningStatus.WithLabelValues(chainID).Set(0)
	}
}

func UpdateBackupCreating(chainID string, creating bool) {
	if creating {
		BackupCreationStatus.WithLabelValues(chainID).Set(1)
	} else {
		BackupCreationStatus.WithLabelValues(chainID).Set(0)
	}
}
