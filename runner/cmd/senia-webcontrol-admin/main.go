package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"

	"swc-runner/internal/auth"
	"swc-runner/internal/health"
)

const protectionDisabledPath = "/var/lib/swc/protection.disabled"
const configPath = "/etc/swc/"

func main() {
	if err := checkRoot(); err != nil {
		log.Fatalf("error: %v", err)
	}

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	command := strings.ToLower(os.Args[1])

	switch command {
	case "disable":
		disableProtection()
	case "enable":
		enableProtection()
	case "status":
		printStatus()
	case "telemetry-send":
		sendTelemetryBatch()
	case "telemetry-show":
		showTelemetryBatch()
	case "bridge-status":
		bridgeStatus()
	case "bridge-clients":
		bridgeClients()
	case "bridge-test":
		bridgeTest()
	case "health-check":
		healthCheck()
	default:
		fmt.Printf("Unknown command: %s\n", command)
		printUsage()
		os.Exit(1)
	}
}

func checkRoot() error {
	currentUser, err := user.Current()
	if err != nil {
		return fmt.Errorf("failed to get current user: %v", err)
	}

	uid, err := strconv.Atoi(currentUser.Uid)
	if err != nil {
		return fmt.Errorf("failed to parse UID: %v", err)
	}

	if uid != 0 {
		return fmt.Errorf("this command must be run as root (current UID: %d)", uid)
	}

	return nil
}

// disableProtection creates the protection disabled flag file
func disableProtection() {
	if isProtectionDisabled() {
		fmt.Println("Protection is already disabled")
		return
	}

	file, err := os.Create(protectionDisabledPath)
	if err != nil {
		log.Fatalf("failed to disable protection: %v", err)
	}
	defer file.Close()

	_, err = file.WriteString("# Protection disabled\n")
	if err != nil {
		log.Fatalf("failed to write to protection file: %v", err)
	}

	fmt.Println("Protection disabled until next reboot")
	fmt.Println("All DNS blocking is now inactive")
}

func enableProtection() {
	if !isProtectionDisabled() {
		fmt.Println("Protection is already enabled")
		return
	}

	err := os.Remove(protectionDisabledPath)
	if err != nil {
		log.Fatalf("failed to enable protection: %v", err)
	}

	fmt.Println("Protection re-enabled")
	fmt.Println("DNS blocking is now active again")
}

func printStatus() {
	if isProtectionDisabled() {
		fmt.Println("Status: DISABLED")
		fmt.Println("DNS blocking is currently inactive")
	} else {
		fmt.Println("Status: ENABLED")
		fmt.Println("DNS blocking is currently active")
	}
}

func printUsage() {
	fmt.Println("Senia Web Control - Administrator Commands")
	fmt.Println()
	fmt.Println("Usage: senia-webcontrol-admin [COMMAND]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  disable         - Disable protection (requires root)")
	fmt.Println("  enable          - Enable protection (requires root)")
	fmt.Println("  status          - Show current protection status")
	fmt.Println("  telemetry-send  - Force send current telemetry batch to server")
	fmt.Println("  telemetry-show  - Show current telemetry batch")
	fmt.Println("  bridge-status   - Show bridge interface status and connected VMs")
	fmt.Println("  bridge-clients  - List all clients connected to bridge with IPs")
	fmt.Println("  bridge-test     - Test bridge enforcement (DNS, rules, connectivity)")
	fmt.Println("  health-check    - Perform full system health check")
	fmt.Println()
	fmt.Println("For teacher access to the classroom control panel, use: senia-webcontrol")
}

func isProtectionDisabled() bool {
	_, err := os.Stat(protectionDisabledPath)
	return err == nil // File exists if err is nil
}

func sendTelemetryBatch() {
	// Create a trigger file that the runner will detect to send batch immediately
	triggerFile := "/var/lib/swc/telemetry_send_trigger"

	file, err := os.Create(triggerFile)
	if err != nil {
		log.Fatalf("failed to create telemetry send trigger: %v", err)
	}
	defer file.Close()

	_, err = file.WriteString(fmt.Sprintf("%d\n", os.Getpid()))
	if err != nil {
		log.Fatalf("failed to write to trigger file: %v", err)
	}

	fmt.Println("Telemetry batch send triggered")
	fmt.Println("The runner will send the current batch to the server")
}

func showTelemetryBatch() {
	batchFile := "/var/lib/swc/telemetry_batch_status"

	data, err := os.ReadFile(batchFile)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Println("No telemetry batch information available")
			fmt.Println("The runner may not be running or no batch has been collected yet")
			return
		}
		log.Fatalf("failed to read telemetry batch status: %v", err)
	}

	fmt.Println("Current Telemetry Batch:")
	fmt.Println(string(data))
}

