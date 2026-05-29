package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"swc/internal/config"
	"swc/internal/models"
)

type MariaDB struct {
	db *sql.DB
}

func NewMariaDB(cfg *config.Config) (*MariaDB, error) {
	dsn := fmt.Sprintf(
		"%s:%s@tcp(%s:%d)/%s?parseTime=true",
		cfg.DBUser,
		cfg.DBPassword,
		cfg.DBHost,
		cfg.DBPort,
		cfg.DBName,
	)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	return &MariaDB{db: db}, nil
}

func (m *MariaDB) Health(ctx context.Context) error {
	return m.db.PingContext(ctx)
}

func (m *MariaDB) Close() error {
	return m.db.Close()
}

// Hostnames
func (m *MariaDB) GetHostname(ctx context.Context, hostname string) (*models.Hostname, error) {
	h := &models.Hostname{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, hostname, visits, is_blocked, category, created_at, updated_at FROM hostnames WHERE hostname = ? AND is_blocked = true",
		hostname,
	).Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Category, &h.CreatedAt, &h.UpdatedAt)

	if err == nil {
		h.MatchedPattern = hostname // Exact match
		return h, nil
	}

	// If exact match not found, check for wildcard patterns (e.g., *.ai)
	if err == sql.ErrNoRows {
		// Extract TLD from hostname (last two parts: example.com -> .com, subdomain.example.ai -> .ai)
		parts := 0
		tld := ""
		for i := len(hostname) - 1; i >= 0; i-- {
			if hostname[i] == '.' {
				parts++
				if parts == 1 {
					tld = hostname[i:]
					break
				}
			}
		}

		if tld != "" {
			wildcard := "*" + tld
			err = m.db.QueryRowContext(
				ctx,
				"SELECT id, hostname, visits, is_blocked, category, created_at, updated_at FROM hostnames WHERE hostname = ? AND is_blocked = true",
				wildcard,
			).Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Category, &h.CreatedAt, &h.UpdatedAt)

			if err == nil {
				// Store matched pattern (wildcard) but will use actual hostname for record
				h.MatchedPattern = wildcard
				h.Hostname = hostname
				return h, nil
			}
		}
	}

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (m *MariaDB) GetHostnameByName(ctx context.Context, hostname string) (*models.Hostname, error) {
	h := &models.Hostname{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, hostname, visits, is_blocked, type, category, created_at, updated_at FROM hostnames WHERE hostname = ?",
		hostname,
	).Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Type, &h.Category, &h.CreatedAt, &h.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (m *MariaDB) CreateOrUpdateHostname(ctx context.Context, hostname string, isBlocked bool, typ string, category string) error {
	now := time.Now()
	_, err := m.db.ExecContext(
		ctx,
		`INSERT INTO hostnames (hostname, is_blocked, visits, type, category, created_at, updated_at) 
		 VALUES (?, ?, ?, ?, ?, ?, ?) 
		 ON DUPLICATE KEY UPDATE is_blocked = ?, type = ?, category = ?, updated_at = ?`,
		hostname, isBlocked, 0, typ, category, now, now, isBlocked, typ, category, now,
	)
	return err
}

func (m *MariaDB) IncrementHostnameVisits(ctx context.Context, hostname string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE hostnames SET visits = visits + 1, updated_at = ? WHERE hostname = ?",
		time.Now(),
		hostname,
	)
	return err
}

func (m *MariaDB) SetHostnameBlocked(ctx context.Context, hostname string, blocked bool, typ string, category string) error {
	now := time.Now()
	_, err := m.db.ExecContext(
		ctx,
		`INSERT INTO hostnames (hostname, is_blocked, visits, type, category, created_at, updated_at) 
		 VALUES (?, ?, ?, ?, ?, ?, ?) 
		 ON DUPLICATE KEY UPDATE is_blocked = ?, type = ?, category = ?, updated_at = ?`,
		hostname, blocked, 0, typ, category, now, now, blocked, typ, category, now,
	)
	return err
}

func (m *MariaDB) UnblockHostname(ctx context.Context, hostname string) error {
	_, err := m.db.ExecContext(
		ctx,
		`UPDATE hostnames SET is_blocked = false, updated_at = ? WHERE hostname = ?`,
		time.Now(), hostname,
	)
	return err
}

