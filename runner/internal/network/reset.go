package network

import (
	"bufio"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"swc-runner/internal/dns"
)

// ConnectionResetConfig holds configuration for connection resets
type ConnectionResetConfig struct {
	MinUID            int
	MaxUID            int
	BlockQUICDuration time.Duration
	KillHTTP          bool
	KillHTTPS         bool
	ClearConntrack    bool
	AsyncTimeout      time.Duration
}

// DefaultConfig returns sensible defaults for connection resets
func DefaultConfig() ConnectionResetConfig {
	return ConnectionResetConfig{
		MinUID:            1000,
		MaxUID:            65533,
		BlockQUICDuration: 5 * time.Second,
		KillHTTP:          true,
		KillHTTPS:         true,
		ClearConntrack:    true,
		AsyncTimeout:      30 * time.Second,
	}
}

// ResetActiveConnections forcefully resets all active user connections to enforce policy changes
// This is called when blocking rules change to ensure browsers get fresh connections
// dnsManager is used to reload DNS rules (nil-safe, will skip DNS reload if not provided)
func ResetActiveConnections(config ConnectionResetConfig, dnsManager *dns.Manager) {
	// Run asynchronously with timeout to avoid blocking policy application
	go func() {
		done := make(chan struct{})
		go func() {
			resetConnectionsSync(config, dnsManager)
			close(done)
		}()

		select {
		case <-done:
			log.Println("Connection reset completed successfully")
		case <-time.After(config.AsyncTimeout):
			log.Printf("Connection reset timeout after %s", config.AsyncTimeout)
		}
	}()
}

// resetConnectionsSync performs the actual connection reset (runs in goroutine)
func resetConnectionsSync(config ConnectionResetConfig, dnsManager *dns.Manager) {
	log.Println("Starting connection reset sequence for policy enforcement...")

	// Step 1: Block QUIC to force TCP connections into fresh handshakes
	if config.BlockQUICDuration > 0 {
		blockQUICTemporarily(config.BlockQUICDuration, config.MinUID, config.MaxUID)
	}

	// Step 2: Kill existing HTTP/HTTPS connections for human users
	killUserConnections(config.MinUID, config.MaxUID, config.KillHTTP, config.KillHTTPS)

	// Step 3: Clear connection tracking to ensure clean state
	if config.ClearConntrack {
		clearConntrack()
	}

	// Step 4: Reload DNS via existing DNS manager (handles both dnsmasq and systemd-resolved)
	// Note: DNS reload happens when SetBlockList is called in main, not here
	// This sequence only handles connection termination and cache clearing

	log.Println("Connection reset sequence completed")
}

// blockQUICTemporarily blocks UDP 443 (QUIC) for human users to force TCP mode
// This ensures browsers can't use cached QUIC sessions to bypass DNS filtering
// The block is removed after duration to allow normal QUIC again
func blockQUICTemporarily(duration time.Duration, minUID, maxUID int) {
	log.Printf("Temporarily blocking QUIC (UDP 443) for %s to force fresh connections...", duration)

	uidRange := fmt.Sprintf("%d:%d", minUID, maxUID)

	// Block outgoing QUIC for human users
	cmd := exec.Command("iptables", "-A", "OUTPUT", "-p", "udp", "--dport", "443",
		"-m", "owner", "--uid-owner", uidRange, "-j", "REJECT", "--reject-with", "icmp-admin-prohibited")
	if err := cmd.Run(); err != nil {
		log.Printf("Warning: Failed to block QUIC: %v", err)
	}

	// Schedule removal after duration
	go func() {
		time.Sleep(duration)
		cmd := exec.Command("iptables", "-D", "OUTPUT", "-p", "udp", "--dport", "443",
			"-m", "owner", "--uid-owner", uidRange, "-j", "REJECT", "--reject-with", "icmp-admin-prohibited")
		if err := cmd.Run(); err != nil {
			log.Printf("Warning: Failed to restore QUIC: %v", err)
		} else {
			log.Println("QUIC restored, allowing new QUIC sessions")
		}
	}()
}

// killUserConnections terminates existing HTTP/HTTPS connections for human users
// Uses 'ss' (socket statistics) to find and kill established connections
func killUserConnections(minUID, maxUID int, killHTTP, killHTTPS bool) {
	log.Println("Terminating existing HTTP/HTTPS connections for active users...")

	uids, err := getHumanUIDs(minUID, maxUID)
	if err != nil {
		log.Printf("Warning: Failed to get user UIDs: %v", err)
		return
	}

	if len(uids) == 0 {
		log.Println("No active human users found")
		return
	}

	log.Printf("Found %d active users, killing their web connections...", len(uids))

	var wg sync.WaitGroup
	for _, uid := range uids {
		wg.Add(1)
		go func(userID int) {
			defer wg.Done()

			if killHTTPS {
				// Kill HTTPS (TCP 443)
				killConnectionByPort(userID, 443)
			}
			if killHTTP {
				// Kill HTTP (TCP 80)
				killConnectionByPort(userID, 80)
			}
		}(uid)
	}

	wg.Wait()
	log.Println("Connection termination complete")
}

// killConnectionByPort terminates all TCP connections for a specific user and port
func killConnectionByPort(uid, port int) {
	// Use ss (socket statistics) with -K flag to kill connections
	// Format: ss -K ( criteria ) matches and kills connections
	cmd := exec.Command("ss", "-K", "uid", strconv.Itoa(uid), "dport", "=", ":"+strconv.Itoa(port))
	if err := cmd.Run(); err != nil {
		// ss might not find connections, which is fine - not an error
		if !strings.Contains(err.Error(), "exit status 1") {
			log.Printf("Debug: ss killed connections for UID %d on port %d", uid, port)
		}
	}
}

// clearConntrack clears the conntrack table to remove tracked connections
// This ensures the kernel doesn't bypass filtering rules for existing connections
func clearConntrack() {
	log.Println("Clearing connection tracking table...")

	// Only run if conntrack is available
	if cmd := exec.Command("which", "conntrack"); cmd.Run() != nil {
		log.Println("conntrack not available, skipping connection tracking reset")
		return
	}

	// Clear all tracked connections
	// This is safe to run - the kernel will re-track as needed
	cmd := exec.Command("conntrack", "-F")
	if err := cmd.Run(); err != nil {
		log.Printf("Warning: Failed to clear conntrack: %v", err)
		// Try alternative method with iptables
		cmd := exec.Command("iptables", "-F")
		cmd.Run() // Silent fail if this also doesn't work
	} else {
		log.Println("Connection tracking table cleared")
	}
}

// getHumanUIDs retrieves all human user UIDs using getent (LDAP-aware)
func getHumanUIDs(minUID, maxUID int) ([]int, error) {
	var uids []int
	seenUIDs := make(map[int]bool) // Deduplicate

	// Use getent passwd to get all users (includes LDAP)
	out, err := exec.Command("getent", "passwd").Output()
	if err != nil {
		log.Printf("Warning: getent passwd failed: %v", err)
		return nil, err
	}

	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		parts := strings.Split(scanner.Text(), ":")
		if len(parts) < 3 {
			continue
		}

		uid, err := strconv.Atoi(parts[2])
		if err != nil {
			continue
		}

		// Only target human users (not system accounts, not root)
		if uid >= minUID && uid <= maxUID && !seenUIDs[uid] {
			uids = append(uids, uid)
			seenUIDs[uid] = true
		}
	}

	return uids, nil
}
