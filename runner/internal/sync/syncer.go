package sync

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"swc-runner/internal/auth"
	"swc-runner/internal/models"
	"swc-runner/internal/sqlite"
)

// isIgnoreUpstreamUpdates checks if upstream configuration updates should be ignored
// Reads from IGNORE_UPSTREAM_UPDATES env var or config file, defaults to false (updates enabled)
// When true, prevents overwriting teacher network prefix and IP octet from server responses
func isIgnoreUpstreamUpdates() bool {
	// Check environment variable first
	if env := os.Getenv("IGNORE_UPSTREAM_UPDATES"); env != "" {
		lower := strings.ToLower(env)
		return lower == "yes" || lower == "true" || lower == "1"
	}

	// Check config file
	configPath := "/etc/swc/"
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
			if len(parts) == 2 && strings.TrimSpace(parts[0]) == "IGNORE_UPSTREAM_UPDATES" {
				value := strings.ToLower(strings.TrimSpace(parts[1]))
				return value == "yes" || value == "true" || value == "1"
			}
		}
	}

	return false // Default: upstream updates enabled
}

// getTeacherNetworkPrefix returns the network prefix to identify teacher networks
// It reads from /etc/swc/runner.conf first, then environment variable, defaults to "192.168"
func getTeacherNetworkPrefix() string {
	// Check config file first
	configPath := "/etc/swc/runner.conf"
	if file, err := os.Open(configPath); err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 && strings.TrimSpace(parts[0]) == "TEACHER_NETWORK_PREFIX" {
				value := strings.TrimSpace(parts[1])
				if value != "" {
					return value
				}
			}
		}
	}

	// Fall back to environment variable
	if env := os.Getenv("TEACHER_NETWORK_PREFIX"); env != "" {
		return env
	}
	return "192.168" // Default
}

// getTeacherIPOctet returns the last octet to identify a teacher IP
// It reads from /etc/swc/runner.conf first, then environment variable, defaults to 253
func getTeacherIPOctet() int {
	// Check config file first
	configPath := "/etc/swc/runner.conf"
	if file, err := os.Open(configPath); err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 && strings.TrimSpace(parts[0]) == "TEACHER_IP_OCTET" {
				value := strings.TrimSpace(parts[1])
				if octet, err := strconv.Atoi(value); err == nil && octet > 0 && octet < 255 {
					return octet
				}
			}
		}
	}

	// Fall back to environment variable
	if env := os.Getenv("TEACHER_IP_OCTET"); env != "" {
		if octet, err := strconv.Atoi(env); err == nil && octet > 0 && octet < 255 {
			return octet
		}
	}
	return 253 // Default
}

// persistNetworkConfig writes the network configuration to /etc/swc/runner.conf
// This is called after successful registration with the server
// If IGNORE_UPSTREAM_UPDATES is enabled, this will skip updating network config
func persistNetworkConfig(networkPrefix string, ipOctet int) {
	// If upstream updates are ignored, don't overwrite network config
	if isIgnoreUpstreamUpdates() {
		return
	}

	configPath := "/etc/swc/"
	configFile := configPath + "runner.conf"

	// Only persist if values are valid
	if networkPrefix == "" && ipOctet <= 0 {
		return
	}

	// Read existing config to preserve other settings
	configMap := make(map[string]string)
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
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				value := strings.TrimSpace(parts[1])
				// Don't preserve network config settings - we'll update them
				if key != "TEACHER_NETWORK_PREFIX" && key != "TEACHER_IP_OCTET" {
					configMap[key] = value
				}
			}
		}
	}

	// Update with server-provided values
	if networkPrefix != "" {
		configMap["TEACHER_NETWORK_PREFIX"] = networkPrefix
	}
	if ipOctet > 0 {
		configMap["TEACHER_IP_OCTET"] = fmt.Sprintf("%d", ipOctet)
	}

	// Write back to config file
	newFile, err := os.Create(configFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not write network config to %s: %v\n", configFile, err)
		return
	}
	defer newFile.Close()

	// Write header
	newFile.WriteString("# Senia Web Control Runner Configuration\n")
	newFile.WriteString("# Auto-populated from server registration\n\n")

	// Write all settings
	for key, value := range configMap {
		fmt.Fprintf(newFile, "%s=%s\n", key, value)
	}
}

