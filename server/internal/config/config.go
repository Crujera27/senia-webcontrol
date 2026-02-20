package config

import (
	"os"
	"strconv"
)

type Config struct {
	// Server
	Port        int
	Environment string
	LogLevel    string

	// Database
	DBHost     string
	DBPort     int
	DBUser     string
	DBPassword string
	DBName     string

	// Email
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	AlertEmail   string

	// Notifications
	NotificationTimezone string
	NotificationTime     string

	// Rate Limiting
	RunnerRateLimit   int
	RunnerBatchSizeKB int64

	// Security
	TokenSecret string

	// SSL Configuration
	SSLCertPath   string
	SSLKeyPath    string
	SSLCAcertPath string

	// Known Hosts (to avoid analyzing for noise reduction)
	KnownHostsURL string
}

func LoadConfig() *Config {
	return &Config{
		Port:                 getEnvInt("SERVER_PORT", 8080),
		Environment:          getEnvString("ENVIRONMENT", "development"),
		LogLevel:             getEnvString("LOG_LEVEL", "info"),
		DBHost:               getEnvString("DB_HOST", "localhost"),
		DBPort:               getEnvInt("DB_PORT", 3306),
		DBUser:               getEnvString("DB_USER", "root"),
		DBPassword:           getEnvString("DB_PASSWORD", ""),
		DBName:               getEnvString("DB_NAME", "swc"),
		SMTPHost:             getEnvString("SMTP_HOST", "localhost"),
		SMTPPort:             getEnvInt("SMTP_PORT", 587),
		SMTPUser:             getEnvString("SMTP_USER", ""),
		SMTPPassword:         getEnvString("SMTP_PASSWORD", ""),
		AlertEmail:           getEnvString("ALERT_EMAIL", "tic@ieslasenia.org"),
		NotificationTimezone: getEnvString("NOTIFICATION_TIMEZONE", "UTC"),
		NotificationTime:     getEnvString("NOTIFICATION_TIME", "08:00"),
		RunnerRateLimit:      getEnvInt("RUNNER_RATE_LIMIT", 1000),
		RunnerBatchSizeKB:    int64(getEnvInt("RUNNER_BATCH_SIZE_KB", 1048576)),
		TokenSecret:          getEnvString("TOKEN_SECRET", "dev-secret-change-in-prod"),
		SSLCertPath:          getEnvString("SSL_CERT_PATH", "/etc/senia/swc-root-ca.crt"),
		SSLKeyPath:           getEnvString("SSL_KEY_PATH", "/etc/senia/swc-root-ca.key"),
		SSLCAcertPath:        getEnvString("SSL_CA_CERT_PATH", "/etc/senia/swc-root-ca.crt"),
		KnownHostsURL:        getEnvString("KNOWN_HOSTS_URL", "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts"),
	}
}

func getEnvString(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if intVal, err := strconv.Atoi(val); err == nil {
			return intVal
		}
	}
	return defaultVal
}
