package models

import (
	"testing"
	"time"
)

func TestLocalHostname(t *testing.T) {
	now := time.Now()
	lh := LocalHostname{
		ID:        1,
		Hostname:  "example.com",
		IsBlocked: false,
		Visits:    5,
		LastCheck: now,
	}

	if lh.ID != 1 {
		t.Errorf("Expected ID 1, got %d", lh.ID)
	}

	if lh.Hostname != "example.com" {
		t.Errorf("Expected hostname 'example.com', got %s", lh.Hostname)
	}

	if lh.Visits != 5 {
		t.Errorf("Expected 5 visits, got %d", lh.Visits)
	}
}

func TestHostnameSubmission(t *testing.T) {
	hs := HostnameSubmission{
		Hostname: "chatgpt.com",
		Count:    10,
	}

	if hs.Hostname != "chatgpt.com" {
		t.Errorf("Expected hostname 'chatgpt.com', got %s", hs.Hostname)
	}

	if hs.Count != 10 {
		t.Errorf("Expected count 10, got %d", hs.Count)
	}
}

func TestBatchPayload(t *testing.T) {
	now := time.Now()
	bp := BatchPayload{
		RunnerID:    "runner-123",
		Token:       "token-abc",
		Hash:        "hash-xyz",
		Timestamp:   now,
		TotalSizeKB: 512,
		Hostnames: []HostnameSubmission{
			{
				Hostname: "ai.com",
				Count:    5,
			},
		},
	}

	if bp.RunnerID != "runner-123" {
		t.Errorf("Expected RunnerID 'runner-123', got %s", bp.RunnerID)
	}

	if len(bp.Hostnames) != 1 {
		t.Errorf("Expected 1 hostname, got %d", len(bp.Hostnames))
	}

	if bp.TotalSizeKB != 512 {
		t.Errorf("Expected size 512KB, got %d", bp.TotalSizeKB)
	}
}
