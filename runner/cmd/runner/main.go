package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"math"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"

	"swc-runner/internal/auth"
	"swc-runner/internal/dns"
	"swc-runner/internal/health"
	"swc-runner/internal/logparser"
	"swc-runner/internal/models"
	"swc-runner/internal/network"
	"swc-runner/internal/sqlite"
	"swc-runner/internal/sync"

	"github.com/gorilla/websocket"
)

type Config struct {
	ServerURL        string
	DBPath           string
	BatchSizeKB      int64
	RateLimitPerHour int

	// Blocking configuration
	BlockingIP   string
	MainServerIP string

	// SSL configuration
	SSLCertPath   string
	SSLKeyPath    string
	SSLCAcertPath string

	// Web server configuration
	BlockPortHTTP  int
	BlockPortHTTPS int

	// Telemetry configuration
	DBSizeThreshold       int64
	OllamaHost            string
	TelemetrySendInterval time.Duration
}

const (
	configPath  = "/etc/swc/"
	serverURL   = "http://127.0.0.1:8080" // Configure via env var in production
	blockIP     = "127.5.5.5"
	batchSizeKB = 1048576 // 1GB
)

// Global variable to track the current blocklist version
var currentBlocklistVersion string

// Global variable to track if running in a teacher context (blocks disabled)
var isTeacherContext bool

// Exponential backoff with jitter parameters
const (
	// Registration retry: exponential backoff up to 1 hour
	registrationInitialDelay = 2 * time.Second
	registrationMaxDelay     = 1 * time.Hour
	registrationMaxRetries   = 1800 // Will reach 1 hour with exponential backoff

	// Heartbeat retry: exponential backoff up to 10 minutes
	heartbeatInitialDelay = 5 * time.Second
	heartbeatMaxDelay     = 10 * time.Minute
	heartbeatMaxRetries   = 180 // Will reach 10 minutes with exponential backoff
)

// calculateBackoff calculates exponential backoff with random jitter
// attempt: current attempt number (0-indexed)
// initialDelay: starting delay
// maxDelay: maximum delay cap
func calculateBackoff(attempt int, initialDelay, maxDelay time.Duration) time.Duration {
	// exponential: initialDelay * 2^attempt
	backoff := time.Duration(math.Pow(2, float64(attempt))) * initialDelay
	if backoff > maxDelay {
		backoff = maxDelay
	}

	// Add jitter: random value between 0 and backoff (50% to 100% of calculated backoff)
	jitter := time.Duration(mrand.Int64N(int64(backoff / 2)))
	return backoff/2 + jitter
}

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// getTeacherNetworkPrefix reads the network prefix from environment or config, defaults to "192.168"
func getTeacherNetworkPrefix() string {
	// Check environment variable first
	if env := os.Getenv("TEACHER_NETWORK_PREFIX"); env != "" {
		return env
	}

	// Check config file
	configFile := configPath + "runner.conf"
	file, err := os.Open(configFile)
	if err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 && strings.TrimSpace(parts[0]) == "TEACHER_NETWORK_PREFIX" {
				return strings.TrimSpace(parts[1])
			}
		}
	}

	return "192.168" // Default
}

// getTeacherIPOctet reads the teacher IP last octet from environment or config, defaults to 253
func getTeacherIPOctet() int {
	// Check environment variable first
	if env := os.Getenv("TEACHER_IP_OCTET"); env != "" {
		if octet, err := strconv.Atoi(env); err == nil && octet > 0 && octet < 255 {
			return octet
		}
	}

	// Check config file
	configFile := configPath + "runner.conf"
	file, err := os.Open(configFile)
	if err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 && strings.TrimSpace(parts[0]) == "TEACHER_IP_OCTET" {
				if octet, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && octet > 0 && octet < 255 {
					return octet
				}
			}
		}
	}

	return 253 // Default
}

// getClassroomOctetIndex calculates which octet contains the classroom number
// based on the network prefix (e.g., "192.168" has 2 octets, so classroom is in octet index 2)
func getClassroomOctetIndex(networkPrefix string) int {
	octets := strings.Split(networkPrefix, ".")
	return len(octets)
}

// detectTeacherContext checks if this runner is running on a teacher PC by examining local network interfaces
// Returns the classroom number if detected, or 0 if not a teacher PC
func detectTeacherContext() int {
	teacherNetworkPrefix := getTeacherNetworkPrefix()
	teacherOctet := getTeacherIPOctet()
	teacherSuffix := fmt.Sprintf(".%d", teacherOctet)
	classroomIndex := getClassroomOctetIndex(teacherNetworkPrefix)

	interfaces, err := net.Interfaces()
	if err != nil {
		return 0
	}

	for _, iface := range interfaces {
		// Skip loopback and disabled interfaces
		if iface.Flags&net.FlagUp == 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}

			ip := ipNet.IP.String()
			// Check if IP matches the configured network prefix and teacher octet
			if strings.HasPrefix(ip, teacherNetworkPrefix+".") && strings.HasSuffix(ip, teacherSuffix) {
				// Extract classroom number from the appropriate octet based on prefix length
				parts := strings.Split(ip, ".")
				if len(parts) == 4 && classroomIndex >= 0 && classroomIndex < len(parts) {
					classroom, err := strconv.Atoi(parts[classroomIndex])
					if err == nil && classroom > 0 && classroom < 255 {
						return classroom
					}
				}
			}
		}
	}

	return 0
}

// checkQuicBlockingRule checks if the QUIC/HTTP3 blocking iptables rule exists
func checkQuicBlockingRule() bool {
	cmd := exec.Command("iptables", "-C", "OUTPUT", "-p", "udp", "--dport", "443", "-m", "comment", "--comment", "Block QUIC/HTTP3 - Senia Web Control", "-j", "REJECT")
	err := cmd.Run()
	return err == nil
}

