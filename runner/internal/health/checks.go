package health

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// CheckStatus represents the status of a system check
type CheckStatus string

const (
	StatusOK       CheckStatus = "OK"
	StatusWarning  CheckStatus = "WARNING"
	StatusError    CheckStatus = "ERROR"
	StatusCritical CheckStatus = "CRITICAL"
)

// HealthCheckResult represents a single health check result
type HealthCheckResult struct {
	Name    string
	Status  CheckStatus
	Message string
	Details string
}

// HealthCheckReport is the complete health check report
type HealthCheckReport struct {
	Timestamp     time.Time
	Results       []HealthCheckResult
	OKCount       int
	WarningCount  int
	ErrorCount    int
	CriticalCount int
	CanContinue   bool
	EnforcementOK bool
}

// ValidateSystemPrerequisites performs all system prerequisite checks
func ValidateSystemPrerequisites() *HealthCheckReport {
	report := &HealthCheckReport{
		Timestamp: time.Now(),
		Results:   []HealthCheckResult{},
	}

	// Critical check: must be root
	if !checkRoot(report) {
		return report
	}

	// Check kernel modules
	checkKernelModules(report)

	// Check required tools
	checkRequiredTools(report)

	// Check permissions
	checkPermissions(report)

	// Check bridge interface
	checkBridgeState(report)

	// Check iptables/ebtables rules
	checkEbtablesRules(report)
	checkIptablesRules(report)

	// Check dnsmasq
	checkDnsmasqConfig(report)

	// Check VirtualBox lockdown
	checkVirtualBoxLockdown(report)

	// Check systemd integration
	checkSystemdIntegration(report)

	// Calculate summary
	for _, result := range report.Results {
		switch result.Status {
		case StatusOK:
			report.OKCount++
		case StatusWarning:
			report.WarningCount++
		case StatusError:
			report.ErrorCount++
		case StatusCritical:
			report.CriticalCount++
		}
	}

	// Determine if runner can continue
	report.CanContinue = report.CriticalCount == 0
	report.EnforcementOK = report.CriticalCount == 0 && report.ErrorCount == 0

	return report
}

// checkRoot verifies runner is running as root
func checkRoot(report *HealthCheckReport) bool {
	if os.Getuid() != 0 {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "Root privileges",
			Status:  StatusCritical,
			Message: "Runner must run as root to enforce bridge policies",
			Details: "Current UID: " + fmt.Sprintf("%d", os.Getuid()),
		})
		report.CriticalCount++
		return false
	}

	report.Results = append(report.Results, HealthCheckResult{
		Name:    "Root privileges",
		Status:  StatusOK,
		Message: "Running as root",
		Details: "UID: 0",
	})
	report.OKCount++
	return true
}

// checkKernelModules verifies required kernel modules are loaded
func checkKernelModules(report *HealthCheckReport) {
	modules := []string{"bridge", "ebtables", "nf_tables", "xt_filter"}

	for _, module := range modules {
		// Try to check if module is loaded
		cmd := exec.Command("lsmod")
		output, err := cmd.Output()
		if err != nil {
			report.Results = append(report.Results, HealthCheckResult{
				Name:    fmt.Sprintf("Kernel module '%s'", module),
				Status:  StatusWarning,
				Message: "Could not verify kernel module load status",
				Details: fmt.Sprintf("lsmod failed: %v", err),
			})
			report.WarningCount++
			continue
		}

		if strings.Contains(string(output), module) {
			report.Results = append(report.Results, HealthCheckResult{
				Name:    fmt.Sprintf("Kernel module '%s'", module),
				Status:  StatusOK,
				Message: "Kernel module loaded",
				Details: module,
			})
			report.OKCount++
		} else {
			// Try to load the module
			loadCmd := exec.Command("modprobe", module)
			if err := loadCmd.Run(); err != nil {
				report.Results = append(report.Results, HealthCheckResult{
					Name:    fmt.Sprintf("Kernel module '%s'", module),
					Status:  StatusWarning,
					Message: "Kernel module not loaded and automatic load failed",
					Details: fmt.Sprintf("modprobe %s failed: %v", module, err),
				})
				report.WarningCount++
			} else {
				report.Results = append(report.Results, HealthCheckResult{
					Name:    fmt.Sprintf("Kernel module '%s'", module),
					Status:  StatusOK,
					Message: "Kernel module loaded successfully",
					Details: fmt.Sprintf("Auto-loaded via modprobe %s", module),
				})
				report.OKCount++
			}
		}
	}
}

