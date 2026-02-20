package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	_ "modernc.org/sqlite"

	"swc-runner/internal/models"
)

type Store struct {
	db     *sql.DB
	dbPath string
}

func NewStore(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping sqlite: %w", err)
	}

	if err := createTables(db); err != nil {
		return nil, fmt.Errorf("failed to create tables: %w", err)
	}

	return &Store{db: db, dbPath: dbPath}, nil
}

func createTables(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS hostnames (
		id INTEGER PRIMARY KEY,
		hostname TEXT UNIQUE NOT NULL,
		is_blocked INTEGER DEFAULT 0,
		visits INTEGER DEFAULT 0,
		last_check TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS config (
		key TEXT PRIMARY KEY,
		value TEXT
	);

	CREATE TABLE IF NOT EXISTS blocklist_cache (
		id INTEGER PRIMARY KEY,
		hostname TEXT UNIQUE NOT NULL,
		is_blocked INTEGER DEFAULT 0,
		type TEXT,
		category TEXT,
		cached_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_hostnames_hostname ON hostnames(hostname);
	CREATE INDEX IF NOT EXISTS idx_blocklist_cache_hostname ON blocklist_cache(hostname);
	`

	if _, err := db.Exec(schema); err != nil {
		return err
	}
	return nil
}

func (s *Store) AddHostname(hostname string, isBlocked bool) error {
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO hostnames (hostname, is_blocked, visits, last_check)
		 VALUES (?, ?, 1, ?)`,
		hostname, isBlocked, time.Now(),
	)
	return err
}

func (s *Store) GetHostname(hostname string) (*models.LocalHostname, error) {
	h := &models.LocalHostname{}
	err := s.db.QueryRow(
		"SELECT id, hostname, is_blocked, visits, last_check FROM hostnames WHERE hostname = ?",
		hostname,
	).Scan(&h.ID, &h.Hostname, &h.IsBlocked, &h.Visits, &h.LastCheck)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	return h, err
}

func (s *Store) IncrementVisits(hostname string) error {
	_, err := s.db.Exec(
		"UPDATE hostnames SET visits = visits + 1, last_check = ? WHERE hostname = ?",
		time.Now(), hostname,
	)
	return err
}

func (s *Store) GetUnreportedHostnames(limit int) ([]*models.LocalHostname, error) {
	rows, err := s.db.Query(
		`SELECT id, hostname, is_blocked, visits, last_check FROM hostnames 
		 ORDER BY visits DESC, last_check DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hostnames []*models.LocalHostname
	for rows.Next() {
		h := &models.LocalHostname{}
		if err := rows.Scan(&h.ID, &h.Hostname, &h.IsBlocked, &h.Visits, &h.LastCheck); err != nil {
			return nil, err
		}
		hostnames = append(hostnames, h)
	}
	return hostnames, rows.Err()
}

func (s *Store) GetDatabaseSize() (int64, error) {
	var size int64
	err := s.db.QueryRow("SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()").Scan(&size)
	return size, err
}

func (s *Store) ClearReportedHostnames() error {
	_, err := s.db.Exec("DELETE FROM hostnames WHERE visits = 0")
	return err
}

func (s *Store) GetConfig(key string) (string, error) {
	var value string
	err := s.db.QueryRow("SELECT value FROM config WHERE key = ?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

func (s *Store) SetConfig(key, value string) error {
	_, err := s.db.Exec(
		"INSERT OR REPLACE INTO config (key, value) VALUES (?, ?)",
		key, value,
	)
	return err
}

func (s *Store) Close() error {
	return s.db.Close()
}

// CacheBlocklist saves the entire blocklist to local cache
func (s *Store) CacheBlocklist(entries []*models.BlockedEntry) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM blocklist_cache"); err != nil {
		return fmt.Errorf("failed to clear blocklist cache: %w", err)
	}

	for _, entry := range entries {
		_, err := tx.Exec(
			`INSERT INTO blocklist_cache (hostname, is_blocked, type, category, cached_at)
			 VALUES (?, ?, ?, ?, ?)`,
			entry.Hostname, entry.IsBlocked, entry.Type, entry.Category, time.Now(),
		)
		if err != nil {
			return fmt.Errorf("failed to cache blocklist entry: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit blocklist cache: %w", err)
	}

	return nil
}

// GetCachedBlocklist retrieves the cached blocklist from local storage
func (s *Store) GetCachedBlocklist() ([]*models.BlockedEntry, error) {
	rows, err := s.db.Query(
		"SELECT hostname, is_blocked, type, category FROM blocklist_cache ORDER BY hostname",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query blocklist cache: %w", err)
	}
	defer rows.Close()

	var entries []*models.BlockedEntry
	for rows.Next() {
		entry := &models.BlockedEntry{}
		if err := rows.Scan(&entry.Hostname, &entry.IsBlocked, &entry.Type, &entry.Category); err != nil {
			return nil, fmt.Errorf("failed to scan blocklist entry: %w", err)
		}
		entries = append(entries, entry)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read blocklist cache: %w", err)
	}

	return entries, nil
}

// GetBlocklistCacheSize returns the number of cached entries
func (s *Store) GetBlocklistCacheSize() (int, error) {
	var count int
	err := s.db.QueryRow("SELECT COUNT(*) FROM blocklist_cache").Scan(&count)
	return count, err
}

// SetBlocklistVersion stores the current blocklist version hash
func (s *Store) SetBlocklistVersion(version string) error {
	_, err := s.db.Exec(
		"INSERT OR REPLACE INTO config (key, value) VALUES (?, ?)",
		"blocklist_version", version,
	)
	return err
}

// GetBlocklistVersion retrieves the stored blocklist version hash
func (s *Store) GetBlocklistVersion() (string, error) {
	var version string
	err := s.db.QueryRow("SELECT value FROM config WHERE key = ?", "blocklist_version").Scan(&version)
	if err == sql.ErrNoRows {
		return "", nil // Return empty string if not set yet
	}
	return version, err
}

// CachePolicy stores the policy in the config table
func (s *Store) CachePolicy(policy *models.Policy) error {
	data, err := json.Marshal(policy)
	if err != nil {
		return fmt.Errorf("failed to marshal policy: %w", err)
	}
	return s.SetConfig("cached_policy", string(data))
}

// GetCachedPolicy retrieves the stored policy
func (s *Store) GetCachedPolicy() (*models.Policy, error) {
	data, err := s.GetConfig("cached_policy")
	if err != nil {
		return nil, fmt.Errorf("failed to get cached policy: %w", err)
	}
	if data == "" {
		return nil, nil // No policy cached
	}

	var policy models.Policy
	if err := json.Unmarshal([]byte(data), &policy); err != nil {
		return nil, fmt.Errorf("failed to unmarshal policy: %w", err)
	}
	return &policy, nil
}

// GetLatestCacheTime returns the timestamp of the most recent cache entry
func (s *Store) GetLatestCacheTime() (time.Time, error) {
	var timestamp time.Time
	// Get the MAX cached_at from the blocklist cache
	err := s.db.QueryRow("SELECT MAX(cached_at) FROM blocklist_cache").Scan(&timestamp)
	if err == sql.ErrNoRows {
		return time.Time{}, nil // No cache
	}
	if err != nil {
		// Handle NULL result if table is empty but query succeeds (e.g. no rows)
		// But Scan should fail if result is NULL unless we use NullTime.
		// Since we handle Empty in CacheBlocklist (it clears it), it might be empty.
		// Let's check for count first or handle error simply.
		// If table is empty, MAX returns NULL, creating an error scanning into Time.
		return time.Time{}, nil
	}
	return timestamp, nil
}

func (s *Store) GetFileSize() (int64, error) {
	stat, err := os.Stat(s.dbPath)
	if err != nil {
		return 0, err
	}
	return stat.Size(), nil
}

func (s *Store) PurgeIfSizeExceeded(threshold int64) error {
	size, err := s.GetFileSize()
	if err != nil {
		return err
	}
	if size > threshold {
		// Delete old records, keep recent ones
		_, err = s.db.Exec("DELETE FROM hostnames WHERE last_check < datetime('now', '-30 days')")
		return err
	}
	return nil
}