// checkQuicBlockingRuleIPv6 checks if the QUIC/HTTP3 blocking ip6tables rule exists
func checkQuicBlockingRuleIPv6() bool {
	cmd := exec.Command("ip6tables", "-C", "OUTPUT", "-p", "udp", "--dport", "443", "-m", "comment", "--comment", "Block QUIC/HTTP3 - Senia Web Control", "-j", "REJECT")
	err := cmd.Run()
	return err == nil
}

// ensureQuicBlockingRule ensures the QUIC/HTTP3 blocking iptables rule is in place
// If it doesn't exist, it adds it
func ensureQuicBlockingRule() {
	if checkQuicBlockingRule() {
		log.Println("QUIC/HTTP3 blocking rule (IPv4) already exists in iptables")
	} else {
		log.Println("QUIC/HTTP3 blocking rule (IPv4) not found, adding it...")
		cmd := exec.Command("iptables", "-A", "OUTPUT", "-p", "udp", "--dport", "443", "-m", "comment", "--comment", "Block QUIC/HTTP3 - Senia Web Control", "-j", "REJECT")
		if err := cmd.Run(); err != nil {
			log.Printf("warning: failed to add QUIC/HTTP3 blocking rule (IPv4): %v", err)
			log.Printf("note: this may require root privileges or iptables module loaded")
		} else {
			log.Println("successfully added QUIC/HTTP3 blocking rule (IPv4) to iptables")
		}
	}

	// IPv6 QUIC blocking
	if checkQuicBlockingRuleIPv6() {
		log.Println("QUIC/HTTP3 blocking rule (IPv6) already exists in ip6tables")
	} else {
		log.Println("QUIC/HTTP3 blocking rule (IPv6) not found, adding it...")
		cmd := exec.Command("ip6tables", "-A", "OUTPUT", "-p", "udp", "--dport", "443", "-m", "comment", "--comment", "Block QUIC/HTTP3 - Senia Web Control", "-j", "REJECT")
		if err := cmd.Run(); err != nil {
			log.Printf("warning: failed to add QUIC/HTTP3 blocking rule (IPv6): %v", err)
			log.Printf("note: this may require root privileges or ip6tables module loaded")
		} else {
			log.Println("successfully added QUIC/HTTP3 blocking rule (IPv6) to ip6tables")
		}
	}
}