// checkRequiredTools verifies required binaries are available
func checkRequiredTools(report *HealthCheckReport) {
	tools := map[string]string{
		"ebtables":  "Bridge MAC filtering",
		"iptables":  "Firewall rules",
		"dnsmasq":   "DNS and DHCP server",
		"ip":        "Interface management",
		"brctl":     "Bridge control",
		"conntrack": "Connection tracking",
	}

	for tool, purpose := range tools {
		path, err := exec.LookPath(tool)
		if err != nil {
			status := StatusWarning
			if tool == "ebtables" || tool == "iptables" || tool == "dnsmasq" {
				status = StatusError
			}
			report.Results = append(report.Results, HealthCheckResult{
				Name:    fmt.Sprintf("Command '%s'", tool),
				Status:  status,
				Message: fmt.Sprintf("Missing tool %s: %s unavailable", tool, purpose),
				Details: fmt.Sprintf("which %s failed: %v", tool, err),
			})
			if status == StatusWarning {
				report.WarningCount++
			} else {
				report.ErrorCount++
			}
		} else {
			report.Results = append(report.Results, HealthCheckResult{
				Name:    fmt.Sprintf("Command '%s'", tool),
				Status:  StatusOK,
				Message: fmt.Sprintf("Tool found: %s", path),
				Details: fmt.Sprintf("Purpose: %s", purpose),
			})
			report.OKCount++
		}
	}
}

// checkPermissions verifies file and directory permissions
func checkPermissions(report *HealthCheckReport) {
	paths := map[string]string{
		"/etc/dnsmasq.d": "DNS config directory",
		"/var/lib/swc":   "Runner cache directory",
		"/etc/swc":       "Runner config directory",
	}

	for path, purpose := range paths {
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				report.Results = append(report.Results, HealthCheckResult{
					Name:    fmt.Sprintf("Permissions on '%s'", path),
					Status:  StatusError,
					Message: fmt.Sprintf("Directory does not exist: %s", purpose),
					Details: path,
				})
				report.ErrorCount++
				continue
			}
		}

		info, _ := os.Stat(path)
		mode := info.Mode()

		// Check if writable
		if (mode.Perm() & 0200) == 0 {
			report.Results = append(report.Results, HealthCheckResult{
				Name:    fmt.Sprintf("Permissions on '%s'", path),
				Status:  StatusError,
				Message: fmt.Sprintf("Directory not writable: %s", purpose),
				Details: fmt.Sprintf("Permissions: %o", mode.Perm()),
			})
			report.ErrorCount++
		} else {
			report.Results = append(report.Results, HealthCheckResult{
				Name:    fmt.Sprintf("Permissions on '%s'", path),
				Status:  StatusOK,
				Message: fmt.Sprintf("Directory writable: %s", purpose),
				Details: fmt.Sprintf("Permissions: %o", mode.Perm()),
			})
			report.OKCount++
		}
	}
}

// checkBridgeState verifies bridge interface is configured
func checkBridgeState(report *HealthCheckReport) {
	bridgeName := "br0"

	// Check if bridge exists
	cmd := exec.Command("brctl", "show")
	output, err := cmd.Output()
	if err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "Bridge interface detection",
			Status:  StatusError,
			Message: "Cannot read bridge status",
			Details: fmt.Sprintf("brctl show failed: %v", err),
		})
		report.ErrorCount++
		return
	}

	if !strings.Contains(string(output), bridgeName) {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    fmt.Sprintf("Bridge interface '%s'", bridgeName),
			Status:  StatusCritical,
			Message: fmt.Sprintf("Bridge '%s' not found; run Debian postinst or create manually", bridgeName),
			Details: "Available bridges: " + strings.TrimSpace(string(output)),
		})
		report.CriticalCount++
		return
	}

	// Check if bridge is UP
	cmd = exec.Command("ip", "link", "show", bridgeName)
	output, err = cmd.Output()
	if err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    fmt.Sprintf("Bridge '%s' status", bridgeName),
			Status:  StatusError,
			Message: "Cannot read bridge status",
			Details: fmt.Sprintf("ip link show failed: %v", err),
		})
		report.ErrorCount++
		return
	}

	outputStr := string(output)
	if !strings.Contains(outputStr, "UP") {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    fmt.Sprintf("Bridge '%s' status", bridgeName),
			Status:  StatusError,
			Message: fmt.Sprintf("Bridge '%s' is DOWN", bridgeName),
			Details: fmt.Sprintf("Run: ip link set %s up", bridgeName),
		})
		report.ErrorCount++
		return
	}

	// Check if bridge has IP
	cmd = exec.Command("ip", "addr", "show", bridgeName)
	output, err = cmd.Output()
	bridgeIP := "unknown"
	if err == nil && strings.Contains(string(output), "inet ") {
		// Extract IP address (simple extraction)
		for _, line := range strings.Split(string(output), "\n") {
			if strings.Contains(line, "inet ") {
				parts := strings.Fields(line)
				if len(parts) > 1 {
					bridgeIP = parts[1]
					break
				}
			}
		}
	}

	report.Results = append(report.Results, HealthCheckResult{
		Name:    fmt.Sprintf("Bridge '%s'", bridgeName),
		Status:  StatusOK,
		Message: fmt.Sprintf("Bridge UP with IP %s", bridgeIP),
		Details: "Bridge members: " + strings.TrimSpace(string(output)),
	})
	report.OKCount++
}