func (m *MariaDB) GetTopHostnames(ctx context.Context, limit int) ([]*models.Hostname, error) {
	rows, err := m.db.QueryContext(
		ctx,
		`SELECT h.id, h.hostname, COALESCE(COUNT(bi.block_id), 0) as visits, h.is_blocked, h.type, h.category, h.created_at, h.updated_at 
		FROM hostnames h 
		LEFT JOIN block_incidents bi ON h.hostname = bi.hostname 
		WHERE h.is_blocked = true 
		GROUP BY h.id, h.hostname, h.is_blocked, h.type, h.category, h.created_at, h.updated_at 
		ORDER BY visits DESC 
		LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hostnames []*models.Hostname
	for rows.Next() {
		h := &models.Hostname{}
		if err := rows.Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Type, &h.Category, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, err
		}
		hostnames = append(hostnames, h)
	}
	return hostnames, rows.Err()
}

func (m *MariaDB) GetBlockedHostnames(ctx context.Context) ([]*models.Hostname, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, hostname, visits, is_blocked, type, category, created_at, updated_at FROM hostnames WHERE is_blocked = true ORDER BY hostname",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hostnames []*models.Hostname
	for rows.Next() {
		var h models.Hostname
		if err := rows.Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Type, &h.Category, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, err
		}
		hostnames = append(hostnames, &h)
	}
	return hostnames, rows.Err()
}

func (m *MariaDB) GetUpdatedHostnames(ctx context.Context, since time.Time) ([]*models.Hostname, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, hostname, visits, is_blocked, type, category, created_at, updated_at FROM hostnames WHERE updated_at > ? ORDER BY updated_at",
		since,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hostnames []*models.Hostname
	for rows.Next() {
		var h models.Hostname
		if err := rows.Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Type, &h.Category, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, err
		}
		hostnames = append(hostnames, &h)
	}
	return hostnames, rows.Err()
}

// GetBlocklistVersionHash returns a hash of the current blocklist for version checking
func (m *MariaDB) GetBlocklistVersionHash(ctx context.Context) (string, error) {
	hostnames, err := m.GetBlockedHostnames(ctx)
	if err != nil {
		return "", err
	}

	// Create a hash of all blocked hostnames and their metadata
	h := sha256.New()
	for _, hn := range hostnames {
		fmt.Fprintf(h, "%s:%s:%s\n", hn.Hostname, hn.Type, hn.Category)
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// Runners
func (m *MariaDB) RegisterRunner(ctx context.Context, runner *models.Runner) error {
	_, err := m.db.ExecContext(
		ctx,
		`INSERT INTO runners (id, hostname, device_hash, token, last_seen, status, version, classroom_number, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE
		 hostname = VALUES(hostname),
		 token = VALUES(token),
		 last_seen = VALUES(last_seen),
		 status = VALUES(status),
		 version = VALUES(version),
		 classroom_number = VALUES(classroom_number)`,
		runner.ID, runner.Hostname, runner.DeviceHash, runner.Token, time.Now(), "active", runner.Version, runner.ClassroomNumber, time.Now(),
	)
	return err
}

func (m *MariaDB) GetRunner(ctx context.Context, runnerID string) (*models.Runner, error) {
	r := &models.Runner{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, hostname, device_hash, token, last_seen, status, blocklist_version, version, classroom_number, created_at FROM runners WHERE id = ?",
		runnerID,
	).Scan(&r.ID, &r.Hostname, &r.DeviceHash, &r.Token, &r.LastSeen, &r.Status, &r.BlocklistVersion, &r.Version, &r.ClassroomNumber, &r.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return r, err
}

func (m *MariaDB) GetRunnerByHostname(ctx context.Context, hostname string) (*models.Runner, error) {
	r := &models.Runner{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, hostname, device_hash, token, last_seen, status, blocklist_version, version, classroom_number, created_at FROM runners WHERE hostname = ?",
		hostname,
	).Scan(&r.ID, &r.Hostname, &r.DeviceHash, &r.Token, &r.LastSeen, &r.Status, &r.BlocklistVersion, &r.Version, &r.ClassroomNumber, &r.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return r, err
}

func (m *MariaDB) UpdateRunnerLastSeen(ctx context.Context, runnerID string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE runners SET last_seen = ? WHERE id = ?",
		time.Now(), runnerID,
	)
	return err
}

func (m *MariaDB) UpdateRunnerStatus(ctx context.Context, runnerID string, status string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE runners SET status = ? WHERE id = ?",
		status, runnerID,
	)
	return err
}

func (m *MariaDB) UpdateRunnerHostname(ctx context.Context, runnerID string, hostname string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE runners SET hostname = ? WHERE id = ?",
		hostname, runnerID,
	)
	return err
}

func (m *MariaDB) UpdateRunnerBlocklistVersion(ctx context.Context, runnerID string, version string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE runners SET blocklist_version = ? WHERE id = ?",
		version, runnerID,
	)
	return err
}

// Logs
func (m *MariaDB) LogRequest(ctx context.Context, log *models.RequestLog) error {
	_, err := m.db.ExecContext(
		ctx,
		"INSERT INTO request_logs (request_id, device_id, domain, allowed, timestamp) VALUES (?, ?, ?, ?, ?)",
		log.RequestID, log.DeviceID, log.Domain, log.Allowed, log.Timestamp,
	)
	return err
}

func (m *MariaDB) GetLogs(ctx context.Context, limit int) ([]*models.RequestLog, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT request_id, device_id, domain, allowed, timestamp FROM request_logs ORDER BY timestamp DESC LIMIT ?",
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []*models.RequestLog
	for rows.Next() {
		log := &models.RequestLog{}
		if err := rows.Scan(&log.RequestID, &log.DeviceID, &log.Domain, &log.Allowed, &log.Timestamp); err != nil {
			return nil, err
		}
		logs = append(logs, log)
	}
	return logs, rows.Err()
}

// Alerts
func (m *MariaDB) CreateAlert(ctx context.Context, alert *models.Alert) error {
	_, err := m.db.ExecContext(
		ctx,
		"INSERT INTO alerts (runner_id, type, count, details, created_at) VALUES (?, ?, ?, ?, ?)",
		alert.RunnerID, alert.Type, alert.Count, alert.Details, time.Now(),
	)
	return err
}

func (m *MariaDB) GetUnsentAlerts(ctx context.Context) ([]*models.Alert, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, runner_id, type, count, details, created_at FROM alerts WHERE sent_at IS NULL",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var alerts []*models.Alert
	for rows.Next() {
		alert := &models.Alert{}
		if err := rows.Scan(&alert.ID, &alert.RunnerID, &alert.Type, &alert.Count, &alert.Details, &alert.CreatedAt); err != nil {
			return nil, err
		}
		alerts = append(alerts, alert)
	}
	return alerts, rows.Err()
}

func (m *MariaDB) MarkAlertSent(ctx context.Context, alertID int64) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE alerts SET sent_at = ? WHERE id = ?",
		time.Now(), alertID,
	)
	return err
}

// Batch Uploads
func (m *MariaDB) RecordBatchUpload(ctx context.Context, upload *models.BatchUpload) error {
	_, err := m.db.ExecContext(
		ctx,
		"INSERT INTO batch_uploads (runner_id, count, size_kb, hash, uploaded_at) VALUES (?, ?, ?, ?, ?)",
		upload.RunnerID, upload.Count, upload.SizeKB, upload.Hash, time.Now(),
	)
	return err
}

func (m *MariaDB) GetBatchUploadStats(ctx context.Context, runnerID string) (*BatchUploadStats, error) {
	stats := &BatchUploadStats{}
	err := m.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(COUNT(*), 0), COALESCE(SUM(size_kb), 0), MAX(uploaded_at)
		 FROM batch_uploads WHERE runner_id = ?`,
		runnerID,
	).Scan(&stats.TotalUploads, &stats.TotalBytes, &stats.LastUpload)

	if err == sql.ErrNoRows {
		return &BatchUploadStats{}, nil
	}
	return stats, err
}

func (m *MariaDB) GetCategories(ctx context.Context) ([]*models.Category, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, name, description, created_at FROM categories ORDER BY name",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var categories []*models.Category
	for rows.Next() {
		c := &models.Category{}
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.CreatedAt); err != nil {
			return nil, err
		}
		categories = append(categories, c)
	}
	return categories, rows.Err()
}