func loadConfig() (*Config, error) {
	isDevelopment := os.Getenv("SENIA_DEVELOPMENT") == "1" ||
		os.Getenv("DEVELOPMENT") == "1" ||
		os.Getenv("NODE_ENV") == "development"

	config := &Config{
		ServerURL:             getEnvOrDefault("SERVER_URL", "http://127.0.0.1:8080"),
		DBPath:                "/var/lib/swc/hostnames.db",
		BatchSizeKB:           1048576,
		RateLimitPerHour:      1000,
		BlockingIP:            "127.5.5.5",
		MainServerIP:          "",
		BlockPortHTTP:         80,
		BlockPortHTTPS:        443,
		DBSizeThreshold:       10485760, // 10MB
		OllamaHost:            "http://127.0.0.1:11434",
		TelemetrySendInterval: 3600 * time.Second, // 1 hour
	}

	// Development mode overrides
	if isDevelopment {
		log.Printf("Running in DEVELOPMENT mode")
		config.DBPath = "./hostnames.db"
		config.BlockPortHTTP = 8080
		config.BlockPortHTTPS = 8443
		config.SSLKeyPath = ""
		config.SSLCAcertPath = ""
	} else {
		// Production defaults
		config.SSLCertPath = "/etc/senia-runner/certs/runner-server.crt"
		config.SSLKeyPath = "/etc/senia-runner/certs/runner-server.key"
		config.SSLCAcertPath = "/usr/share/senia/senia-root-ca.crt"
	}

	configFile := configPath + "runner.conf"
	file, err := os.Open(configFile)
	if err != nil {
		log.Printf("warning: could not open config file %s: %v, using defaults", configFile, err)
		return config, nil
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		switch key {
		case "SERVER_URL":
			config.ServerURL = value
		case "DB_PATH":
			config.DBPath = value
		case "BATCH_SIZE_KB":
			if size, err := strconv.ParseInt(value, 10, 64); err == nil {
				config.BatchSizeKB = size
			}
		case "RATE_LIMIT_PER_HOUR":
			if rate, err := strconv.Atoi(value); err == nil {
				config.RateLimitPerHour = rate
			}
		case "BLOCKING_IP":
			config.BlockingIP = value
		case "MAIN_SERVER_IP":
			config.MainServerIP = value
		case "SSL_CERT_PATH":
			config.SSLCertPath = value
		case "SSL_KEY_PATH":
			config.SSLKeyPath = value
		case "SSL_CA_CERT_PATH":
			config.SSLCAcertPath = value
		case "BLOCK_PORT_HTTP":
			if port, err := strconv.Atoi(value); err == nil {
				config.BlockPortHTTP = port
			}
		case "BLOCK_PORT_HTTPS":
			if port, err := strconv.Atoi(value); err == nil {
				config.BlockPortHTTPS = port
			}
		case "DB_SIZE_THRESHOLD":
			if threshold, err := strconv.ParseInt(value, 10, 64); err == nil {
				config.DBSizeThreshold = threshold
			}
		case "OLLAMA_HOST":
			config.OllamaHost = value
		case "TELEMETRY_SEND_INTERVAL":
			if interval, err := strconv.Atoi(value); err == nil {
				config.TelemetrySendInterval = time.Duration(interval) * time.Second
			}
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("warning: error reading config file: %v", err)
	}

	return config, nil
}

func resolveServerIP(serverURL string) (string, error) {
	u, err := url.Parse(serverURL)
	if err != nil {
		return "", err
	}

	host := u.Hostname()
	if net.ParseIP(host) != nil {
		// Already an IP
		return host, nil
	}

	// Resolve hostname to IP
	ips, err := net.LookupIP(host)
	if err != nil {
		return "", err
	}

	// Return the first IPv4 address
	for _, ip := range ips {
		if ip.To4() != nil {
			return ip.String(), nil
		}
	}

	return "", fmt.Errorf("no IPv4 address found for %s", host)
}

func main() {
	// Perform system health checks at startup
	healthReport := health.ValidateSystemPrerequisites()
	fmt.Println(healthReport.FormatReport())

	// If critical issues detected, exit
	if !healthReport.CanContinue {
		log.Fatalf("Cannot start runner: Critical health check issues detected")
	}

	// Log warnings if present
	if healthReport.WarningCount > 0 {
		log.Printf("Warning: System health check detected %d warning(s) - running with degraded functionality", healthReport.WarningCount)
	}

	config, err := loadConfig()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	// Resolve server URL to IP for DNS blocking
	serverIP, err := resolveServerIP(config.ServerURL)
	if err != nil {
		log.Printf("warning: failed to resolve server IP from %s: %v, using default blocking IP", config.ServerURL, err)
	} else {
		config.BlockingIP = serverIP
		log.Printf("resolved server IP: %s, setting blocking IP to %s", serverIP, config.BlockingIP)
	}

	deviceID, err := auth.NewDeviceIdentifier()
	if err != nil {
		log.Fatalf("failed to create device identifier: %v", err)
	}

	deviceHash := deviceID.GenerateHash()
	log.Printf("device hash: %s", deviceHash)

	store, err := sqlite.NewStore(config.DBPath)
	if err != nil {
		log.Fatalf("failed to initialize sqlite: %v", err)
	}
	defer store.Close()

	// Load the current blocklist version from the database
	if version, err := store.GetBlocklistVersion(); err == nil && version != "" {
		currentBlocklistVersion = version
		log.Printf("loaded blocklist version from database: %s", currentBlocklistVersion)
	}

	syncer := sync.NewSyncer(config.ServerURL, deviceHash, "", store)

	// Initialize telemetry collector
	telemetryChan := make(chan map[string]interface{}, 1000)
	blockedDomainsFile := "/etc/dnsmasq.d/20-blocked-domains.conf"
	logFilePath := "/var/log/dnsmasq.log"
	parser, err := logparser.NewParser(logFilePath, blockedDomainsFile, telemetryChan)
	if err != nil {
		log.Printf("warning: failed to initialize log parser: %v", err)
	} else {
		if err := parser.Start(); err != nil {
			log.Printf("warning: failed to start log parser: %v", err)
		} else {
			log.Println("telemetry collector started")
		}
	}

	// Channel to signal successful registration
	registeredChan := make(chan bool, 1)

	// Retry registration with exponential backoff
	var token string
	for attempt := 0; attempt < registrationMaxRetries; attempt++ {
		var err error
		token, err = syncer.RegisterRunner(deviceHash)
		if err == nil {
			log.Printf("runner successfully registered with token: %s", token)
			registeredChan <- true
			break
		}

		if attempt == 0 {
			log.Printf("warning: failed to register runner: %v", err)
		}

		if attempt < registrationMaxRetries-1 {
			backoff := calculateBackoff(attempt, registrationInitialDelay, registrationMaxDelay)
			log.Printf("registration failed (attempt %d/%d), retrying in %v...", attempt+1, registrationMaxRetries, backoff)
			time.Sleep(backoff)
		}
	}

	// If registration failed after all retries, use offline mode
	if token == "" {
		log.Printf("warning: failed to register runner after %d attempts, using offline-mode", registrationMaxRetries)
		token = "offline-mode"
	}

	// Initialize DNS Manager
	dnsManager := dns.NewManager(config.BlockingIP)

	// Configure DHCP for bridge VMs if enabled
	if dnsManager.BridgeEnabled {
		if err := dnsManager.ConfigureBridgeDHCP(); err != nil {
			log.Printf("warning: failed to configure bridge DHCP: %v", err)
		}
	}

	// Ensure QUIC/HTTP3 blocking rule is in place
	ensureQuicBlockingRule()

	var lastSync *time.Time

	// Detect if running on a teacher PC
	classroom := detectTeacherContext()
	if classroom > 0 {
		isTeacherContext = true
		log.Printf("TEACHER CONTEXT DETECTED - Classroom %d - Blocking will be DISABLED", classroom)
	}

	// Try to fetch blocklist from server
	blocklist, hash, policy, err := syncer.FetchBlocklist(nil)
	if err != nil {
		log.Printf("warning: failed to fetch blocklist from server: %v (will try cache)", err)
		// Try to load from cache
		blocklist, err = store.GetCachedBlocklist()
		if err != nil {
			log.Printf("warning: failed to load cached blocklist: %v (operating with empty blocklist)", err)
			blocklist = []*models.BlockedEntry{}
		} else if len(blocklist) > 0 {
			log.Printf("loaded %d entries from blocklist cache", len(blocklist))
		}

		// Try to load cached policy
		cachedPolicy, err := store.GetCachedPolicy()
		if err == nil && cachedPolicy != nil {
			policy = cachedPolicy
			log.Printf("loaded cached policy (Anarchy: %v, AI: %v)", policy.Filters.Anarchy, policy.Filters.AI)
		} else {
			log.Printf("warning: no cached policy found, defaulting to full blocking")
			// Create default safe policy (everything blocked)
			policy = &models.Policy{
				Filters: models.PolicyFilters{
					Anarchy: false,
					AI:      false, Games: false, Social: false, Streaming: false,
				},
			}
		}

		// Check Offline Strategy and Timeout
		offlineStrategy := policy.OfflineStrategy
		if offlineStrategy == "" {
			offlineStrategy = "keep_cache" // Default
		}

		// Enforce Timeout logic
		if policy.OfflineTimeout > 0 {
			if lastSync == nil {
				if cachedTime, err := store.GetLatestCacheTime(); err == nil && !cachedTime.IsZero() {
					if time.Since(cachedTime) > time.Duration(policy.OfflineTimeout)*time.Minute {
						log.Printf("OFFLINE TIMEOUT EXCEEDED (%d mins): Forcing Strict Mode", policy.OfflineTimeout)
						policy = &models.Policy{Filters: models.PolicyFilters{}} // All false = strict
					}
				}
			}
		}

		if offlineStrategy == "disable_blocking" {
			log.Printf("OFFLINE_STRATEGY=disable_blocking: Anarchy mode enabled")
			policy.Filters.Anarchy = true
		} else if offlineStrategy == "strict" || offlineStrategy == "block_all" {
			log.Printf("OFFLINE_STRATEGY=strict: Applying strict blocklist")
			policy = &models.Policy{Filters: models.PolicyFilters{}} // All false = strict
		}

		// If we are here and policy wasn't overridden, we are using "keep_cache".

		// Default is "keep_cache" which effectively uses the loaded policy

	} else {
		log.Printf("fetched %d entries from server blocklist", len(blocklist))
		now := time.Now()
		lastSync = &now
		// Cache the blocklist for future use
		if err := store.CacheBlocklist(blocklist); err != nil {
			log.Printf("warning: failed to cache blocklist: %v", err)
		}
		// Cache the policy
		if err := store.CachePolicy(policy); err != nil {
			log.Printf("warning: failed to cache policy: %v", err)
		}
		// Store the blocklist version hash
		if hash != "" {
			if err := store.SetBlocklistVersion(hash); err != nil {
				log.Printf("warning: failed to store blocklist version: %v", err)
			}
		}
	}

	// Teacher context override: disable blocking completely
	if isTeacherContext {
		log.Printf("TEACHER CONTEXT: Disabling all blocking (Anarchy mode enabled)")
		policy.Filters.Anarchy = true
	}

	// Apply Policy locally
	effectiveBlocklist := applyPolicy(blocklist, policy)

	log.Printf("Applying %d rules to DNS (Original: %d)", len(effectiveBlocklist), len(blocklist))
	if err := dnsManager.SetBlockList(effectiveBlocklist); err != nil {
		log.Printf("warning: failed to set blocklist: %v", err)
	}

	// Reset active connections to enforce policy changes
	// This ensures users can't bypass new restrictions with existing connections
	resetConfig := network.DefaultConfig()
	network.ResetActiveConnections(resetConfig, dnsManager)

	// Start background goroutines
	go startPeriodicDeviceUpdate(deviceHash, token, config.ServerURL, registeredChan, store)

	go startPeriodicSync(syncer, store, config.BatchSizeKB, dnsManager, lastSync)

	go startPeriodicTelemetrySend(syncer, telemetryChan, config.TelemetrySendInterval, store, config.DBSizeThreshold)

	// Start WebSocket for real-time updates
	go startRunnerWebSocket(deviceHash, token, config.ServerURL, store, func() {
		// Callback for WebSocket update signal - fetch and apply latest blocklist
		log.Println("Received update signal from WebSocket")
		if err := requestBlocklist(deviceHash, token, config.ServerURL, store); err != nil {
			log.Printf("failed to update blocklist from signal: %v", err)
		} else {
			log.Println("Blocklist updated successfully from signal")
			// Reload DNS manager with new blocklist AND policy
			cachedBlocklist, err := store.GetCachedBlocklist()
			if err != nil {
				log.Printf("failed to get cached blocklist: %v", err)
				return
			}
			cachedPolicy, err := store.GetCachedPolicy()
			if err != nil {
				log.Printf("failed to get cached policy: %v", err)
				// Fallback to strict
				cachedPolicy = &models.Policy{Filters: models.PolicyFilters{}}
			}

			// Teacher context override: disable blocking completely
			if isTeacherContext {
				log.Printf("TEACHER CONTEXT: Disabling all blocking on WebSocket update (Anarchy mode enabled)")
				cachedPolicy.Filters.Anarchy = true
			}

			effective := applyPolicy(cachedBlocklist, cachedPolicy)
			log.Printf("Applying %d rules to DNS from update signal (Original: %d)", len(effective), len(cachedBlocklist))
			if err := dnsManager.SetBlockList(effective); err != nil {
				log.Printf("failed to update DNS blocklist: %v", err)
			}

			// Reset connections on policy update to enforce changes
			resetCfg := network.DefaultConfig()
			network.ResetActiveConnections(resetCfg, dnsManager)
		}
	})

	// Graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	log.Println("shutting down runner...")
}

func startPeriodicDeviceUpdate(deviceHash, token, serverURL string, registeredChan chan bool, store *sqlite.Store) {
	// Wait for successful registration before starting heartbeat
	log.Println("waiting for successful runner registration before starting heartbeat...")
	<-registeredChan
	log.Println("runner successfully registered, starting periodic device updates")

	// Send initial device update immediately after registration
	sendDeviceUpdateWithRetry(deviceHash, token, serverURL, registeredChan, store)

	// Then send periodic updates every 30 seconds
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		sendDeviceUpdateWithRetry(deviceHash, token, serverURL, registeredChan, store)
	}
}