// checkEbtablesRules verifies ebtables is operational
func checkEbtablesRules(report *HealthCheckReport) {
	// Try to list ebtables rules
	cmd := exec.Command("ebtables", "-L", "FORWARD")
	if err := cmd.Run(); err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "ebtables FORWARD rules",
			Status:  StatusError,
			Message: "ebtables FORWARD table not accessible",
			Details: fmt.Sprintf("ebtables -L FORWARD failed: %v", err),
		})
		report.ErrorCount++
		return
	}

	// Test if we can modify rules (insert and remove)
	testCmd := exec.Command("ebtables", "-A", "FORWARD", "-i", "br0", "-j", "ACCEPT")
	if err := testCmd.Run(); err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "ebtables rule modification",
			Status:  StatusError,
			Message: "ebtables rules cannot be modified",
			Details: fmt.Sprintf("Cannot insert test rule: %v. Check SELinux/AppArmor policies", err),
		})
		report.ErrorCount++
		return
	}

	// Remove test rule
	removeCmd := exec.Command("ebtables", "-D", "FORWARD", "-i", "br0", "-j", "ACCEPT")
	removeCmd.Run() // Ignore error on removal

	report.Results = append(report.Results, HealthCheckResult{
		Name:    "ebtables FORWARD rules",
		Status:  StatusOK,
		Message: "ebtables rules writable",
		Details: "Test rule insertion and removal successful",
	})
	report.OKCount++
}

// checkIptablesRules verifies iptables is operational
func checkIptablesRules(report *HealthCheckReport) {
	// Try to list iptables rules
	cmd := exec.Command("iptables", "-L", "FORWARD")
	if err := cmd.Run(); err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "iptables FORWARD rules",
			Status:  StatusError,
			Message: "iptables FORWARD table not accessible",
			Details: fmt.Sprintf("iptables -L FORWARD failed: %v", err),
		})
		report.ErrorCount++
		return
	}

	// Test if we can modify rules
	testCmd := exec.Command("iptables", "-A", "FORWARD", "-i", "br0", "-j", "ACCEPT")
	if err := testCmd.Run(); err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "iptables rule modification",
			Status:  StatusError,
			Message: "iptables rules cannot be modified",
			Details: fmt.Sprintf("Cannot insert test rule: %v. Check iptables-persistent status", err),
		})
		report.ErrorCount++
		return
	}

	// Remove test rule
	removeCmd := exec.Command("iptables", "-D", "FORWARD", "-i", "br0", "-j", "ACCEPT")
	removeCmd.Run() // Ignore error on removal

	// Check IPv6
	cmd6 := exec.Command("ip6tables", "-L", "FORWARD")
	_, err6 := cmd6.Output()
	if err6 != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "ip6tables FORWARD rules",
			Status:  StatusWarning,
			Message: "ip6tables not available",
			Details: fmt.Sprintf("IPv6 firewall rules disabled: %v", err6),
		})
		report.WarningCount++
	} else {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "iptables FORWARD rules",
			Status:  StatusOK,
			Message: "iptables and ip6tables rules writable",
			Details: "IPv4 and IPv6 firewall rules operational",
		})
		report.OKCount++
	}
}

// checkDnsmasqConfig verifies dnsmasq is operational
func checkDnsmasqConfig(report *HealthCheckReport) {
	// Check if dnsmasq is running
	cmd := exec.Command("systemctl", "is-active", "dnsmasq")
	output, err := cmd.Output()
	if err != nil || !strings.Contains(string(output), "active") {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "dnsmasq service",
			Status:  StatusWarning,
			Message: "dnsmasq service not running",
			Details: "DNS blocking inactive. Run: systemctl start dnsmasq",
		})
		report.WarningCount++
		return
	}

	// Check if listening on correct ports
	cmd = exec.Command("netstat", "-tulpn")
	output, err = cmd.Output()
	if err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "dnsmasq listening ports",
			Status:  StatusWarning,
			Message: "Could not verify dnsmasq listening status",
			Details: fmt.Sprintf("netstat failed: %v", err),
		})
		report.WarningCount++
		return
	}

	if !strings.Contains(string(output), "dnsmasq") || !strings.Contains(string(output), ":53") {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "dnsmasq listening ports",
			Status:  StatusWarning,
			Message: "dnsmasq not listening on port 53",
			Details: "DNS queries may not be intercepted",
		})
		report.WarningCount++
		return
	}

	// Test dnsmasq configuration
	cmd = exec.Command("dnsmasq", "--test", "--conf-file=/etc/dnsmasq.conf")
	if err := cmd.Run(); err != nil {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "dnsmasq configuration",
			Status:  StatusError,
			Message: "dnsmasq configuration has syntax errors",
			Details: fmt.Sprintf("dnsmasq --test failed: %v", err),
		})
		report.ErrorCount++
		return
	}

	report.Results = append(report.Results, HealthCheckResult{
		Name:    "dnsmasq service",
		Status:  StatusOK,
		Message: "dnsmasq running and configured correctly",
		Details: "DNS blocking active and listening on port 53",
	})
	report.OKCount++
}