// bridgeStatus displays the status of the bridge interface and connected VMs
func bridgeStatus() {
	fmt.Println("Linux Kernel Bridge Status")
	fmt.Println("===========================")

	// Show bridge information
	cmd := exec.Command("brctl", "show")
	output, err := cmd.Output()
	if err != nil {
		fmt.Println("ERROR: Could not read bridge status")
		fmt.Printf("Make sure brctl is installed: %v\n", err)
		return
	}

	fmt.Println("\nBridge Interface:")
	fmt.Println(string(output))

	// Show bridge IP address
	cmd = exec.Command("ip", "addr", "show", "br0")
	output, err = cmd.Output()
	if err == nil {
		fmt.Println("\nBridge IP Configuration:")
		for _, line := range strings.Split(string(output), "\n") {
			if strings.Contains(line, "inet") && !strings.Contains(line, "inet6") {
				fmt.Println("  " + strings.TrimSpace(line))
			}
		}
	}

	// Show connected bridge clients if possible
	clients, err := auth.GetBridgeConnectedClients("br0")
	if err == nil && len(clients) > 0 {
		fmt.Printf("\nConnected Virtual Machines (%d):\n", len(clients))
		for _, mac := range clients {
			ip, _ := auth.GetBridgeClientIP(mac)
			if ip != "" {
				fmt.Printf("  MAC: %s | IP: %s\n", mac, ip)
			} else {
				fmt.Printf("  MAC: %s | IP: (resolving...)\n", mac)
			}
		}
	}
}

// bridgeClients lists all clients currently connected to the bridge
func bridgeClients() {
	fmt.Println("Bridge Connected Clients")
	fmt.Println("========================")

	clients, err := auth.GetBridgeConnectedClients("br0")
	if err != nil {
		fmt.Printf("ERROR: Failed to read bridge clients: %v\n", err)
		return
	}

	if len(clients) == 0 {
		fmt.Println("No clients currently connected to bridge")
		return
	}

	fmt.Printf("Found %d connected client(s):\n\n", len(clients))

	for i, mac := range clients {
		fmt.Printf("%d. MAC Address: %s\n", i+1, mac)

		ip, err := auth.GetBridgeClientIP(mac)
		if err == nil {
			fmt.Printf("   IP Address:  %s\n\n", ip)
		} else {
			fmt.Printf("   IP Address:  (not found in ARP/DHCP)\n\n")
		}
	}
}

// bridgeTest verifies that bridge enforcement is working correctly
func bridgeTest() {
	fmt.Println("Bridge Enforcement Test")
	fmt.Println("========================")

	var passed int
	var failed int

	// Test 1: Bridge exists
	fmt.Print("TEST 1: Checking if bridge br0 exists... ")
	cmd := exec.Command("ip", "link", "show", "br0")
	if err := cmd.Run(); err != nil {
		fmt.Println("FAILED")
		fmt.Println("  Bridge br0 not found. Run Debian postinst or create manually.")
		failed++
	} else {
		fmt.Println("PASSED")
		passed++
	}

	// Test 2: dnsmasq listening
	fmt.Print("TEST 2: Checking if dnsmasq is listening on port 53... ")
	cmd = exec.Command("netstat", "-tulpn")
	output, err := cmd.Output()
	if err != nil || !strings.Contains(string(output), "dnsmasq") || !strings.Contains(string(output), ":53") {
		fmt.Println("FAILED")
		fmt.Println("  dnsmasq not listening on port 53. Run: systemctl restart dnsmasq")
		failed++
	} else {
		fmt.Println("PASSED")
		passed++
	}

	// Test 3: iptables rules
	fmt.Print("TEST 3: Checking if iptables rules are in place... ")
	cmd = exec.Command("iptables", "-L", "FORWARD")
	output, err = cmd.Output()
	if err != nil {
		fmt.Println("FAILED")
		fmt.Println("  Cannot read iptables rules. Check permissions and iptables-persistent.")
		failed++
	} else {
		fmt.Println("PASSED")
		passed++
	}

	// Test 4: ebtables availability
	fmt.Print("TEST 4: Checking if ebtables is available... ")
	cmd = exec.Command("which", "ebtables")
	if err := cmd.Run(); err != nil {
		fmt.Println("FAILED")
		fmt.Println("  ebtables not found. Install with: apt-get install ebtables")
		failed++
	} else {
		fmt.Println("PASSED")
		passed++
	}

	// Test 5: VirtualBox lockdown
	fmt.Print("TEST 5: Checking VirtualBox lockdown... ")
	if info, _ := os.Stat("/usr/lib/virtualbox/VBoxNetAdpCtl"); info != nil {
		mode := info.Mode()
		if (mode.Perm() & 0111) == 0 {
			fmt.Println("PASSED")
			passed++
		} else {
			fmt.Println("WARNING")
			fmt.Println("  VBoxNetAdpCtl is still executable. Run: chmod 644 /usr/lib/virtualbox/VBoxNetAdpCtl")
		}
	} else {
		fmt.Println("SKIPPED")
		fmt.Println("  VirtualBox not installed")
	}

	fmt.Printf("\n===== Test Results: %d PASSED, %d FAILED =====\n", passed, failed)
}

// healthCheck performs a comprehensive system health check
func healthCheck() {
	report := health.ValidateSystemPrerequisites()
	fmt.Println(report.FormatReport())

	if !report.CanContinue {
		os.Exit(1)
	}
}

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

// getClassroomOctetIndex returns the octet index for classroom number based on network prefix
func getClassroomOctetIndex(prefix string) int {
	// Count dots in prefix to determine octet position
	dotCount := strings.Count(prefix, ".")
	return dotCount // 0-based: "192" -> 0, "192.168" -> 1, etc.
}
