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

// RunnerConfig almacena la configuración local del runner
type RunnerConfig struct {
	RunnerID       string
	DeviceHash     string
	ServerURL      string
	Token          string
	LastSync       time.Time
	BatchSizeKB    int64
	RateLimitPerHr int
}

// LocalHostname representa un hostname en la SQLite local
type LocalHostname struct {
	ID        int64     `db:"id"`
	Hostname  string    `db:"hostname"`
	IsBlocked bool      `db:"is_blocked"`
	Visits    int64     `db:"visits"`
	LastCheck time.Time `db:"last_check"`
}

// HostnameSubmission es lo que se envía al servidor
type HostnameSubmission struct {
	Hostname string `json:"hostname"`
	Count    int    `json:"count"`
}

// BatchPayload estructura del batch upload
type BatchPayload struct {
	RunnerID        string               `json:"runner_id"`
	Token           string               `json:"token"`
	Hostnames       []HostnameSubmission `json:"hostnames"`
	Hash            string               `json:"hash"`
	Timestamp       time.Time            `json:"timestamp"`
	TotalSizeKB     int64                `json:"total_size_kb"`
	BridgeTraffic   bool                 `json:"bridge_traffic,omitempty"`
	BridgeSourceMAC string               `json:"bridge_source_mac,omitempty"`
	BridgeSourceIP  string               `json:"bridge_source_ip,omitempty"`
}

// BlockedEntry represents a blocked hostname entry from server
type BlockedEntry struct {
	ID        int64  `json:"id"`
	Hostname  string `json:"hostname"`
	Type      string `json:"type"`
	Category  string `json:"category"`
	IsBlocked bool   `json:"is_blocked"`
}

// PolicyFilters defines which categories are Allowed (true) or Blocked (false)
type PolicyFilters struct {
	Anarchy   bool `json:"anarchy"`
	AI        bool `json:"ai"`
	Games     bool `json:"games"`
	Social    bool `json:"social"`
	Streaming bool `json:"streaming"`
	Manual    bool `json:"manual"`
}

// Policy represents the policy received from the server
type Policy struct {
	Filters         PolicyFilters `json:"filters"`
	OfflineStrategy string        `json:"offline_strategy,omitempty"` // "keep_cache", "strict", "disable_blocking"
	OfflineTimeout  int           `json:"offline_timeout,omitempty"`  // Minutes before forcing safe mode (0=infinite)
}