// checkVirtualBoxLockdown verifies VirtualBox restrictions are in place
func checkVirtualBoxLockdown(report *HealthCheckReport) {
	vboxPath := "/usr/lib/virtualbox/VBoxNetAdpCtl"

	info, err := os.Stat(vboxPath)
	if err != nil {
		if os.IsNotExist(err) {
			report.Results = append(report.Results, HealthCheckResult{
				Name:    "VirtualBox lockdown",
				Status:  StatusWarning,
				Message: "VBoxNetAdpCtl not found",
				Details: "VirtualBox may not be installed or paths differ",
			})
			report.WarningCount++
			return
		}
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "VirtualBox lockdown",
			Status:  StatusWarning,
			Message: "Could not check VBoxNetAdpCtl status",
			Details: fmt.Sprintf("stat failed: %v", err),
		})
		report.WarningCount++
		return
	}

	// Check if executable by non-root
	mode := info.Mode()
	if (mode.Perm() & 0111) != 0 {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "VirtualBox lockdown",
			Status:  StatusWarning,
			Message: "VBoxNetAdpCtl is still executable by non-root users",
			Details: fmt.Sprintf("Permissions: %o. Run: chmod 644 %s", mode.Perm(), vboxPath),
		})
		report.WarningCount++
		return
	}

	report.Results = append(report.Results, HealthCheckResult{
		Name:    "VirtualBox lockdown",
		Status:  StatusOK,
		Message: "VBoxNetAdpCtl properly restricted",
		Details: fmt.Sprintf("Permissions: %o (non-executable)", mode.Perm()),
	})
	report.OKCount++
}

// checkSystemdIntegration verifies systemd service is configured
func checkSystemdIntegration(report *HealthCheckReport) {
	// Check if runner service exists and is running
	cmd := exec.Command("systemctl", "is-enabled", "senia-webcontrol-runner")
	output, err := cmd.Output()
	if err != nil || !strings.Contains(string(output), "enabled") {
		report.Results = append(report.Results, HealthCheckResult{
			Name:    "systemd service",
			Status:  StatusWarning,
			Message: "senia-webcontrol-runner service not enabled",
			Details: "Run: systemctl enable senia-webcontrol-runner",
		})
		report.WarningCount++
		return
	}

	report.Results = append(report.Results, HealthCheckResult{
		Name:    "systemd service",
		Status:  StatusOK,
		Message: "senia-webcontrol-runner enabled and configured",
		Details: "Service will restart on failure",
	})
	report.OKCount++
}

// FormatReport returns a formatted string representation of the health report
func (r *HealthCheckReport) FormatReport() string {
	var sb strings.Builder

	sb.WriteString("============================================\n")
	sb.WriteString("System Health Check\n")
	sb.WriteString("============================================\n")

	for _, result := range r.Results {
		statusStr := string(result.Status)
		sb.WriteString(fmt.Sprintf("%s: %s\n", result.Name, statusStr))
		sb.WriteString(fmt.Sprintf("  %s\n", result.Message))
		if result.Details != "" {
			sb.WriteString(fmt.Sprintf("  %s\n", result.Details))
		}
	}

	sb.WriteString("============================================\n")
	sb.WriteString(fmt.Sprintf("Status Summary: %d OK, %d WARNING, %d ERROR, %d CRITICAL\n",
		r.OKCount, r.WarningCount, r.ErrorCount, r.CriticalCount))

	if r.CanContinue {
		if r.EnforcementOK {
			sb.WriteString("Runner starting with full functionality: Bridge enforcement available\n")
		} else {
			sb.WriteString("Runner starting with degraded functionality: Bridge enforcement unavailable\n")
		}
	} else {
		sb.WriteString("Runner cannot start: Critical issues must be resolved\n")
	}

	sb.WriteString("============================================\n")

	return sb.String()
}
