package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

const configPath = "/etc/swc/"

func main() {
	// Check if this is a teacher PC
	if classroom := detectTeacherClassroom(); classroom > 0 {
		showTeacherPanel(classroom)
		return
	}

	// If no classroom detected, show help
	fmt.Println("Senia Web Control - Teacher Panel Access")
	fmt.Println()
	fmt.Println("This command is for teachers to access the classroom control panel.")
	fmt.Println("It requires a teacher network connection (e.g., 192.168.X.250).")
	fmt.Println()
	fmt.Println("No classroom detected from your network connection.")
	fmt.Println()
	fmt.Println("For administrative commands, use: senia-webcontrol-admin")
	os.Exit(0)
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

// detectTeacherClassroom checks if this PC is a teacher PC (IP matching configured network prefix and octet)
// and returns the classroom number, or 0 if not a teacher PC
func detectTeacherClassroom() int {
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

// showTeacherPanel displays the teacher panel welcome message with redirect URL
func showTeacherPanel(classroom int) {
	serverURL := loadServerURL()

	fmt.Println("╔════════════════════════════════════════════════════════════╗")
	fmt.Println("║                                                            ║")
	fmt.Println("║                      Senia Web Control                     ║")
	fmt.Println("║                                                            ║")
	fmt.Println("╚════════════════════════════════════════════════════════════╝")
	fmt.Println()
	fmt.Printf("Classroom: %d\n", classroom)
	fmt.Println()
	fmt.Println("The web control panel has been moved to your browser.")
	fmt.Println()
	fmt.Printf("Access your panel at:\n")
	fmt.Printf("\n  %s/teacher?classroom=%d\n\n", serverURL, classroom)
	fmt.Println("You can manage content policies for your classroom from the web panel.")
	fmt.Println()
}

// loadServerURL reads the server URL from the configuration file
func loadServerURL() string {
	defaultURL := "http://127.0.0.1:8080"

	// Try to read from config file
	configFile := configPath + "runner.conf"
	file, err := os.Open(configFile)
	if err != nil {
		return defaultURL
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

		if key == "SERVER_URL" {
			return value
		}
	}

	return defaultURL
}
