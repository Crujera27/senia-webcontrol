package dns

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"swc-runner/internal/models"
)

var dnsmasqConfPath = "/etc/dnsmasq.d/swc.conf"
var dnsmasqPidPath = "/var/run/dnsmasq/dnsmasq.pid"
var blockedHostsPath = "/var/lib/swc/blocked-domains.txt"
var protectionDisabledPath = "/var/lib/swc/protection.disabled"
var bridgeConfPath = "/etc/swc/bridge.conf"

type Manager struct {
	mu              sync.RWMutex
	blockIP         string
	blocklist       map[string]bool
	blockMap        map[string]*models.BlockedEntry
	BridgeEnabled   bool
	BridgeInterface string
}

func NewManager(blockIP string) *Manager {
	manager := &Manager{
		blockIP:   blockIP,
		blocklist: make(map[string]bool),
		blockMap:  make(map[string]*models.BlockedEntry),
	}

	// Detect bridge configuration
	manager.detectBridgeConfiguration()

	return manager
}

// detectBridgeConfiguration reads bridge configuration from file
func (m *Manager) detectBridgeConfiguration() {
	file, err := os.Open(bridgeConfPath)
	if err != nil {
		// Bridge configuration not found - this is OK, bridge may not be in use
		return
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
		case "BRIDGE_NAME":
			// Bridge name detected (usually br0)
		case "BRIDGE_INTERFACE":
			m.BridgeInterface = value
		case "BRIDGE_ENABLED":
			m.BridgeEnabled = (value == "true" || value == "1")
		}
	}

	if m.BridgeEnabled && m.BridgeInterface != "" {
		fmt.Printf("Bridge detected: %s enabled on interface %s\n", "br0", m.BridgeInterface)
	}
}

