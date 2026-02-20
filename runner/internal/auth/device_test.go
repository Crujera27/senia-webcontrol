package auth

import (
	"testing"
)

func TestNewDeviceIdentifier(t *testing.T) {
	dev, err := NewDeviceIdentifier()
	if err != nil {
		t.Fatalf("NewDeviceIdentifier failed: %v", err)
	}

	if dev == nil {
		t.Fatal("Expected non-nil DeviceIdentifier")
	}

	if dev.hostname == "" {
		t.Error("Expected non-empty hostname")
	}
}

func TestGenerateHash(t *testing.T) {
	dev, err := NewDeviceIdentifier()
	if err != nil {
		t.Fatalf("NewDeviceIdentifier failed: %v", err)
	}

	hash := dev.GenerateHash()

	if len(hash) != 32 {
		t.Errorf("Expected hash length 32, got %d", len(hash))
	}

	hash2 := dev.GenerateHash()
	if hash != hash2 {
		t.Errorf("Hash should be consistent, got %s then %s", hash, hash2)
	}
}

func TestGenerateTokenFunction(t *testing.T) {
	deviceHash := "abc123def456"
	secret := "test-secret"

	token := GenerateToken(deviceHash, secret)

	if token == "" {
		t.Error("Expected non-empty token")
	}

	if len(token) != 32 {
		t.Errorf("Expected token length 32 (MD5 hex), got %d", len(token))
	}

	token2 := GenerateToken(deviceHash, secret)
	if token != token2 {
		t.Errorf("Token should be deterministic, got %s then %s", token, token2)
	}

	token3 := GenerateToken(deviceHash, "different-secret")
	if token == token3 {
		t.Error("Different secrets should produce different tokens")
	}
}