func (m *MariaDB) CreateCategory(ctx context.Context, name, description string) error {
	_, err := m.db.ExecContext(
		ctx,
		"INSERT INTO categories (name, description) VALUES (?, ?)",
		name, description,
	)
	return err
}

// Users
func (m *MariaDB) GetUserByID(ctx context.Context, userID int) (*models.User, error) {
	user := &models.User{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, username, email, password_hash, role, created_at, updated_at FROM users WHERE id = ?",
		userID,
	).Scan(&user.ID, &user.Username, &user.Email, &user.PasswordHash, &user.Role, &user.CreatedAt, &user.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return user, err
}

func (m *MariaDB) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	user := &models.User{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, username, email, password_hash, role, created_at, updated_at FROM users WHERE email = ?",
		email,
	).Scan(&user.ID, &user.Username, &user.Email, &user.PasswordHash, &user.Role, &user.CreatedAt, &user.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return user, err
}

func (m *MariaDB) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	user := &models.User{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, username, email, password_hash, role, created_at, updated_at FROM users WHERE username = ?",
		username,
	).Scan(&user.ID, &user.Username, &user.Email, &user.PasswordHash, &user.Role, &user.CreatedAt, &user.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return user, err
}

func (m *MariaDB) CreateUser(ctx context.Context, user *models.User) error {
	result, err := m.db.ExecContext(
		ctx,
		"INSERT INTO users (username, email, password_hash, role) VALUES (?, ?, ?, ?)",
		user.Username, user.Email, user.PasswordHash, user.Role,
	)
	if err != nil {
		return err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	user.ID = int(id)
	return nil
}

// Dashboard
func (m *MariaDB) GetDashboardStats(ctx context.Context) (*DashboardStats, error) {
	stats := &DashboardStats{}

	err := m.db.QueryRowContext(
		ctx,
		`SELECT 
			COALESCE(COUNT(*), 0) as total,
			COALESCE(SUM(CASE WHEN status = 'active' THEN 1 ELSE 0 END), 0) as active
		FROM runners`,
	).Scan(&stats.TotalRunners, &stats.ActiveRunners)
	if err != nil {
		return nil, err
	}

	stats.QueuedRunners = stats.TotalRunners - stats.ActiveRunners

	err = m.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(COUNT(*), 0) FROM block_incidents`,
	).Scan(&stats.BlockedRequests)
	if err != nil {
		return nil, err
	}

	return stats, nil
}

func (m *MariaDB) GetAllRunners(ctx context.Context) ([]*models.Runner, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, hostname, device_hash, token, last_seen, status, blocklist_version, version, classroom_number, created_at FROM runners ORDER BY last_seen DESC",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var runners []*models.Runner
	for rows.Next() {
		r := &models.Runner{}
		if err := rows.Scan(&r.ID, &r.Hostname, &r.DeviceHash, &r.Token, &r.LastSeen, &r.Status, &r.BlocklistVersion, &r.Version, &r.ClassroomNumber, &r.CreatedAt); err != nil {
			return nil, err
		}
		runners = append(runners, r)
	}
	return runners, rows.Err()
}

// User Management Methods
func (m *MariaDB) GetAllUsers(ctx context.Context) ([]*models.User, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, username, email, password_hash, role, created_at, updated_at FROM users ORDER BY created_at DESC",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*models.User
	for rows.Next() {
		u := &models.User{}
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (m *MariaDB) UpdateUser(ctx context.Context, user *models.User) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE users SET username = ?, email = ?, role = ?, updated_at = NOW() WHERE id = ?",
		user.Username, user.Email, user.Role, user.ID,
	)
	return err
}

func (m *MariaDB) ChangePassword(ctx context.Context, userID int, newPasswordHash string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE users SET password_hash = ?, updated_at = NOW() WHERE id = ?",
		newPasswordHash, userID,
	)
	return err
}

func (m *MariaDB) DeleteUser(ctx context.Context, userID int) error {
	_, err := m.db.ExecContext(ctx, "DELETE FROM users WHERE id = ?", userID)
	return err
}

// Blocked Domain Management Methods
func (m *MariaDB) GetAllBlockedDomains(ctx context.Context) ([]*models.Hostname, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, hostname, visits, is_blocked, type, category, created_at, updated_at FROM hostnames WHERE is_blocked = true ORDER BY visits DESC",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hostnames []*models.Hostname
	for rows.Next() {
		h := &models.Hostname{}
		if err := rows.Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Type, &h.Category, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, err
		}
		hostnames = append(hostnames, h)
	}
	return hostnames, rows.Err()
}

func (m *MariaDB) GetBlockedDomainsPage(ctx context.Context, page, pageSize int, search string) ([]*models.Hostname, int, error) {
	offset := (page - 1) * pageSize

	query := "SELECT id, hostname, visits, is_blocked, type, category, created_at, updated_at FROM hostnames WHERE is_blocked = true"
	countQuery := "SELECT COUNT(*) FROM hostnames WHERE is_blocked = true"
	args := []interface{}{}

	if search != "" {
		query += " AND hostname LIKE ?"
		countQuery += " AND hostname LIKE ?"
		searchPattern := "%" + search + "%"
		args = append(args, searchPattern)
	}

	query += " ORDER BY visits DESC LIMIT ? OFFSET ?"

	var total int
	err := m.db.QueryRowContext(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	queryArgs := append(args, pageSize, offset)
	rows, err := m.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var hostnames []*models.Hostname
	for rows.Next() {
		h := &models.Hostname{}
		if err := rows.Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Type, &h.Category, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, 0, err
		}
		hostnames = append(hostnames, h)
	}
	return hostnames, total, rows.Err()
}

func (m *MariaDB) AddBlockedDomain(ctx context.Context, domain, category string) error {
	typ := m.determineBlockingType(domain)

	_, err := m.db.ExecContext(
		ctx,
		"INSERT INTO hostnames (hostname, visits, is_blocked, type, category) VALUES (?, 0, true, ?, ?) ON DUPLICATE KEY UPDATE is_blocked = true, type = ?, category = ?, updated_at = NOW()",
		domain, typ, category, typ, category,
	)
	return err
}

func (m *MariaDB) determineBlockingType(domain string) string {
	domain = strings.TrimSpace(domain)

	// Check for wildcard patterns (*.example.com)
	if strings.HasPrefix(domain, "*.") {
		return "pattern"
	}

	return "exact"
}

func (m *MariaDB) RemoveBlockedDomain(ctx context.Context, domain string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE hostnames SET is_blocked = false, updated_at = NOW() WHERE hostname = ?",
		domain,
	)
	return err
}

func (m *MariaDB) IsHostnameBlocked(ctx context.Context, hostname string) (bool, error) {
	rows, err := m.db.QueryContext(ctx, "SELECT hostname, type FROM hostnames WHERE is_blocked = true")
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var blockedHostname, typ string
		if err := rows.Scan(&blockedHostname, &typ); err != nil {
			return false, err
		}

		if m.matchesType(hostname, blockedHostname, typ) {
			return true, nil
		}
	}

	return false, rows.Err()
}

func (m *MariaDB) matchesType(hostname, blockedHostname, typ string) bool {
	switch typ {
	case "exact":
		return hostname == blockedHostname
	case "pattern":
		// Support wildcards like *.example.com
		if strings.HasPrefix(blockedHostname, "*.") {
			suffix := blockedHostname[2:] // remove *.
			return strings.HasSuffix(hostname, suffix) && hostname != suffix
		}
		// Simple wildcard support
		return strings.Contains(hostname, blockedHostname) // simplistic, but it wroks
	case "subdomain":
		// All subdomains of blockedHostname
		if hostname == blockedHostname {
			return true
		}
		return strings.HasSuffix(hostname, "."+blockedHostname)
	default:
		return false
	}
}

// Runner Activity Methods
func (m *MariaDB) GetRunnerActivity(ctx context.Context, runnerID string, limit int) ([]*models.RequestLog, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT request_id, device_id, domain, allowed, timestamp FROM request_logs WHERE device_id = ? ORDER BY timestamp DESC LIMIT ?",
		runnerID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []*models.RequestLog
	for rows.Next() {
		l := &models.RequestLog{}
		if err := rows.Scan(&l.RequestID, &l.DeviceID, &l.Domain, &l.Allowed, &l.Timestamp); err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
}

func (m *MariaDB) GetRunnerStats(ctx context.Context, runnerID string) (*RunnerStats, error) {
	stats := &RunnerStats{}

	err := m.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(COUNT(*), 0)
		 FROM block_incidents bi
		 JOIN runners r ON bi.runner_hostname = r.hostname
		 WHERE r.id = ?`,
		runnerID,
	).Scan(&stats.BlockedRequests)
	if err != nil {
		return nil, err
	}

	// total = blocked (we only track blocked attempts)
	stats.TotalRequests = stats.BlockedRequests

	var lastReq *time.Time
	err = m.db.QueryRowContext(
		ctx,
		`SELECT MAX(bi.blocked_at) 
		 FROM block_incidents bi
		 JOIN runners r ON bi.runner_hostname = r.hostname
		 WHERE r.id = ?`,
		runnerID,
	).Scan(&lastReq)
	if err == nil {
		stats.LastRequest = lastReq
	}

	return stats, nil
}

func (m *MariaDB) GetRunnerBlockIncidents(ctx context.Context, runnerHostname string, limit int) ([]*models.BlockIncident, error) {
	rows, err := m.db.QueryContext(
		ctx,
		`SELECT block_id, hostname, category_id, blocked_at, client_ip, runner_hostname, active_users, classroom_id 
		 FROM block_incidents 
		 WHERE runner_hostname = ? 
		 ORDER BY blocked_at DESC 
		 LIMIT ?`,
		runnerHostname, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var incidents []*models.BlockIncident
	for rows.Next() {
		inc := &models.BlockIncident{}
		if err := rows.Scan(&inc.BlockID, &inc.Hostname, &inc.CategoryID, &inc.BlockedAt, &inc.ClientIP, &inc.RunnerHostname, &inc.ActiveUsers, &inc.ClassroomID); err != nil {
			return nil, err
		}
		incidents = append(incidents, inc)
	}

	return incidents, rows.Err()
}

func (m *MariaDB) GetRunnerBlockIncidentsFiltered(ctx context.Context, runnerHostname string, limit int, search string, username string) ([]*models.BlockIncident, error) {
	query := `SELECT block_id, hostname, category_id, blocked_at, client_ip, runner_hostname, active_users, classroom_id 
		 FROM block_incidents 
		 WHERE runner_hostname = ?`
	args := []interface{}{runnerHostname}

	if search != "" {
		query += " AND hostname LIKE ?"
		args = append(args, "%"+search+"%")
	}

	if username != "" {
		query += " AND active_users LIKE ?"
		args = append(args, "%"+username+"%")
	}

	query += " ORDER BY blocked_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := m.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var incidents []*models.BlockIncident
	for rows.Next() {
		inc := &models.BlockIncident{}
		if err := rows.Scan(&inc.BlockID, &inc.Hostname, &inc.CategoryID, &inc.BlockedAt, &inc.ClientIP, &inc.RunnerHostname, &inc.ActiveUsers, &inc.ClassroomID); err != nil {
			return nil, err
		}
		incidents = append(incidents, inc)
	}

	return incidents, rows.Err()
}

func (m *MariaDB) CreateBlockIncident(ctx context.Context, incident *models.BlockIncident) error {
	_, err := m.db.ExecContext(
		ctx,
		`INSERT INTO block_incidents (block_id, hostname, category_id, blocked_at, client_ip, runner_hostname, active_users, classroom_id) 
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		incident.BlockID, incident.Hostname, incident.CategoryID, incident.BlockedAt, incident.ClientIP, incident.RunnerHostname, incident.ActiveUsers, incident.ClassroomID,
	)
	return err
}

func (m *MariaDB) GetLatestBlockIncidents(ctx context.Context, limit int) ([]*models.BlockIncident, error) {
	query := `
		SELECT block_id, hostname, category_id, blocked_at, client_ip, runner_hostname, active_users, classroom_id
		FROM block_incidents
		ORDER BY blocked_at DESC
		LIMIT ?
	`

	rows, err := m.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var incidents []*models.BlockIncident
	for rows.Next() {
		incident := &models.BlockIncident{}
		err := rows.Scan(
			&incident.BlockID,
			&incident.Hostname,
			&incident.CategoryID,
			&incident.BlockedAt,
			&incident.ClientIP,
			&incident.RunnerHostname,
			&incident.ActiveUsers,
			&incident.ClassroomID,
		)
		if err != nil {
			return nil, err
		}
		incidents = append(incidents, incident)
	}

	return incidents, rows.Err()
}

// User Sessions
func (m *MariaDB) UpdateUserSessions(ctx context.Context, runnerID string, usernames []string) error {
	if len(usernames) == 0 {
		// Mark all users as inactive if no users provided
		return m.MarkAllUsersInactive(ctx, runnerID)
	}

	_, err := m.db.ExecContext(ctx,
		"UPDATE user_sessions SET is_active = FALSE WHERE runner_id = ?",
		runnerID,
	)
	if err != nil {
		return err
	}

	for _, username := range usernames {
		_, err := m.db.ExecContext(ctx,
			`INSERT INTO user_sessions (runner_id, username, first_seen, last_seen, is_active) 
			 VALUES (?, ?, NOW(), NOW(), TRUE)
			 ON DUPLICATE KEY UPDATE last_seen = NOW(), is_active = TRUE`,
			runnerID, username,
		)
		if err != nil {
			return err
		}
	}

	return nil
}

func (m *MariaDB) GetRunnerUsers(ctx context.Context, runnerID string) ([]*models.UserSession, error) {
	rows, err := m.db.QueryContext(ctx,
		`SELECT id, runner_id, username, first_seen, last_seen, is_active 
		 FROM user_sessions 
		 WHERE runner_id = ? 
		 ORDER BY is_active DESC, last_seen DESC`,
		runnerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []*models.UserSession
	for rows.Next() {
		s := &models.UserSession{}
		if err := rows.Scan(&s.ID, &s.RunnerID, &s.Username, &s.FirstSeen, &s.LastSeen, &s.IsActive); err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}

	return sessions, rows.Err()
}

func (m *MariaDB) GetActiveUsersByHostname(ctx context.Context, runnerHostname string) ([]string, error) {
	rows, err := m.db.QueryContext(ctx,
		`SELECT DISTINCT s.username 
		 FROM user_sessions s
		 JOIN runners r ON s.runner_id = r.id
		 WHERE r.hostname = ? AND s.is_active = TRUE
		 ORDER BY s.username`,
		runnerHostname,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var usernames []string
	for rows.Next() {
		var username string
		if err := rows.Scan(&username); err != nil {
			return nil, err
		}
		usernames = append(usernames, username)
	}

	return usernames, rows.Err()
}

func (m *MariaDB) MarkAllUsersInactive(ctx context.Context, runnerID string) error {
	_, err := m.db.ExecContext(ctx,
		"UPDATE user_sessions SET is_active = FALSE WHERE runner_id = ?",
		runnerID,
	)
	return err
}

// Policy Profiles and Classroom Policies

func (m *MariaDB) GetPolicyProfile(ctx context.Context, profileID int) (*models.PolicyProfile, error) {
	p := &models.PolicyProfile{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, name, description, excluded_categories, created_at FROM policy_profiles WHERE id = ?",
		profileID,
	).Scan(&p.ID, &p.Name, &p.Description, &p.ExcludedCategories, &p.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return p, err
}

func (m *MariaDB) GetAllPolicyProfiles(ctx context.Context) ([]*models.PolicyProfile, error) {
	rows, err := m.db.QueryContext(
		ctx,
		"SELECT id, name, description, excluded_categories, created_at FROM policy_profiles ORDER BY id",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var profiles []*models.PolicyProfile
	for rows.Next() {
		p := &models.PolicyProfile{}
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.ExcludedCategories, &p.CreatedAt); err != nil {
			return nil, err
		}
		profiles = append(profiles, p)
	}
	return profiles, rows.Err()
}

func (m *MariaDB) GetClassroomPolicy(ctx context.Context, classroomNumber int) (*models.ClassroomPolicy, error) {
	cp := &models.ClassroomPolicy{}
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id, classroom_number, active_profile_id, active_teacher_device_id, profile_activated_at, created_at, updated_at FROM classroom_policies WHERE classroom_number = ?",
		classroomNumber,
	).Scan(&cp.ID, &cp.ClassroomNumber, &cp.ActiveProfileID, &cp.ActiveTeacherDeviceID, &cp.ProfileActivatedAt, &cp.CreatedAt, &cp.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return cp, err
}

func (m *MariaDB) SetClassroomActiveProfile(ctx context.Context, classroomNumber int, profileID int, teacherDeviceID string) error {
	var exists bool
	err := m.db.QueryRowContext(
		ctx,
		"SELECT EXISTS(SELECT 1 FROM classroom_policies WHERE classroom_number = ?)",
		classroomNumber,
	).Scan(&exists)
	if err != nil {
		return err
	}

	if exists {
		_, err := m.db.ExecContext(
			ctx,
			`UPDATE classroom_policies 
			 SET active_profile_id = ?, active_teacher_device_id = ?, profile_activated_at = NOW(), updated_at = NOW()
			 WHERE classroom_number = ?`,
			profileID, teacherDeviceID, classroomNumber,
		)
		return err
	}

	_, err = m.db.ExecContext(
		ctx,
		`INSERT INTO classroom_policies (classroom_number, active_profile_id, active_teacher_device_id, profile_activated_at, created_at, updated_at)
		 VALUES (?, ?, ?, NOW(), NOW(), NOW())`,
		classroomNumber, profileID, teacherDeviceID,
	)
	return err
}

func (m *MariaDB) ClearClassroomActiveProfile(ctx context.Context, classroomNumber int) error {
	var defaultProfileID int
	err := m.db.QueryRowContext(
		ctx,
		"SELECT id FROM policy_profiles WHERE name = 'Block Everything'",
	).Scan(&defaultProfileID)
	if err != nil {
		// Not Found? Meh, clear the active profile
		_, err := m.db.ExecContext(
			ctx,
			`UPDATE classroom_policies 
			 SET active_profile_id = NULL, active_teacher_device_id = NULL, updated_at = NOW()
			 WHERE classroom_number = ?`,
			classroomNumber,
		)
		return err
	}

	_, err = m.db.ExecContext(
		ctx,
		`UPDATE classroom_policies 
		 SET active_profile_id = ?, active_teacher_device_id = NULL, updated_at = NOW()
		 WHERE classroom_number = ?`,
		defaultProfileID, classroomNumber,
	)
	return err
}

func (m *MariaDB) GetRunnerClassroom(ctx context.Context, runnerID string) (int, error) {
	var classroom int
	err := m.db.QueryRowContext(
		ctx,
		"SELECT classroom_number FROM runners WHERE id = ?",
		runnerID,
	).Scan(&classroom)

	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return classroom, err
}

func (m *MariaDB) ExecSQL(sql string) error {
	_, err := m.db.Exec(sql)
	return err
}

func (m *MariaDB) IsHostnameAnalyzed(ctx context.Context, hostname string) (bool, error) {
	var analyzed bool
	err := m.db.QueryRowContext(
		ctx,
		"SELECT analyzed_at IS NOT NULL FROM hostnames WHERE hostname = ?",
		hostname,
	).Scan(&analyzed)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return analyzed, err
}

func (m *MariaDB) MarkHostnameAnalyzed(ctx context.Context, hostname string) error {
	_, err := m.db.ExecContext(
		ctx,
		"UPDATE hostnames SET analyzed_at = NOW() WHERE hostname = ?",
		hostname,
	)
	return err
}

func (m *MariaDB) QueueAnalysis(ctx context.Context, hostname string, attempts int) error {
	_, err := m.db.ExecContext(
		ctx,
		`INSERT INTO analysis_queue (hostname_id, attempts, last_attempt_at) 
		 VALUES ((SELECT id FROM hostnames WHERE hostname = ?), ?, NOW())
		 ON DUPLICATE KEY UPDATE attempts = attempts + 1, last_attempt_at = NOW()`,
		hostname, attempts,
	)
	return err
}

func (m *MariaDB) BlockDomain(ctx context.Context, hostname, reason string) error {
	return m.SetHostnameBlocked(ctx, hostname, true, "exact", reason)
}

// Multi-model AI Analysis methods
func (m *MariaDB) GetAnalysisModels() []string {
	models := os.Getenv("AI_MODELS")
	if models == "" {
		return []string{"llama3.2:1b", "qwen2.5:1.5b", "phi3:3.8b"}
	}
	return strings.Split(models, ",")
}

func (m *MariaDB) GetAnalysisThreshold() int {
	threshold := os.Getenv("AI_ANALYSIS_THRESHOLD")
	if threshold == "" {
		return 2
	}
	if t, err := strconv.Atoi(threshold); err == nil {
		return t
	}
	return 2
}

func (m *MariaDB) QueueModelAnalysis(ctx context.Context, hostnameID int64, modelName string) error {
	_, err := m.db.ExecContext(
		ctx,
		`INSERT INTO analysis_queue (hostname_id, model_name, attempts, last_attempt_at) 
		 VALUES (?, ?, 1, NOW())
		 ON DUPLICATE KEY UPDATE attempts = attempts + 1, last_attempt_at = NOW()`,
		hostnameID, modelName,
	)
	return err
}

func (m *MariaDB) RecordModelAnalysis(ctx context.Context, hostnameID int64, modelName string, result string, confidence float64) error {
	_, err := m.db.ExecContext(
		ctx,
		`UPDATE analysis_queue 
		 SET result = ?, confidence_score = ?, last_attempt_at = NOW()
		 WHERE hostname_id = ? AND model_name = ?`,
		result, confidence, hostnameID, modelName,
	)
	return err
}

func (m *MariaDB) GetModelAnalyses(ctx context.Context, hostnameID int64) ([]ModelAnalysis, error) {
	rows, err := m.db.QueryContext(
		ctx,
		`SELECT model_name, result, confidence_score, attempts, last_attempt_at
		 FROM analysis_queue 
		 WHERE hostname_id = ? AND result IS NOT NULL`,
		hostnameID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var analyses []ModelAnalysis
	for rows.Next() {
		var analysis ModelAnalysis
		err := rows.Scan(
			&analysis.ModelName,
			&analysis.Result,
			&analysis.ConfidenceScore,
			&analysis.Attempts,
			&analysis.LastAttemptAt,
		)
		if err != nil {
			return nil, err
		}
		analyses = append(analyses, analysis)
	}
	return analyses, rows.Err()
}

func (m *MariaDB) FinalizeAnalysis(ctx context.Context, hostnameID int64, decision string) error {
	_, err := m.db.ExecContext(
		ctx,
		`INSERT INTO analysis_results (hostname_id, final_decision, ai_votes, not_ai_votes, total_analyses, analyzed_at)
		 SELECT 
		 	aq.hostname_id,
		 	?,
		 	SUM(CASE WHEN aq.result = 'ai' THEN 1 ELSE 0 END),
		 	SUM(CASE WHEN aq.result = 'not_ai' THEN 1 ELSE 0 END),
		 	COUNT(*),
		 	NOW()
		 FROM analysis_queue aq
		 WHERE aq.hostname_id = ? AND aq.result IS NOT NULL
		 GROUP BY aq.hostname_id
		 ON DUPLICATE KEY UPDATE 
		 	final_decision = VALUES(final_decision),
		 	ai_votes = VALUES(ai_votes),
		 	not_ai_votes = VALUES(not_ai_votes),
		 	total_analyses = VALUES(total_analyses),
		 	analyzed_at = NOW()`,
		decision, hostnameID,
	)
	if err != nil {
		return err
	}

	_, err = m.db.ExecContext(
		ctx,
		"UPDATE hostnames SET analyzed_at = NOW(), analysis_status = 'completed' WHERE id = ?",
		hostnameID,
	)
	return err
}

func (m *MariaDB) GetTopDevicesByBlockedAttempts(ctx context.Context, limit int) ([]*models.DeviceAttempts, error) {
	rows, err := m.db.QueryContext(
		ctx,
		`SELECT device_id, COUNT(*) as attempts 
		 FROM request_logs 
		 WHERE allowed = false 
		 GROUP BY device_id 
		 ORDER BY attempts DESC 
		 LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []*models.DeviceAttempts
	for rows.Next() {
		d := &models.DeviceAttempts{}
		if err := rows.Scan(&d.DeviceID, &d.Attempts); err != nil {
			return nil, err
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

func (m *MariaDB) GetLatestBlockedHostnames(ctx context.Context, limit int) ([]*models.Hostname, error) {
	rows, err := m.db.QueryContext(
		ctx,
		`SELECT id, hostname, visits, is_blocked, type, category, created_at, updated_at 
		 FROM hostnames 
		 WHERE is_blocked = true 
		 ORDER BY created_at DESC 
		 LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hostnames []*models.Hostname
	for rows.Next() {
		h := &models.Hostname{}
		if err := rows.Scan(&h.ID, &h.Hostname, &h.Visits, &h.IsBlocked, &h.Type, &h.Category, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, err
		}
		hostnames = append(hostnames, h)
	}
	return hostnames, rows.Err()
}
