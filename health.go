package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
)

type HealthServer struct {
	service *SnapshotService
	logger  *zap.Logger
}

type HealthResponse struct {
	Status           string    `json:"status"`
	ChainID          string    `json:"chain_id"`
	LastBackupTime   time.Time `json:"last_backup_time,omitempty"`
	LastBackupError  string    `json:"last_backup_error,omitempty"`
	NodeRunning      bool      `json:"node_running"`
	CreatingBackup   bool      `json:"creating_backup"`
	NextBackupIn     string    `json:"next_backup_in,omitempty"`
	SnapshotInterval string    `json:"snapshot_interval"`
}

func NewHealthServer(service *SnapshotService, logger *zap.Logger) *HealthServer {
	return &HealthServer{
		service: service,
		logger:  logger,
	}
}

func (h *HealthServer) Start(healthPort, metricsPort string) error {
	// Health check endpoints
	healthMux := http.NewServeMux()
	healthMux.HandleFunc("/health", h.handleHealth)
	healthMux.HandleFunc("/status", h.handleStatus)

	// Metrics endpoint
	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())

	// Start both servers
	go func() {
		h.logger.Info("Starting health server", zap.String("port", healthPort))
		if err := http.ListenAndServe(":"+healthPort, healthMux); err != nil {
			h.logger.Error("Health server failed", zap.Error(err))
		}
	}()

	go func() {
		h.logger.Info("Starting metrics server", zap.String("port", metricsPort))
		if err := http.ListenAndServe(":"+metricsPort, metricsMux); err != nil {
			h.logger.Error("Metrics server failed", zap.Error(err))
		}
	}()

	return nil
}

func (h *HealthServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	healthy := h.service.IsHealthy()

	status := "healthy"
	statusCode := http.StatusOK
	if !healthy {
		status = "unhealthy"
		statusCode = http.StatusServiceUnavailable
	}

	// Update Prometheus metric
	UpdateServiceHealth(h.service.config.ChainID, healthy)

	response := map[string]string{
		"status": status,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(response)
}

func (h *HealthServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	var nextBackupIn string
	if !h.service.lastBackupTime.IsZero() {
		nextBackup := h.service.lastBackupTime.Add(h.service.config.SnapshotInterval)
		timeUntil := time.Until(nextBackup)
		if timeUntil > 0 {
			nextBackupIn = timeUntil.Round(time.Second).String()
		} else {
			nextBackupIn = "overdue"
		}
	} else {
		nextBackupIn = "first snapshot pending"
	}

	status := "healthy"
	if !h.service.IsHealthy() {
		status = "unhealthy"
	}

	var lastError string
	if h.service.lastBackupError != nil {
		lastError = h.service.lastBackupError.Error()
	}

	// Update real-time metrics
	UpdateNodeRunning(h.service.config.ChainID, h.service.isNodeRunning)
	UpdateBackupCreating(h.service.config.ChainID, h.service.isCreatingBackup)

	response := HealthResponse{
		Status:           status,
		ChainID:          h.service.config.ChainID,
		LastBackupTime:   h.service.lastBackupTime,
		LastBackupError:  lastError,
		NodeRunning:      h.service.isNodeRunning,
		CreatingBackup:   h.service.isCreatingBackup,
		NextBackupIn:     nextBackupIn,
		SnapshotInterval: h.service.config.SnapshotInterval.String(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
