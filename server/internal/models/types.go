package models

import (
	_ "embed"
	"encoding/json"
	"time"
)

//go:embed metadata.json
var metadataJSON []byte

type Metadata struct {
	Version     string `json:"version"`
	Name        string `json:"name"`
	Description string `json:"description"`
	BuildTime   string `json:"build_time"`
	GitCommit   string `json:"git_commit"`
}

var CurrentMetadata Metadata

func init() {
	json.Unmarshal(metadataJSON, &CurrentMetadata)
}

// RequestLog represents a domain access request
type RequestLog struct {
	RequestID string    `json:"request_id" db:"request_id"`
	DeviceID  string    `json:"device_id" db:"device_id"`
	Domain    string    `json:"domain" db:"domain"`
	Allowed   bool      `json:"allowed" db:"allowed"`
	Timestamp time.Time `json:"timestamp" db:"timestamp"`
}

// Hostname represents a hostname submitted by runners
type Hostname struct {
	ID             int64     `json:"id" db:"id"`
	Hostname       string    `json:"hostname" db:"hostname"`
	Visits         int64     `json:"visits" db:"visits"`
	IsBlocked      bool      `json:"is_blocked" db:"is_blocked"`
	Type           string    `json:"type" db:"type"`
	Category       string    `json:"category" db:"category"`
	MatchedPattern string    `json:"matched_pattern" db:"-"` // The actual pattern matched (e.g., *.ai or chatgpt.com)
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time `json:"updated_at" db:"updated_at"`
}

// Runner represents a local runner instance
type Runner struct {
	ID               string    `json:"id" db:"id"`
	Hostname         string    `json:"hostname" db:"hostname"`
	DeviceHash       string    `json:"device_hash" db:"device_hash"`
	Token            string    `json:"token" db:"token"`
	LastSeen         time.Time `json:"last_seen" db:"last_seen"`
	Status           string    `json:"status" db:"status"` // active, inactive, rate_limited
	BlocklistVersion string    `json:"blocklist_version" db:"blocklist_version"`
	Version          string    `json:"version" db:"version"`
	ClassroomNumber  int       `json:"classroom_number" db:"classroom_number"`
	CreatedAt        time.Time `json:"created_at" db:"created_at"`
}

// Alert represents an accumulated alert
type Alert struct {
	ID        int64      `json:"id" db:"id"`
	RunnerID  string     `json:"runner_id" db:"runner_id"`
	Type      string     `json:"type" db:"type"` // rate_limited, abuse, error
	Count     int        `json:"count" db:"count"`
	Details   string     `json:"details" db:"details"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
	SentAt    *time.Time `json:"sent_at" db:"sent_at"`
}

// BatchUpload represents metadata for a batch upload from runner
type BatchUpload struct {
	ID       int64     `json:"id" db:"id"`
	RunnerID string    `json:"runner_id" db:"runner_id"`
	Count    int       `json:"count" db:"count"`
	SizeKB   int64     `json:"size_kb" db:"size_kb"`
	Hash     string    `json:"hash" db:"hash"` // checksum for integrity
	UploadAt time.Time `json:"uploaded_at" db:"uploaded_at"`
}

// Category represents a blocking category
type Category struct {
	ID          int64     `json:"id" db:"id"`
	Name        string    `json:"name" db:"name"`
	Description string    `json:"description" db:"description"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
}

// User represents an admin user
type User struct {
	ID           int       `json:"id" db:"id"`
	Username     string    `json:"username" db:"username"`
	Email        string    `json:"email" db:"email"`
	PasswordHash string    `json:"-" db:"password_hash"` // Never serialize password hash to JSON
	Role         string    `json:"role" db:"role"`       // admin or viewer
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time `json:"updated_at" db:"updated_at"`
}

// PolicyProfile represents a content policy profile
type PolicyProfile struct {
	ID                 int       `json:"id" db:"id"`
	Name               string    `json:"name" db:"name"`
	Description        string    `json:"description" db:"description"`
	ExcludedCategories string    `json:"excluded_categories" db:"excluded_categories"` // JSON array
	CreatedAt          time.Time `json:"created_at" db:"created_at"`
}

// ClassroomPolicy represents the active policy for a classroom
type ClassroomPolicy struct {
	ID                    int        `json:"id" db:"id"`
	ClassroomNumber       int        `json:"classroom_number" db:"classroom_number"`
	ActiveProfileID       *int       `json:"active_profile_id" db:"active_profile_id"`
	ActiveTeacherDeviceID *string    `json:"active_teacher_device_id" db:"active_teacher_device_id"`
	ProfileActivatedAt    *time.Time `json:"profile_activated_at" db:"profile_activated_at"`
	CreatedAt             time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at" db:"updated_at"`
}

// UserSession represents a user session on a runner
type UserSession struct {
	ID        int64     `json:"id" db:"id"`
	RunnerID  string    `json:"runner_id" db:"runner_id"`
	Username  string    `json:"username" db:"username"`
	FirstSeen time.Time `json:"first_seen" db:"first_seen"`
	LastSeen  time.Time `json:"last_seen" db:"last_seen"`
	IsActive  bool      `json:"is_active" db:"is_active"`
}

// BlockIncident represents a blocked access attempt
type BlockIncident struct {
	BlockID         string    `json:"block_id" db:"block_id"`
	Hostname        string    `json:"hostname" db:"hostname"`
	CategoryID      *int64    `json:"category_id" db:"category_id"`
	BlockedAt       time.Time `json:"blocked_at" db:"blocked_at"`
	ClientIP        string    `json:"client_ip" db:"client_ip"`
	RunnerHostname  string    `json:"runner_hostname" db:"runner_hostname"`
	ActiveUsers     string    `json:"active_users" db:"active_users"` // Comma-separated list of usernames
	ClassroomID     *int      `json:"classroom_id" db:"classroom_id"`
	BridgeTraffic   bool      `json:"bridge_traffic" db:"bridge_traffic"`
	BridgeSourceMAC string    `json:"bridge_source_mac" db:"bridge_source_mac"`
	BridgeSourceIP  string    `json:"bridge_source_ip" db:"bridge_source_ip"`
}

// DeviceAttempts represents device blocked attempts for reports
type DeviceAttempts struct {
	DeviceID string `json:"device_id"`
	Attempts int    `json:"attempts"`
}
