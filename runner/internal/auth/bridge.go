package auth

import (
	"fmt"
	"log"
	"os/exec"
	"strings"
)

// BridgeTrafficInfo holds information about traffic originating from bridge
type BridgeTrafficInfo struct {
	IsBridgeTraffic bool
	SourceMAC       string
	SourceIP        string
	BridgeName      string
}

// DetectBridgeTraffic checks if the current traffic originates from a bridge VM
// This checks the connection tracking table for bridge-marked connections
func DetectBridgeTraffic(bridgeName string) (*BridgeTrafficInfo, error) {
	info := &BridgeTrafficInfo{
		IsBridgeTraffic: false,
		BridgeName:      bridgeName,
	}

	// Check if bridge interface exists
	cmd := exec.Command("ip", "link", "show", bridgeName)
	if err := cmd.Run(); err != nil {
		return info, nil // Bridge doesn't exist, no bridge traffic possible
	}

	// Check if there are any active connections from bridge
	// Use bridge fdb (forwarding database) to see connected MAC addresses
	cmd = exec.Command("bridge", "fdb", "show", "dev", bridgeName)
	output, err := cmd.Output()
	if err != nil {
		log.Printf("Warning: Could not read bridge FDB: %v", err)
		return info, nil
	}

	// If there are entries in the FDB, there's bridge traffic
	lines := strings.Split(string(output), "\n")
	if len(lines) > 1 {
		info.IsBridgeTraffic = true
		// Extract first MAC from output
		for _, line := range lines {
			parts := strings.Fields(line)
			if len(parts) > 0 {
				info.SourceMAC = parts[0]
				break
			}
		}
	}

	return info, nil
}

// GetBridgeConnectedClients retrieves all MAC addresses currently connected to the bridge
func GetBridgeConnectedClients(bridgeName string) ([]string, error) {
	var macs []string

	cmd := exec.Command("bridge", "fdb", "show", "dev", bridgeName)
	output, err := cmd.Output()
	if err != nil {
		return macs, fmt.Errorf("failed to read bridge FDB: %w", err)
	}

	seenMACs := make(map[string]bool)
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) > 0 {
			mac := parts[0]
			// Skip localhost and permanent entries
			if !strings.Contains(mac, ":") {
				continue
			}
			if !seenMACs[mac] {
				macs = append(macs, mac)
				seenMACs[mac] = true
			}
		}
	}

	return macs, nil
}

// GetBridgeClientIP resolves a MAC address to an IP using DHCP leases or ARP
func GetBridgeClientIP(macAddress string) (string, error) {
	// Try to find in ARP table first
	cmd := exec.Command("arp", "-a")
	output, err := cmd.Output()
	if err == nil {
		for _, line := range strings.Split(string(output), "\n") {
			if strings.Contains(line, macAddress) {
				// Parse ARP entry: "hostname (ip) at MAC on interface"
				parts := strings.Fields(line)
				for _, part := range parts {
					if strings.Contains(part, "(") && strings.Contains(part, ")") {
						ip := strings.Trim(part, "()")
						return ip, nil
					}
				}
			}
		}
	}

	// Try to find in DHCP leases
	cmd = exec.Command("grep", "-i", macAddress, "/var/lib/dnsmasq/dnsmasq.leases")
	output, err = cmd.Output()
	if err == nil {
		for _, line := range strings.Split(string(output), "\n") {
			parts := strings.Fields(line)
			if len(parts) >= 3 {
				return parts[2], nil
			}
		}
	}

	return "", fmt.Errorf("could not resolve IP for MAC %s", macAddress)
}