// Need to import bufio for the config file reading
// If bufio is not imported, add it to the imports above

type Syncer struct {
	serverURL  string
	runnerID   string
	token      string
	httpClient *http.Client
	store      *sqlite.Store
}

func NewSyncer(serverURL, runnerID, token string, store *sqlite.Store) *Syncer {
	return &Syncer{
		serverURL: serverURL,
		runnerID:  runnerID,
		token:     token,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		store: store,
	}
}

// GetHostname returns the system hostname (tamper-proof from kernel)
func GetHostname() string {
	hostname, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return hostname
}

// GetActiveUsers returns list of logged-in users by running the 'who' command
func GetActiveUsers() string {
	cmd := exec.Command("who")
	output, err := cmd.Output()
	if err != nil {
		// Fallback to reading /var/lib/swc/who.txt if command fails (legacy support)
		content, err := os.ReadFile("/var/lib/swc/who.txt")
		if err != nil {
			return ""
		}
		output = content
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	users := make(map[string]bool)
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) > 0 {
			users[parts[0]] = true
		}
	}
	var userList []string
	for u := range users {
		userList = append(userList, u)
	}
	sort.Strings(userList)
	return strings.Join(userList, ",")
}

func (s *Syncer) UploadHostnames(hostnames []*models.LocalHostname) error {
	if len(hostnames) == 0 {
		return nil
	}

	submissions := make([]models.HostnameSubmission, 0, len(hostnames))
	totalSize := int64(0)

	for _, h := range hostnames {
		submissions = append(submissions, models.HostnameSubmission{
			Hostname: h.Hostname,
			Count:    int(h.Visits),
		})
		totalSize += int64(len(h.Hostname))
	}

	hashData := fmt.Sprintf("%d:%s", len(submissions), time.Now().Format("20060102"))
	hash := fmt.Sprintf("%x", md5.Sum([]byte(hashData)))

	payload := models.BatchPayload{
		RunnerID:    s.runnerID,
		Token:       s.token,
		Hostnames:   submissions,
		Hash:        hash,
		Timestamp:   time.Now(),
		TotalSizeKB: totalSize / 1024,
	}

	// Check if traffic originated from bridge
	bridgeInfo, _ := auth.DetectBridgeTraffic("br0")
	if bridgeInfo != nil && bridgeInfo.IsBridgeTraffic {
		payload.BridgeTraffic = true
		payload.BridgeSourceMAC = bridgeInfo.SourceMAC
		payload.BridgeSourceIP = bridgeInfo.SourceIP
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal payload: %w", err)
	}

	url := fmt.Sprintf("%s/api/runner/batch-upload", s.serverURL)
	resp, err := s.httpClient.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to upload batch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("server returned %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

func (s *Syncer) FetchBlocklist(since *time.Time) ([]*models.BlockedEntry, string, *models.Policy, error) {
	url := fmt.Sprintf("%s/api/runner/blocklist", s.serverURL)
	if since != nil {
		url += fmt.Sprintf("?since=%s", since.Format(time.RFC3339))
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, "", nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", s.token))
	req.Header.Set("Runner-ID", s.runnerID)

	// Send current blocklist version
	currentVersion, err := s.store.GetBlocklistVersion()
	if err == nil && currentVersion != "" {
		req.Header.Set("X-Blocklist-Version", currentVersion)
	}

	// Add device information headers (tamper-proof)
	req.Header.Set("Device-Hostname", GetHostname())
	req.Header.Set("Device-Users", GetActiveUsers())

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, "", nil, fmt.Errorf("failed to fetch blocklist: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", nil, fmt.Errorf("server returned %d", resp.StatusCode)
	}

	var result struct {
		Hostnames []*models.BlockedEntry `json:"hostnames"`
		Hash      string                 `json:"hash"`
		Policy    *models.Policy         `json:"policy"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, "", nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return result.Hostnames, result.Hash, result.Policy, nil
}

func (s *Syncer) FetchCategories() ([]string, error) {
	url := fmt.Sprintf("%s/api/admin/categories", s.serverURL)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", s.token))
	req.Header.Set("Runner-ID", s.runnerID)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch categories: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server returned %d", resp.StatusCode)
	}

	var result struct {
		Categories []struct {
			Name string `json:"name"`
		} `json:"categories"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	var names []string
	for _, c := range result.Categories {
		names = append(names, c.Name)
	}

	return names, nil
}

// getClassroomOctetIndex calculates which octet contains the classroom number
// based on the network prefix (e.g., "192.168" has 2 octets, so classroom is in octet index 2)
func getClassroomOctetIndex(networkPrefix string) int {
	octets := strings.Split(networkPrefix, ".")
	return len(octets)
}

// GetClassroomNumber extracts the classroom number from the local IP
// If the IP matches {TEACHER_NETWORK_PREFIX}.X.<teacherOctet>, returns the classroom number X
// Otherwise returns 0
func GetClassroomNumber() int {
	teacherNetworkPrefix := getTeacherNetworkPrefix()
	teacherOctet := getTeacherIPOctet()
	teacherSuffix := fmt.Sprintf(".%d", teacherOctet)

	interfaces, err := net.Interfaces()
	if err != nil {
		return 0
	}

	classroomIndex := getClassroomOctetIndex(teacherNetworkPrefix)

	for _, iface := range interfaces {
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

func (s *Syncer) RegisterRunner(deviceHash string) (string, error) {
	payload := map[string]interface{}{
		"runner_id":        s.runnerID,
		"device_hash":      deviceHash,
		"hostname":         GetHostname(),
		"users":            GetActiveUsers(),
		"version":          models.CurrentMetadata.Version,
		"classroom_number": GetClassroomNumber(),
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal payload: %w", err)
	}

	url := fmt.Sprintf("%s/api/runner/register", s.serverURL)
	resp, err := s.httpClient.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("failed to register: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("server returned %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Token                string `json:"token"`
		TeacherNetworkPrefix string `json:"teacher_network_prefix"`
		TeacherIPOctet       int    `json:"teacher_ip_octet"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	// Persist network configuration from server to config file
	if result.TeacherNetworkPrefix != "" || result.TeacherIPOctet > 0 {
		persistNetworkConfig(result.TeacherNetworkPrefix, result.TeacherIPOctet)
	}

	return result.Token, nil
}

func (s *Syncer) CheckHostname(hostname string) (bool, error) {
	// First check local cache for exact match
	local, err := s.store.GetHostname(hostname)
	if err == nil && local != nil {
		s.store.IncrementVisits(hostname)
		return local.IsBlocked, nil
	}

	// Check cached blocklist for pattern matches
	cached, err := s.store.GetCachedBlocklist()
	if err == nil {
		for _, entry := range cached {
			if s.matchesType(hostname, entry.Hostname, entry.Type) {
				// Add to local for future quick checks
				s.store.AddHostname(hostname, true)
				return true, nil
			}
		}
	}

	// Fallback to server check
	url := fmt.Sprintf("%s/api/check", s.serverURL)
	payload := map[string]string{
		"hostname":  hostname,
		"device_id": s.runnerID,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}

	resp, err := s.httpClient.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return false, fmt.Errorf("failed to check hostname: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Blocked bool   `json:"blocked"`
		Message string `json:"message"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return false, err
	}

	s.store.AddHostname(hostname, result.Blocked)

	return result.Blocked, nil
}

func (s *Syncer) matchesType(hostname, blockedHostname, typ string) bool {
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
		return strings.Contains(hostname, blockedHostname)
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

func (s *Syncer) SendTelemetry(telemetry []map[string]interface{}) error {
	url := fmt.Sprintf("%s/api/telemetry/analyze", s.serverURL)
	payload := map[string]interface{}{
		"device_id": s.runnerID,
		"telemetry": telemetry,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal telemetry: %w", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send telemetry: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telemetry send failed with status: %d", resp.StatusCode)
	}

	return nil
}