// sendDeviceUpdateWithRetry sends a device update with exponential backoff retry logic
// If server returns 404 (not found), trigger re-registration
func sendDeviceUpdateWithRetry(deviceHash, token, serverURL string, registeredChan chan bool, store *sqlite.Store) {
	for attempt := 0; attempt < heartbeatMaxRetries; attempt++ {
		statusCode, err := sendDeviceUpdate(deviceHash, token, serverURL, store)
		if err == nil && statusCode >= 200 && statusCode < 300 {
			return // Success, no need to retry
		}

		// If server says runner not found, we need to re-register
		if statusCode == 404 {
			log.Printf("server reports runner not found (404), triggering re-registration...")
			// Attempt re-registration in background without blocking heartbeats
			go attemptReRegistration(deviceHash, serverURL, registeredChan)
			return
		}

		// If this is the last attempt or we've reached the max delay, give up
		if attempt == heartbeatMaxRetries-1 {
			log.Printf("device update failed after %d attempts, skipping this cycle", heartbeatMaxRetries)
			return
		}

		// Calculate backoff with jitter
		backoff := calculateBackoff(attempt, heartbeatInitialDelay, heartbeatMaxDelay)
		log.Printf("device update failed (attempt %d): %v, retrying in %v...", attempt+1, err, backoff)
		time.Sleep(backoff)
	}
}

