package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"explo/src/web/backend/tenant"
)

var ErrScanAlreadyRunning = errors.New("a music library scan is already running")

type Manager struct {
	mu      sync.Mutex
	recoveryMu sync.Mutex
	running map[string]context.CancelFunc
	done    map[string]chan struct{}
	reindexStatus map[string]*ReindexStatus
	recoveryChecked map[string]bool
}

func (m *Manager) IsRunning(userID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, exists := m.running[userID]
	return exists
}

func NewManager() *Manager {
	return &Manager{running: make(map[string]context.CancelFunc), done: make(map[string]chan struct{}), reindexStatus: make(map[string]*ReindexStatus), recoveryChecked: make(map[string]bool)}
}

// StartScan schedules a scan for the authenticated tenant. The scan uses the
// tenant's own database and music root and continues independently of the HTTP request.
func (m *Manager) StartScan(env tenant.Environment) (int64, error) {
	m.recoveryMu.Lock()
	defer m.recoveryMu.Unlock()
	if err := env.Validate(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	if _, exists := m.running[env.UserID]; exists {
		m.mu.Unlock()
		return 0, ErrScanAlreadyRunning
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.running[env.UserID] = cancel
	m.done[env.UserID] = done
	m.mu.Unlock()

	result, err := env.WriteDB.ExecContext(ctx, "INSERT INTO music_catalog_scans (status, started_at) VALUES ('queued', NULL)")
	if err != nil {
		cancel()
		m.mu.Lock()
		delete(m.running, env.UserID)
		delete(m.done, env.UserID)
		m.mu.Unlock()
		close(done)
		return 0, fmt.Errorf("create music catalogue scan: %w", err)
	}
	scanID, err := result.LastInsertId()
	if err != nil {
		cancel()
		m.mu.Lock()
		delete(m.running, env.UserID)
		delete(m.done, env.UserID)
		m.mu.Unlock()
		close(done)
		return 0, fmt.Errorf("read music catalogue scan ID: %w", err)
	}

	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.running, env.UserID)
			delete(m.done, env.UserID)
			m.mu.Unlock()
			close(done)
		}()
		if err := m.runScan(ctx, env, scanID); err != nil {
			slog.Error("tenant music catalogue scan failed", "user_id", env.UserID, "scan_id", scanID, "err", err)
			_, _ = env.WriteDB.Exec("UPDATE music_catalog_scans SET status = 'failed', last_error = ?, completed_at = NOW() WHERE scan_id = ?", err.Error(), scanID)
		}
	}()
	return scanID, nil
}

func (m *Manager) Stop(userID string) {
	if m == nil || userID == "" {
		return
	}
	m.mu.Lock()
	cancel := m.running[userID]
	done := m.done[userID]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (m *Manager) StopAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.running))
	doneChannels := make([]chan struct{}, 0, len(m.done))
	for _, cancel := range m.running {
		cancels = append(cancels, cancel)
	}
	for _, done := range m.done {
		doneChannels = append(doneChannels, done)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	for _, done := range doneChannels {
		<-done
	}
}

type ScanStatus struct {
	ID             int64          `json:"id"`
	Status         string         `json:"status"`
	TotalFiles     int            `json:"totalFiles"`
	ProcessedFiles int            `json:"processedFiles"`
	LastError      sql.NullString `json:"-"`
	Error          string         `json:"error,omitempty"`
	StartedAt      *time.Time     `json:"startedAt,omitempty"`
	CompletedAt    *time.Time     `json:"completedAt,omitempty"`
}

func LatestScan(ctx context.Context, db *sql.DB) (*ScanStatus, error) {
	var status ScanStatus
	var lastError sql.NullString
	var startedAt, completedAt sql.NullTime
	err := db.QueryRowContext(ctx, "SELECT scan_id, status, total_files, processed_files, last_error, started_at, completed_at FROM music_catalog_scans ORDER BY scan_id DESC LIMIT 1").
		Scan(&status.ID, &status.Status, &status.TotalFiles, &status.ProcessedFiles, &lastError, &startedAt, &completedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load latest music catalogue scan: %w", err)
	}
	if lastError.Valid {
		status.Error = lastError.String
	}
	if startedAt.Valid {
		value := startedAt.Time
		status.StartedAt = &value
	}
	if completedAt.Valid {
		value := completedAt.Time
		status.CompletedAt = &value
	}
	return &status, nil
}
