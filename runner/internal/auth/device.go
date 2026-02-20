package auth

import (
	"crypto/md5"
	"fmt"
	"net"
	"os"
	"strings"
)

// DeviceIdentifier genera un ID único para el runner basado en hardware
type DeviceIdentifier struct {
	hostname string
	mac      string
	ip       string
}

// NewDeviceIdentifier crea un identificador de dispositivo
func NewDeviceIdentifier() (*DeviceIdentifier, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return nil, fmt.Errorf("failed to get hostname: %w", err)
	}

	mac, err := getMACAddress()
	if err != nil {
		// Fallback if MAC not available
		mac = "unknown"
	}

	ip, err := getLocalIP()
	if err != nil {
		ip = "127.0.0.1"
	}

	return &DeviceIdentifier{
		hostname: hostname,
		mac:      mac,
		ip:       ip,
	}, nil
}

// GenerateHash crea un hash único para identificar el runner
func (d *DeviceIdentifier) GenerateHash() string {
	combined := fmt.Sprintf("%s:%s:%s", d.hostname, d.mac, d.ip)
	hash := md5.Sum([]byte(combined))
	return fmt.Sprintf("%x", hash)
}

// GenerateToken crea un token de autenticación (en producción usar JWT)
func GenerateToken(deviceHash string, secret string) string {
	data := fmt.Sprintf("%s:%s", deviceHash, secret)
	hash := md5.Sum([]byte(data))
	return fmt.Sprintf("%x", hash)
}

func getMACAddress() (string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}

	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp != 0 && iface.HardwareAddr != nil {
			// Skip loopback
			if strings.Contains(iface.Name, "lo") {
				continue
			}
			return iface.HardwareAddr.String(), nil
		}
	}
	return "", fmt.Errorf("no MAC address found")
}

func getLocalIP() (string, error) {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "", err
	}
	defer conn.Close()

	localAddr := conn.LocalAddr().(*net.UDPAddr)
	return localAddr.IP.String(), nil
}