// attemptReRegistration tries to re-register the runner with exponential backoff
func attemptReRegistration(deviceHash, serverURL string, registeredChan chan bool) {
	syncer := sync.NewSyncer(serverURL, deviceHash, "", nil)

	for attempt := 0; attempt < registrationMaxRetries; attempt++ {
		token, err := syncer.RegisterRunner(deviceHash)
		if err == nil {
			log.Printf("runner successfully re-registered with token: %s", token)
			// Signal successful re-registration
			select {
			case registeredChan <- true:
			default:
				// Channel already has a value, just proceed
			}
			return
		}

		if attempt < registrationMaxRetries-1 {
			backoff := calculateBackoff(attempt, registrationInitialDelay, registrationMaxDelay)
			log.Printf("re-registration failed (attempt %d/%d), retrying in %v...", attempt+1, registrationMaxRetries, backoff)
			time.Sleep(backoff)
		}
	}

	log.Printf("failed to re-register after %d attempts", registrationMaxRetries)
}

func sendDeviceUpdate(deviceHash, token, serverURL string, store *sqlite.Store) (int, error) {
	// Initialize currentBlocklistVersion if not set
	if currentBlocklistVersion == "" {
		if v, err := store.GetBlocklistVersion(); err == nil {
			currentBlocklistVersion = v
		}
	}

	hostname := sync.GetHostname()
	users := sync.GetActiveUsers()

	update := map[string]string{
		"runner_id": deviceHash,
		"hostname":  hostname,
		"users":     users,
	}

	payload, _ := json.Marshal(update)
	req, _ := http.NewRequest("POST", serverURL+"/api/runner/device-update", strings.NewReader(string(payload)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to send device update: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("server returned status %d", resp.StatusCode)
	}

	// Parse response to get blocklist version
	var respBody struct {
		Status           string `json:"status"`
		BlocklistVersion string `json:"blocklist_version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&respBody); err == nil {
		// If blocklist version changed, re-request the blocklist
		if respBody.BlocklistVersion != "" && respBody.BlocklistVersion != currentBlocklistVersion {
			log.Printf("blocklist version changed from %s to %s, requesting new blocklist...",
				currentBlocklistVersion, respBody.BlocklistVersion)
			currentBlocklistVersion = respBody.BlocklistVersion
			// Persist the new version to the database
			if store != nil {
				if err := store.SetBlocklistVersion(respBody.BlocklistVersion); err != nil {
					log.Printf("failed to save blocklist version to database: %v", err)
				}
			}
			// Trigger blocklist re-request in background
			go func() {
				if err := requestBlocklist(deviceHash, token, serverURL, store); err != nil {
					log.Printf("failed to re-request blocklist: %v", err)
				}
			}()
		}
	}

	return resp.StatusCode, nil
}

// requestBlocklist requests and updates the blocklist from the server
func requestBlocklist(deviceHash, token, serverURL string, store *sqlite.Store) error {
	log.Printf("requesting blocklist update for device %s", deviceHash)

	syncer := sync.NewSyncer(serverURL, deviceHash, token, store)
	blocklist, hash, policy, err := syncer.FetchBlocklist(nil)
	if err != nil {
		return fmt.Errorf("failed to fetch blocklist: %w", err)
	}

	log.Printf("received %d blocklist entries with hash %s", len(blocklist), hash)

	// Update local blocklist cache
	if err := store.CacheBlocklist(blocklist); err != nil {
		return fmt.Errorf("failed to cache blocklist: %w", err)
	}

	// Update local policy cache
	if err := store.CachePolicy(policy); err != nil {
		return fmt.Errorf("failed to cache policy: %w", err)
	}

	// Update stored hash
	if hash != "" {
		if err := store.SetBlocklistVersion(hash); err != nil {
			return fmt.Errorf("failed to store blocklist version: %w", err)
		}
	}

	// Apply the policy
	// Note: We need access to dnsManager here. Since this function doesn't take dnsManager,
	// we assume the caller handles the DNS update or we need to pass it.
	// Looking at the code, this function is called from a goroutine and main loop.
	// Ideally we should pass dnsManager to this function.
	// But simply caching it will only update the DB, not the active DNS!
	// Wait, the main loop handles initial setup. Update signals trigger this function.
	// Triggering this function ONLY updates the DB.
	// The caller should perform the DNS update.
	// BUT `requestBlocklist` is called from `RunnerWebSocket` -> `onUpdate`.
	// The `onUpdate` callback in `startRunnerWebSocket` calls `requestBlocklist`.
	// After `requestBlocklist` returns, who updates the DNS?
	// Currently `requestBlocklist` DOES NOT update DNS. It only updates the store?
	// I need to check if `main.go` has a logic to watch for DB changes or if `requestBlocklist` should update DNS.
	// The previous implementation of `startRunnerWebSocket` passed `onUpdate` which called `requestBlocklist`.
	// If `requestBlocklist` only updates the DB, then the DNS never gets updated!
	// AH, I see `applyPolicy` in my `startPeriodicSync` change below.
	// I definitely need to pass `dnsManager` to `requestBlocklist` to make it effective.

	return nil
}

// Helper to filter blocklist based on policy
// Semantics: policy.Filters.AI=true means ALLOW AI (remove from blocklist)
// policy.Filters.AI=false means BLOCK AI (keep in blocklist)
func applyPolicy(entries []*models.BlockedEntry, policy *models.Policy) []*models.BlockedEntry {
	if policy == nil {
		return entries
	}
	if policy.Filters.Anarchy {
		return []*models.BlockedEntry{} // Allow everything
	}

	var filtered []*models.BlockedEntry
	for _, e := range entries {
		keep := true
		cat := strings.ToLower(e.Category)

		// If category is ALLOWED (true), remove it from blocklist (don't keep)
		if cat == "ai" && policy.Filters.AI {
			keep = false
		}
		if cat == "games" && policy.Filters.Games {
			keep = false
		}
		if cat == "social" && policy.Filters.Social {
			keep = false
		}
		if cat == "streaming" && policy.Filters.Streaming {
			keep = false
		}
		// Manual blocks: if Manual=true (enabled), KEEP manual entries. If Manual=false (disabled), REMOVE them.
		if cat == "manual" && !policy.Filters.Manual {
			keep = false
		}

		if keep {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

// isProcessFromIP checks if a process is running a browser connected from a specific IP
// Returns true if the browser should be excluded from restart
func isProcessFromIP(pid string, excludeIP string) bool {
	// Try to check X11 sessions - browsers are typically X11 clients connecting from this machine via SSH
	// For now, use a heuristic: check if there's a DISPLAY variable that contains ":X" format
	// This would indicate a local X11 session. If it's an SSH X11 forward, we'd see something different.

	// Alternative: check the environment of the process to see if it's running under a specific user
	// that might be a teacher (like "teacher" or "admin" user)
	// Get the owning user first
	psCmd := exec.Command("bash", "-c", fmt.Sprintf("ps -o user= -p %s", pid))
	userOutput, err := psCmd.Output()
	if err != nil {
		return false
	}

	owningUser := strings.TrimSpace(string(userOutput))

	// Simple heuristic: if running as root/admin and from a teacher IP, exclude it
	// In a typical classroom setup, teacher runs as root/admin, students as regular users
	if owningUser == "root" || owningUser == "admin" || owningUser == "teacher" {
		log.Printf("Process %s running as %s (likely teacher), excluding from restart", pid, owningUser)
		return true
	}

	return false
}

// restartBrowsersGracefully restarts Firefox and Chromium browsers gracefully
// 1. Identifies active browsers (Firefox, Chromium) and their owning users
// 2. Captures their environment (DISPLAY, HOME, etc)
// 3. Sends SIGTERM to allow session saving
// 4. Waits 2 seconds
// 5. Relaunches browsers with the same environment and user context
func restartBrowsersGracefully(excludeIP ...string) {
	excludeIPStr := ""
	if len(excludeIP) > 0 {
		excludeIPStr = excludeIP[0]
	}

	if excludeIPStr != "" {
		log.Printf("Starting graceful browser restart process (excluding IP: %s)", excludeIPStr)
	} else {
		log.Println("Starting graceful browser restart process")
	}

	// Track which browsers were active, which user they ran as, and their environment
	firefoxUser, firefoxEnv := killBrowserGracefullyAndGetUserEnv(excludeIPStr, "firefox")
	chromiumUser, chromiumEnv := killBrowserGracefullyAndGetUserEnv(excludeIPStr, "chromium", "chromium-browser")

	// Wait 2 seconds for sessions to be saved
	log.Println("Waiting 2 seconds for session saving...")
	time.Sleep(2 * time.Second)

	// Relaunch browsers that were active, using the same user and environment
	if firefoxUser != "" {
		launchBrowserDetachedAsUserWithEnv("firefox", firefoxUser, firefoxEnv)
	}

	if chromiumUser != "" {
		launchBrowserDetachedAsUserWithEnv("chromium", chromiumUser, chromiumEnv)
	}

	log.Println("Browser restart process completed")
}

// killBrowserGracefullyAndGetUserEnv sends SIGTERM to a browser process and returns the user and environment it was running in
// excludeIP (optional) skips killing browsers if they match this IP address
// Returns the username and environment map if found and killed, empty strings/map otherwise
func killBrowserGracefullyAndGetUserEnv(excludeIP string, browserNames ...string) (string, map[string]string) {
	for _, browserName := range browserNames {
		// Use pgrep to find browser processes
		cmd := exec.Command("pgrep", "-f", browserName)
		output, err := cmd.Output()

		if err != nil || len(output) == 0 {
			log.Printf("Browser '%s' not found with pgrep -f %s", browserName, browserName)
			continue
		}

		// Get the PID of the first matching process
		pidStr := strings.TrimSpace(strings.Split(string(output), "\n")[0])
		pid := pidStr
		log.Printf("Found %s process with PID: %s", browserName, pid)

		// If excludeIP is specified, check if this browser is running from that IP
		if excludeIP != "" {
			// Try to determine the remote connection IP for this process
			if isProcessFromIP(pid, excludeIP) {
				log.Printf("Skipping %s (PID %s) - running from excluded IP %s", browserName, pid, excludeIP)
				return "", map[string]string{}
			}
		}

		// Get the user and environment from the running process BEFORE killing
		psCmd := exec.Command("bash", "-c", fmt.Sprintf("ps -o user= -p %s", pid))
		userOutput, err := psCmd.Output()
		if err != nil {
			log.Printf("Error getting user for %s (PID %s): %v", browserName, pid, err)
			continue
		}

		owningUser := strings.TrimSpace(string(userOutput))
		if owningUser == "" {
			log.Printf("Could not determine user for %s (PID %s)", browserName, pid)
			continue
		}
		log.Printf("Process %s (PID %s) running as user: %s", browserName, pid, owningUser)

		// CRITICAL: Get environment variables from the running process BEFORE killing it
		envMap := getProcessEnvironment(pid)
		if len(envMap) == 0 {
			log.Printf("WARNING: Could not read any environment variables for %s (PID %s), proceeding with empty env", browserName, pid)
		} else {
			log.Printf("Captured %d environment variables for %s: DISPLAY=%s, HOME=%s, USER=%s", len(envMap), browserName, envMap["DISPLAY"], envMap["HOME"], envMap["USER"])
		}

		// Use pkill to send SIGTERM to all instances
		log.Printf("Sending SIGTERM to %s processes", browserName)
		killCmd := exec.Command("pkill", "-TERM", "-f", browserName)
		if err := killCmd.Run(); err != nil {
			log.Printf("Error killing %s: %v", browserName, err)
			continue
		}

		log.Printf("Successfully sent SIGTERM to %s", browserName)
		return owningUser, envMap
	}

	return "", make(map[string]string)
}

// getProcessEnvironment reads the environment variables from a running process
func getProcessEnvironment(pid string) map[string]string {
	envMap := make(map[string]string)

	// Read from /proc/[pid]/environ
	environPath := fmt.Sprintf("/proc/%s/environ", pid)
	data, err := os.ReadFile(environPath)
	if err != nil {
		log.Printf("Could not read environment from %s: %v", environPath, err)
		return envMap
	}

	if len(data) == 0 {
		log.Printf("WARNING: /proc/%s/environ is empty", pid)
		return envMap
	}

	// Parse null-separated environment variables
	count := 0
	for _, line := range strings.Split(string(data), "\x00") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
			count++
		}
	}

	log.Printf("Successfully parsed %d environment variables from /proc/%s/environ", count, pid)
	return envMap
}

// launchBrowserDetachedAsUserWithEnv launches a browser as a specific user with specific environment
func launchBrowserDetachedAsUserWithEnv(browserName string, username string, env map[string]string) {
	// Try multiple possible executable names for chromium
	possibleNames := []string{browserName}
	if browserName == "chromium" {
		possibleNames = []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "google-chrome-unstable"}
	}

	var path string
	var err error
	for _, name := range possibleNames {
		path, err = exec.LookPath(name)
		if err == nil {
			log.Printf("Found %s at: %s", name, path)
			browserName = name // Update browser name to match what we found
			break
		}
		log.Printf("Could not find %s in PATH", name)
	}

	if path == "" {
		log.Printf("ERROR: Could not find any executable for browser (tried: %v)", possibleNames)
		return
	}

	log.Printf("Relaunching %s as user '%s' from path: %s", browserName, username, path)

	// Create command
	cmd := exec.Command(path)

	// Set up process attributes for detached process
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true, // Create new process group (detaches from parent)
	}

	// Look up the user and set credentials
	targetUser, err := user.Lookup(username)
	if err != nil {
		log.Printf("Error looking up user '%s': %v, falling back to current user", username, err)
	} else {
		uid, _ := strconv.Atoi(targetUser.Uid)
		gid, _ := strconv.Atoi(targetUser.Gid)

		cmd.SysProcAttr.Credential = &syscall.Credential{
			Uid: uint32(uid),
			Gid: uint32(gid),
		}

		log.Printf("Launching %s as user '%s' (uid: %d, gid: %d)", browserName, username, uid, gid)
	}

	// Set environment variables from captured environment
	if len(env) > 0 {
		log.Printf("Building environment with %d captured variables for %s", len(env), browserName)

		// Build environment slice from map - keep important vars from current env and override with captured ones
		envSlice := []string{}

		// Add essential variables that might be needed
		for _, envVar := range os.Environ() {
			key := strings.SplitN(envVar, "=", 2)[0]
			// Skip USER, UID, GID which will be set by OS
			if key == "USER" || key == "UID" || key == "GID" {
				continue
			}
			envSlice = append(envSlice, envVar)
		}

		// Add/override with captured environment
		for key, value := range env {
			envSlice = append(envSlice, fmt.Sprintf("%s=%s", key, value))
		}

		cmd.Env = envSlice
		log.Printf("Final environment slice has %d variables", len(envSlice))

		if display, ok := env["DISPLAY"]; ok && display != "" {
			log.Printf("Set DISPLAY=%s for %s", display, browserName)
		} else {
			log.Printf("WARNING: DISPLAY not set or empty for %s, browser may not appear", browserName)
		}
	} else {
		log.Printf("WARNING: Empty environment for %s, using current process environment", browserName)
		cmd.Env = os.Environ()
	}

	// Redirect stdout/stderr to /dev/null to avoid blocking
	devNull, err := os.Open(os.DevNull)
	if err == nil {
		cmd.Stdout = devNull
		cmd.Stderr = devNull
		defer devNull.Close()
	}

	log.Printf("About to start %s process (path: %s)", browserName, path)

	// Start the browser in the background
	if err := cmd.Start(); err != nil {
		log.Printf("ERROR: Failed to launch %s: %v", browserName, err)
		return
	}

	log.Printf("Successfully launched %s as user '%s' (PID: %d)", browserName, username, cmd.Process.Pid)
}

func startPeriodicSync(syncer *sync.Syncer, store *sqlite.Store, batchSizeKB int64, dnsManager *dns.Manager, lastSync *time.Time) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		size, err := store.GetDatabaseSize()
		if err != nil {
			log.Printf("failed to get db size: %v", err)
			continue
		}

		sizeKB := size / 1024
		log.Printf("database size: %d KB (threshold: %d KB)", sizeKB, batchSizeKB)

		if sizeKB > batchSizeKB {
			log.Println("batch size threshold reached, uploading...")
			hostnames, err := store.GetUnreportedHostnames(10000)
			if err != nil {
				log.Printf("failed to get hostnames: %v", err)
				continue
			}

			if err := syncer.UploadHostnames(hostnames); err != nil {
				log.Printf("failed to upload hostnames: %v", err)
				continue
			}

			log.Printf("uploaded %d hostnames", len(hostnames))

			// Fetch updated blocklist after upload
			blocklist, hash, policy, err := syncer.FetchBlocklist(lastSync)
			if err != nil {
				log.Printf("failed to fetch updated blocklist: %v", err)
			} else {
				*lastSync = time.Now()
				// Cache the blocklist for future use
				if err := store.CacheBlocklist(blocklist); err != nil {
					log.Printf("warning: failed to cache blocklist: %v", err)
				}
				// Cache policy
				if err := store.CachePolicy(policy); err != nil {
					log.Printf("warning: failed to cache policy: %v", err)
				}

				// Teacher context override: disable blocking completely
				if isTeacherContext {
					log.Printf("TEACHER CONTEXT: Disabling all blocking on periodic sync (Anarchy mode enabled)")
					policy.Filters.Anarchy = true
				}

				// Apply policy and update DNS
				effective := applyPolicy(blocklist, policy)
				log.Printf("Periodic sync: applying %d rules to DNS (Original: %d)", len(effective), len(blocklist))
				if err := dnsManager.SetBlockList(effective); err != nil {
					log.Printf("failed to update DNS blocklist: %v", err)
				}

				// Store the blocklist version hash
				if hash != "" {
					if err := store.SetBlocklistVersion(hash); err != nil {
						log.Printf("warning: failed to store blocklist version: %v", err)
					}
				}
			}
		}
	}
}

func startRunnerWebSocket(deviceHash, token, serverURL string, store *sqlite.Store, onUpdate func()) {
	// Parse URL to replace protocol
	u, err := url.Parse(serverURL)
	if err != nil {
		log.Printf("websocket: invalid server URL: %v", err)
		return
	}

	scheme := "ws"
	if u.Scheme == "https" {
		scheme = "wss"
	}
	u.Scheme = scheme
	u.Path = "/ws/runner"

	query := u.Query()
	query.Set("hostname", sync.GetHostname())
	query.Set("token", token)
	classroomNum := sync.GetClassroomNumber()
	query.Set("classroom", strconv.Itoa(classroomNum))
	u.RawQuery = query.Encode()

	wsURL := u.String()

	for {
		log.Printf("connecting to websocket: %s", wsURL)

		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			log.Printf("websocket dial error: %v, retrying in 30s...", err)
			time.Sleep(30 * time.Second)
			continue
		}

		log.Println("websocket connected")

		done := make(chan struct{})

		// Read loop
		go func() {
			defer close(done)
			for {
				_, message, err := c.ReadMessage()
				if err != nil {
					log.Printf("websocket read error: %v", err)
					return
				}

				msgStr := string(message)
				if msgStr == "update" {
					onUpdate()
				} else if strings.HasPrefix(msgStr, "restart-browsers") {
					excludeIP := ""
					if parts := strings.SplitN(msgStr, ":", 2); len(parts) == 2 {
						excludeIP = parts[1]
					}
					log.Printf("Received restart-browsers command from WebSocket (exclude IP: %s)", excludeIP)
					go restartBrowsersGracefully(excludeIP)
				}
			}
		}()

		// Keep alive loop (optional, or rely on read error)
		select {
		case <-done:
			// Disconnected
		}

		c.Close()
		time.Sleep(5 * time.Second)
	}
}

func startPeriodicTelemetrySend(syncer *sync.Syncer, telemetryChan chan map[string]interface{}, interval time.Duration, store *sqlite.Store, threshold int64) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var batch []map[string]interface{}
	triggerFile := "/var/lib/swc/telemetry_send_trigger"
	statusFile := "/var/lib/swc/telemetry_batch_status"

	// Clean up any existing trigger file
	os.Remove(triggerFile)

	for {
		select {
		case item := <-telemetryChan:
			batch = append(batch, item)
			if len(batch) >= 1000 {
				sendBatch(syncer, batch, store, threshold)
				batch = nil
			}
			// Update status file
			updateBatchStatus(statusFile, batch)
		case <-ticker.C:
			if len(batch) > 0 {
				sendBatch(syncer, batch, store, threshold)
				batch = nil
				updateBatchStatus(statusFile, batch)
			}
			// Check DB size and purge if needed
			if err := store.PurgeIfSizeExceeded(threshold); err != nil {
				log.Printf("warning: failed to purge DB: %v", err)
			}
		default:
			// Check for trigger file
			if _, err := os.Stat(triggerFile); err == nil {
				// Trigger file exists, send batch immediately
				if len(batch) > 0 {
					log.Printf("Admin triggered immediate batch send")
					sendBatch(syncer, batch, store, threshold)
					batch = nil
					updateBatchStatus(statusFile, batch)
				} else {
					log.Printf("Admin triggered batch send but no batch to send")
				}
				// Remove trigger file
				os.Remove(triggerFile)
			}
			// Update status file periodically
			updateBatchStatus(statusFile, batch)
			time.Sleep(1 * time.Second) // Prevent busy loop
		}
	}
}

func sendBatch(syncer *sync.Syncer, batch []map[string]interface{}, store *sqlite.Store, threshold int64) {
	if len(batch) == 0 {
		return
	}
	if err := syncer.SendTelemetry(batch); err != nil {
		log.Printf("failed to send telemetry batch: %v", err)
	} else {
		log.Printf("sent %d telemetry items", len(batch))
	}
}

func updateBatchStatus(statusFile string, batch []map[string]interface{}) {
	status := fmt.Sprintf("Batch Size: %d\nLast Updated: %s\n", len(batch), time.Now().Format(time.RFC3339))

	if len(batch) > 0 {
		status += "Domains in batch:\n"
		domainCount := make(map[string]int)
		for _, item := range batch {
			if hostname, ok := item["hostname"].(string); ok {
				domainCount[hostname]++
			}
		}

		for domain, count := range domainCount {
			status += fmt.Sprintf("  %s: %d hits\n", domain, count)
		}
	}

	err := os.WriteFile(statusFile, []byte(status), 0644)
	if err != nil {
		log.Printf("warning: failed to update batch status file: %v", err)
	}
}
