package network

import (
	"fmt"
	"log"
	"os/exec"
	"strings"
)

// BridgeRulesManager handles ebtables and iptables rules for bridge enforcement
type BridgeRulesManager struct {
	BridgeName string
}

// NewBridgeRulesManager creates a new bridge rules manager
func NewBridgeRulesManager(bridgeName string) *BridgeRulesManager {
	return &BridgeRulesManager{
		BridgeName: bridgeName,
	}
}

// ApplyBridgeRules sets up ebtables and iptables rules for bridge traffic enforcement
func (brm *BridgeRulesManager) ApplyBridgeRules(blockingIP string) error {
	log.Printf("Applying bridge enforcement rules on interface %s", brm.BridgeName)

	// Apply ebtables rules for MAC-layer filtering
	if err := brm.applyEbtablesRules(); err != nil {
		log.Printf("Warning: Failed to apply ebtables rules: %v", err)
		// Don't fail on ebtables - it's not critical
	}

	// Apply iptables rules for IP-layer filtering and redirection
	if err := brm.applyIptablesRules(blockingIP); err != nil {
		log.Printf("Warning: Failed to apply iptables rules: %v", err)
		// Don't fail on iptables - continue with degraded functionality
	}

	return nil
}

// applyEbtablesRules sets up MAC-layer filtering on the bridge
func (brm *BridgeRulesManager) applyEbtablesRules() error {
	// Tag bridge traffic with a mark for identification
	// This allows us to identify that traffic originates from the bridge
	cmd := exec.Command("ebtables", "-A", "FORWARD", "-i", brm.BridgeName, "-j", "MARK", "--set-mark", "100")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to set ebtables mark: %w", err)
	}

	log.Println("ebtables rules applied: Bridge traffic marked for identification")
	return nil
}

// applyIptablesRules sets up IP-layer filtering and DNAT for blocking
func (brm *BridgeRulesManager) applyIptablesRules(blockingIP string) error {
	// Add FORWARD rule to allow bridge traffic (but tagged)
	cmd := exec.Command("iptables", "-A", "FORWARD", "-i", brm.BridgeName, "-m", "mark", "--mark", "100", "-j", "ACCEPT")
	if err := cmd.Run(); err != nil {
		log.Printf("Warning: Failed to add FORWARD accept rule: %v", err)
	}

	// Block QUIC (UDP 443) from bridge to force TCP
	cmd = exec.Command("iptables", "-A", "FORWARD", "-i", brm.BridgeName, "-p", "udp", "--dport", "443", "-j", "REJECT")
	if err := cmd.Run(); err != nil {
		log.Printf("Warning: Failed to block QUIC from bridge: %v", err)
	}

	// IPv6 equivalent
	cmd = exec.Command("ip6tables", "-A", "FORWARD", "-i", brm.BridgeName, "-p", "udp", "--dport", "443", "-j", "REJECT")
	if err := cmd.Run(); err != nil {
		log.Printf("Warning: Failed to block IPv6 QUIC from bridge: %v", err)
	}

	// Add DNAT rule to redirect bridge traffic to blocking server
	// Traffic destined for 127.5.5.5 (fake blocked IP) gets redirected to the real server
	localIP := brm.getLocalIP()
	if localIP != "" {
		cmd := exec.Command("iptables", "-t", "nat", "-A", "PREROUTING", "-i", brm.BridgeName,
			"-d", blockingIP, "-p", "tcp", "--dport", "443", "-j", "DNAT", "--to-destination", localIP+":443")
		if err := cmd.Run(); err != nil {
			log.Printf("Warning: Failed to add DNAT rule: %v", err)
		}

		// IPv6 equivalent if applicable
		cmd = exec.Command("ip6tables", "-t", "nat", "-A", "PREROUTING", "-i", brm.BridgeName,
			"-d", blockingIP, "-p", "tcp", "--dport", "443", "-j", "DNAT", "--to-destination", "["+localIP+"]:443")
		cmd.Run() // Silently fail if IPv6 not available
	}

	log.Println("iptables rules applied: Bridge traffic filtered and DNAT configured")
	return nil
}

// ClearBridgeRules removes all bridge-specific firewall rules
func (brm *BridgeRulesManager) ClearBridgeRules() error {
	log.Printf("Clearing bridge enforcement rules from interface %s", brm.BridgeName)

	// Clear ebtables
	cmd := exec.Command("ebtables", "-D", "FORWARD", "-i", brm.BridgeName, "-j", "MARK", "--set-mark", "100")
	cmd.Run() // Silently fail if rule doesn't exist

	// Clear iptables
	cmd = exec.Command("iptables", "-D", "FORWARD", "-i", brm.BridgeName, "-m", "mark", "--mark", "100", "-j", "ACCEPT")
	cmd.Run() // Silently fail

	cmd = exec.Command("iptables", "-D", "FORWARD", "-i", brm.BridgeName, "-p", "udp", "--dport", "443", "-j", "REJECT")
	cmd.Run() // Silently fail

	cmd = exec.Command("ip6tables", "-D", "FORWARD", "-i", brm.BridgeName, "-p", "udp", "--dport", "443", "-j", "REJECT")
	cmd.Run() // Silently fail

	log.Println("Bridge enforcement rules cleared")
	return nil
}

// getLocalIP gets the local IP address suitable for DNAT redirection
func (brm *BridgeRulesManager) getLocalIP() string {
	// Try to get bridge IP first
	cmd := exec.Command("ip", "addr", "show", brm.BridgeName)
	output, err := cmd.Output()
	if err == nil {
		for _, line := range strings.Split(string(output), "\n") {
			if strings.Contains(line, "inet ") && !strings.Contains(line, "inet6") {
				parts := strings.Fields(line)
				if len(parts) >= 2 {
					ip := strings.Split(parts[1], "/")[0]
					return ip
				}
			}
		}
	}

	// Fallback to localhost
	return "127.0.0.1"
}