// SetBlockList reemplaza la lista de bloqueos en dnsmasq
func (m *Manager) SetBlockList(entries []*models.BlockedEntry) error {
	if isProtectionDisabled() {
		fmt.Printf("warning: protection disabled by %s, ignoring blocklist update\n", protectionDisabledPath)
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	return m.setBlockListDnsmasq(entries)
}

// isProtectionDisabled checks if the protection disable flag file exists
func isProtectionDisabled() bool {
	_, err := os.Stat(protectionDisabledPath)
	return err == nil // File exists if err is nil
}

func (m *Manager) setBlockListDnsmasq(entries []*models.BlockedEntry) error {
	// Clear existing maps to ensure clean state (e.g. for Anarchy mode / empty list)
	m.blocklist = make(map[string]bool)
	m.blockMap = make(map[string]*models.BlockedEntry)

	for _, entry := range entries {
		// Determine if this is a TLD block (starts with *)
		if strings.HasPrefix(entry.Hostname, "*.") {
			entry.Type = "tld"
		} else {
			entry.Type = "domain"
		}

		if entry.IsBlocked {
			m.blocklist[entry.Hostname] = true
			m.blockMap[entry.Hostname] = entry
		} else {
			delete(m.blocklist, entry.Hostname)
			delete(m.blockMap, entry.Hostname)
		}
	}

	// Regenerate files
	var domainLines []string
	var tldLines []string

	for hostname, entry := range m.blockMap {
		if entry.Type == "tld" {
			// Extract TLD from *.ai -> .ai or *.co.uk -> .co.uk
			tld := strings.TrimPrefix(hostname, "*")
			tldLines = append(tldLines, fmt.Sprintf("address=/%s/%s", tld, m.blockIP))
		} else {
			// Regular domain
			domainLines = append(domainLines, fmt.Sprintf("%s %s", m.blockIP, hostname))
		}
	}

	// Domain blocks
	domainData := strings.Join(domainLines, "\n")
	if len(domainLines) > 0 {
		domainData += "\n"
	}
	err := os.WriteFile(blockedHostsPath, []byte(domainData), 0644)
	if err != nil {
		return fmt.Errorf("failed to write blocked domains file: %w", err)
	}

	// TLD blocks
	tldData := strings.Join(tldLines, "\n")
	if len(tldLines) > 0 {
		tldData += "\n"
	}
	err = os.WriteFile(dnsmasqConfPath, []byte(tldData), 0644)
	if err != nil {
		return fmt.Errorf("failed to write dnsmasq conf: %w", err)
	}

	return m.reloadDnsmasq()
}

func (m *Manager) reloadDnsmasq() error {
	cmd := exec.Command("systemctl", "reload", "dnsmasq")
	err := cmd.Run()
	if err != nil {
		cmd = exec.Command("systemctl", "restart", "dnsmasq")
		err = cmd.Run()
		if err != nil {
			cmd = exec.Command("killall", "-HUP", "dnsmasq")
			return cmd.Run()
		}
	}

	// Also flush systemd-resolved caches as requested
	m.flushSystemdCache()

	return nil
}

// ConfigureBridgeDHCP configures DHCP on the bridge if enabled
func (m *Manager) ConfigureBridgeDHCP() error {
	if !m.BridgeEnabled || m.BridgeInterface == "" {
		return nil
	}

	dhcpConfPath := "/etc/dnsmasq.d/10-bridge-dhcp.conf"

	// Get the bridge IP address
	bridgeIP := m.getBridgeIP()
	if bridgeIP == "" {
		fmt.Printf("Warning: Could not detect bridge IP address, DHCP configuration skipped\n")
		return nil
	}

	// Calculate DHCP range (network with last octet starting at 100)
	ipParts := strings.Split(bridgeIP, ".")
	if len(ipParts) != 4 {
		return fmt.Errorf("invalid bridge IP format: %s", bridgeIP)
	}

	networkPrefix := strings.Join(ipParts[:3], ".")
	dhcpStart := networkPrefix + ".100"
	dhcpEnd := networkPrefix + ".250"

	// Generate DHCP configuration
	dhcpConfig := fmt.Sprintf(`# Bridge DHCP Configuration
interface=br0
dhcp-range=%s,%s,255.255.255.0,12h
dhcp-option=option:dns-server,%s
`, dhcpStart, dhcpEnd, bridgeIP)

	err := os.WriteFile(dhcpConfPath, []byte(dhcpConfig), 0644)
	if err != nil {
		return fmt.Errorf("failed to write bridge DHCP config: %w", err)
	}

	fmt.Printf("Bridge DHCP configured: %s-%s\n", dhcpStart, dhcpEnd)
	return m.reloadDnsmasq()
}

// getBridgeIP retrieves the IP address of the bridge interface
func (m *Manager) getBridgeIP() string {
	cmd := exec.Command("ip", "addr", "show", "br0")
	output, err := cmd.Output()
	if err != nil {
		return ""
	}

	// Look for "inet" line and extract the IP
	for _, line := range strings.Split(string(output), "\n") {
		if strings.Contains(line, "inet ") && !strings.Contains(line, "inet6") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				// Return just the IP part (without CIDR notation)
				ip := strings.Split(parts[1], "/")[0]
				return ip
			}
		}
	}

	return ""
}

func (m *Manager) flushSystemdCache() {
	// Try resolvectl (newer systems)
	cmd := exec.Command("resolvectl", "flush-caches")
	if err := cmd.Run(); err != nil {
		// Try systemd-resolve (older systems)
		cmd = exec.Command("systemd-resolve", "--flush-caches")
		cmd.Run()
	}
}

// GetBlockedEntry returns the blocked entry for a hostname, checking exact match, subdomains, and TLDs
func (m *Manager) GetBlockedEntry(hostname string) *models.BlockedEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if entry, ok := m.blockMap[hostname]; ok {
		return entry
	}

	parts := strings.Split(hostname, ".")
	for i := 1; i < len(parts); i++ {
		subdomain := strings.Join(parts[i:], ".")
		if entry, ok := m.blockMap[subdomain]; ok && entry.Type == "domain" {
			return entry
		}
	}

	if len(parts) > 1 {
		tld := parts[len(parts)-1]
		if entry, ok := m.blockMap[tld]; ok && entry.Type == "tld" {
			return entry
		}
	}

	return nil
}
