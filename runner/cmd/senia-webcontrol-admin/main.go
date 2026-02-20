package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"os/user"
	"strconv"
	"strings"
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

// getClassroomOctetIndex returns the octet index for classroom number based on network prefix
func getClassroomOctetIndex(prefix string) int {
	// Count dots in prefix to determine octet position
	dotCount := strings.Count(prefix, ".")
	return dotCount // 0-based: "192" -> 0, "192.168" -> 1, etc.
}
