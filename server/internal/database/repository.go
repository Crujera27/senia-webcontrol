package database

import (
	"context"
	"fmt"
	"time"

	"swc/internal/models"
)

type Repository interface {
	// Hostnames
	GetHostname(ctx context.Context, hostname string) (*models.Hostname, error)
	GetHostnameByName(ctx context.Context, hostname string) (*models.Hostname, error)
	CreateOrUpdateHostname(ctx context.Context, hostname string, isBlocked bool, typ string, category string) error
	IncrementHostnameVisits(ctx context.Context, hostname string) error
	GetTopHostnames(ctx context.Context, limit int) ([]*models.Hostname, error)
	GetTopDevicesByBlockedAttempts(ctx context.Context, limit int) ([]*models.DeviceAttempts, error)
	GetLatestBlockedHostnames(ctx context.Context, limit int) ([]*models.Hostname, error)
	SetHostnameBlocked(ctx context.Context, hostname string, blocked bool, typ string, category string) error
	UnblockHostname(ctx context.Context, hostname string) error
	GetBlockedHostnames(ctx context.Context) ([]*models.Hostname, error)
	GetUpdatedHostnames(ctx context.Context, since time.Time) ([]*models.Hostname, error)
	GetBlocklistVersionHash(ctx context.Context) (string, error)

	// Runners
	RegisterRunner(ctx context.Context, runner *models.Runner) error
	GetRunner(ctx context.Context, runnerID string) (*models.Runner, error)
	GetRunnerByHostname(ctx context.Context, hostname string) (*models.Runner, error)
	UpdateRunnerLastSeen(ctx context.Context, runnerID string) error
	UpdateRunnerStatus(ctx context.Context, runnerID string, status string) error
	UpdateRunnerHostname(ctx context.Context, runnerID string, hostname string) error
	UpdateRunnerBlocklistVersion(ctx context.Context, runnerID string, version string) error

	// Logs
	LogRequest(ctx context.Context, log *models.RequestLog) error
	GetLogs(ctx context.Context, limit int) ([]*models.RequestLog, error)

	// Alerts
	CreateAlert(ctx context.Context, alert *models.Alert) error
	GetUnsentAlerts(ctx context.Context) ([]*models.Alert, error)
	MarkAlertSent(ctx context.Context, alertID int64) error

	// Batch Uploads
	RecordBatchUpload(ctx context.Context, upload *models.BatchUpload) error
	GetBatchUploadStats(ctx context.Context, runnerID string) (*BatchUploadStats, error)

	// Categories
	GetCategories(ctx context.Context) ([]*models.Category, error)
	CreateCategory(ctx context.Context, name, description string) error

	// Users
	GetUserByID(ctx context.Context, userID int) (*models.User, error)
	GetUserByEmail(ctx context.Context, email string) (*models.User, error)
	GetUserByUsername(ctx context.Context, username string) (*models.User, error)
	CreateUser(ctx context.Context, user *models.User) error
	GetAllUsers(ctx context.Context) ([]*models.User, error)
	UpdateUser(ctx context.Context, user *models.User) error
	ChangePassword(ctx context.Context, userID int, newPasswordHash string) error
	DeleteUser(ctx context.Context, userID int) error

	// Blocked Domains Management
	GetAllBlockedDomains(ctx context.Context) ([]*models.Hostname, error)
	GetBlockedDomainsPage(ctx context.Context, page, pageSize int, search string) ([]*models.Hostname, int, error)
	AddBlockedDomain(ctx context.Context, domain, category string) error
	RemoveBlockedDomain(ctx context.Context, domain string) error
	IsHostnameBlocked(ctx context.Context, hostname string) (bool, error)

	// Runner Activity
	GetRunnerActivity(ctx context.Context, runnerID string, limit int) ([]*models.RequestLog, error)
	GetRunnerStats(ctx context.Context, runnerID string) (*RunnerStats, error)
	GetRunnerBlockIncidents(ctx context.Context, runnerHostname string, limit int) ([]*models.BlockIncident, error)
	GetRunnerBlockIncidentsFiltered(ctx context.Context, runnerHostname string, limit int, search string, username string) ([]*models.BlockIncident, error)
	GetLatestBlockIncidents(ctx context.Context, limit int) ([]*models.BlockIncident, error)
	CreateBlockIncident(ctx context.Context, incident *models.BlockIncident) error

	// User Sessions
	UpdateUserSessions(ctx context.Context, runnerID string, usernames []string) error
	GetRunnerUsers(ctx context.Context, runnerID string) ([]*models.UserSession, error)
	GetActiveUsersByHostname(ctx context.Context, runnerHostname string) ([]string, error)
	MarkAllUsersInactive(ctx context.Context, runnerID string) error

	// Dashboard
	GetDashboardStats(ctx context.Context) (*DashboardStats, error)
	GetAllRunners(ctx context.Context) ([]*models.Runner, error)

	// Policy Profiles and Classroom Policies
	GetPolicyProfile(ctx context.Context, profileID int) (*models.PolicyProfile, error)
	GetAllPolicyProfiles(ctx context.Context) ([]*models.PolicyProfile, error)
	GetClassroomPolicy(ctx context.Context, classroomNumber int) (*models.ClassroomPolicy, error)
	SetClassroomActiveProfile(ctx context.Context, classroomNumber int, profileID int, teacherDeviceID string) error
	ClearClassroomActiveProfile(ctx context.Context, classroomNumber int) error
	GetRunnerClassroom(ctx context.Context, runnerID string) (int, error)

	// Migration
	ExecSQL(sql string) error

	// Telemetry Analysis
	IsHostnameAnalyzed(ctx context.Context, hostname string) (bool, error)
	MarkHostnameAnalyzed(ctx context.Context, hostname string) error
	QueueAnalysis(ctx context.Context, hostname string, attempts int) error
	BlockDomain(ctx context.Context, hostname, reason string) error

	// Multi-model AI Analysis
	GetAnalysisModels() []string
	GetAnalysisThreshold() int
	QueueModelAnalysis(ctx context.Context, hostnameID int64, modelName string) error
	RecordModelAnalysis(ctx context.Context, hostnameID int64, modelName string, result string, confidence float64) error
	GetModelAnalyses(ctx context.Context, hostnameID int64) ([]ModelAnalysis, error)
	FinalizeAnalysis(ctx context.Context, hostnameID int64, decision string) error

	// Health
	Health(ctx context.Context) error
	Close() error
}

type DashboardStats struct {
	TotalRunners    int   `json:"total_runners"`
	ActiveRunners   int   `json:"active_runners"`
	QueuedRunners   int   `json:"queued_runners"`
	BlockedRequests int64 `json:"blocked_requests"`
}

type BatchUploadStats struct {
	TotalUploads int64
	TotalBytes   int64
	LastUpload   string // timestamp
}

type RunnerStats struct {
	TotalRequests   int64
	BlockedRequests int64
	LastRequest     *time.Time
}

type ModelAnalysis struct {
	ModelName       string    `json:"model_name"`
	Result          string    `json:"result"` // "ai", "not_ai", "failed"
	ConfidenceScore float64   `json:"confidence_score"`
	Attempts        int       `json:"attempts"`
	LastAttemptAt   time.Time `json:"last_attempt_at"`
}

var ErrNotFound = fmt.Errorf("record not found")
var ErrDuplicate = fmt.Errorf("record already exists")
