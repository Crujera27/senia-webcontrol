package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"embed"
	"encoding/pem"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"swc/internal/config"
	"swc/internal/database"
	"swc/internal/handlers"
	"swc/internal/models"
	"sync"

	"github.com/ollama/ollama/api"
)

//go:embed blocked/*
var blockedFS embed.FS

var blockPageTemplate *template.Template

var caCert *x509.Certificate
var caKey *rsa.PrivateKey

// Device info store (IP -> device info)
var deviceInfoMutex sync.RWMutex
var deviceInfo = make(map[string]map[string]string)

// Certificate cache for domains
var certCacheMutex sync.RWMutex
var certCache = make(map[string]*tls.Certificate)

func storeDeviceInfo(ip string, hostname, users string) {
	deviceInfoMutex.Lock()
	defer deviceInfoMutex.Unlock()
	deviceInfo[ip] = map[string]string{
		"hostname": hostname,
		"users":    users,
	}
}

func getDeviceInfo(ip string) (hostname, users string) {
	deviceInfoMutex.RLock()
	defer deviceInfoMutex.RUnlock()
	if info, ok := deviceInfo[ip]; ok {
		return info["hostname"], info["users"]
	}
	return "", ""
}

func generateBlockID() string {
	timestamp := fmt.Sprintf("%d", time.Now().UnixNano())
	randomPart := make([]byte, 12)
	if _, err := rand.Read(randomPart); err == nil {
		return timestamp + "-" + fmt.Sprintf("%x", randomPart)
	}
	return timestamp
}

// getTeacherNetworkPrefix reads from environment variable TEACHER_NETWORK_PREFIX, defaults to "192.168"
func getTeacherNetworkPrefix() string {
	if env := os.Getenv("TEACHER_NETWORK_PREFIX"); env != "" {
		return env
	}
	return "192.168"
}

// getTeacherIPOctet reads from environment variable TEACHER_IP_OCTET, defaults to 80
func getTeacherIPOctet() int {
	if env := os.Getenv("TEACHER_IP_OCTET"); env != "" {
		if octet, err := strconv.Atoi(env); err == nil {
			return octet
		}
	}
	return 80
}

// getClassroomOctetIndex calculates which octet contains the classroom number
// based on the network prefix (e.g., "192.168" has 2 octets, so classroom is in octet index 2)
func getClassroomOctetIndex(networkPrefix string) int {
	octets := strings.Split(networkPrefix, ".")
	return len(octets)
}

// extractClassroomFromIP extracts classroom number from IP address using configured network prefix
func extractClassroomFromIP(clientIP string) int {
	teacherNetworkPrefix := getTeacherNetworkPrefix()
	parts := strings.Split(clientIP, ".")
	classroomIndex := getClassroomOctetIndex(teacherNetworkPrefix)

	if len(parts) > classroomIndex {
		if classroom, err := strconv.Atoi(parts[classroomIndex]); err == nil {
			return classroom
		}
	}
	return 0
}

func blockedPageHandler(db database.Repository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		domain := r.Host
		if strings.Contains(domain, ":") {
			domain = strings.Split(domain, ":")[0]
		}

		clientIP := r.RemoteAddr
		if strings.Contains(clientIP, ":") {
			clientIP = strings.Split(clientIP, ":")[0]
		}

		hostname, users := getDeviceInfo(clientIP)

		blockID := generateBlockID()

		category := "blocked"
		matchedPattern := domain
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		hostInfo, _ := db.GetHostname(ctx, domain)
		cancel()
		if hostInfo != nil && hostInfo.Category != "" {
			category = hostInfo.Category
			matchedPattern = hostInfo.MatchedPattern
		}

		log.Printf("block incident: id=%s, domain=%s, category=%s, matched_pattern=%s, client_ip=%s, hostname=%s, users=%s", blockID, domain, category, matchedPattern, clientIP, hostname, users)

		activeUsersStr := users
		classroom := extractClassroomFromIP(clientIP)

		insertCtx, insertCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer insertCancel()
		incident := &models.BlockIncident{
			BlockID:        blockID,
			Hostname:       domain, // Blocked domain
			CategoryID:     nil,
			BlockedAt:      time.Now(),
			ClientIP:       clientIP,
			RunnerHostname: hostname, // Computer hostname
			ActiveUsers:    activeUsersStr,
		}
		if classroom > 0 {
			incident.ClassroomID = &classroom
		}
		if err := db.CreateBlockIncident(insertCtx, incident); err != nil {
			log.Printf("failed to insert block incident: %v", err)
		} else {
			handlers.NotifyNewIncident()

			if classroom > 0 {
				handlers.NotifyTeacherIncident(classroom, incident)
			}
		}

		data := struct {
			Domain         string
			Timestamp      string
			Category       string
			BlockID        string
			Hostname       string
			MatchedPattern string
		}{
			Domain:         domain,
			Timestamp:      time.Now().Format("27/03/2008 15:04:05"),
			Category:       category,
			BlockID:        blockID,
			Hostname:       hostname,
			MatchedPattern: matchedPattern,
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := blockPageTemplate.Execute(w, data); err != nil {
			log.Printf("failed to execute template: %v", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
	}
}

func blockedImageHandler(imageName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(blockedFS, "blocked/"+imageName)
		if err != nil {
			http.Error(w, "Image not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(data)
	}
}

func pullOllamaModels() error {
	ollamaHost := os.Getenv("OLLAMA_HOST")
	if ollamaHost == "" {
		ollamaHost = "http://127.0.0.1:11434"
	}

	client, err := api.ClientFromEnvironment()
	if err != nil {
		return fmt.Errorf("failed to create Ollama client: %w", err)
	}

	modelsStr := os.Getenv("AI_MODELS")
	if modelsStr == "" {
		modelsStr = "llama3.2:1b,qwen2.5:1.5b,phi3:3.8b"
	}
	models := strings.Split(modelsStr, ",")

	log.Printf("Pre-pulling %d AI models for analysis: %v", len(models), models)

	for _, model := range models {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}

		log.Printf("Pulling model: %s", model)
		err := client.Pull(context.Background(), &api.PullRequest{
			Model: model,
		}, func(resp api.ProgressResponse) error {
			if resp.Status != "" {
				log.Printf("Model %s: %s", model, resp.Status)
			}
			return nil
		})

		if err != nil {
			log.Printf("Failed to pull model %s: %v", model, err)
			// Continue with other models even if one fails
			continue
		}

		log.Printf("Successfully pulled model: %s", model)
	}

	log.Printf("AI model pre-pulling completed")
	return nil
}

func main() {
	cfg := config.LoadConfig()

	var err error
	caCert, caKey, err = loadCACertAndKey(cfg.SSLCAcertPath, cfg.SSLKeyPath)
	if err != nil {
		log.Fatalf("failed to load CA certificate and key: %v", err)
	}

	blockPageTemplate, err = template.ParseFS(blockedFS, "blocked/template.html")
	if err != nil {
		log.Fatalf("failed to parse block page template: %v", err)
	}

	db, err := database.NewMariaDB(cfg)
	if err != nil {
		log.Fatalf("failed to initialize database: %v", err)
	}
	defer db.Close()

	migrationsPath := os.Getenv("MIGRATIONS_PATH")
	if migrationsPath == "" {
		migrationsPath = "./migrations"
	}
	if err := database.RunMigrations(db, migrationsPath); err != nil {
		log.Fatalf("failed to run migrations: %v", err)
	}

	username, email, password, created, err := database.EnsureAdminUser(db)
	if err != nil {
		log.Fatalf("failed to ensure admin user: %v", err)
	}
	if created {
		log.Println("═══════════════════════════════════════════════════════════")
		log.Println("ADMIN USER CREATED")
		log.Println("═══════════════════════════════════════════════════════════")
		log.Printf("   Username: %s", username)
		log.Printf("   Email:    %s", email)
		log.Printf("   Password: %s", password)
		log.Println("═══════════════════════════════════════════════════════════")
		log.Println("IMPORTANT: Change the password after first login")
		log.Println("═══════════════════════════════════════════════════════════")
	} else {
		log.Println("admin user already exists")
	}

	handler := handlers.NewHandler(db, cfg)

	handlers.InitIncidentHub(db)
	handlers.InitTeacherIncidentHub()
	handlers.InitRunnerHub()

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = "your-secret-key-change-this-in-production"
		log.Println("WARNING: Using default JWT secret. Set JWT_SECRET environment variable in production!")
	}

	mux := http.NewServeMux()

	if _, err := os.Stat("public/static"); err == nil {
		mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("public/static"))))
	} else {
		log.Println("Warning: public/static directory not found, static files will not be served")
	}

	if _, err := os.Stat("public/css"); err == nil {
		mux.Handle("/css/", http.StripPrefix("/css/", http.FileServer(http.Dir("public/css"))))
	} else {
		log.Println("Warning: public/css directory not found, CSS files will not be served")
	}

	if _, err := os.Stat("public/js"); err == nil {
		mux.Handle("/js/", http.StripPrefix("/js/", http.FileServer(http.Dir("public/js"))))
	} else {
		log.Println("Warning: public/js directory not found, JS files will not be served")
	}

	// Public routes
	mux.HandleFunc("/api/check", handler.CheckHostname)
	mux.HandleFunc("/api/logs", handler.GetLogs)
	mux.HandleFunc("/api/hostnames/top", handler.GetTopHostnames)
	mux.HandleFunc("/health", handler.Health)

	// Authentication routes
	mux.HandleFunc("/login", handler.Login)
	mux.HandleFunc("/logout", handler.Logout)

	// Runner endpoints
	mux.HandleFunc("/api/runner/register", handler.RegisterRunner)
	mux.HandleFunc("/api/runner/blocklist", handler.GetBlocklist)
	mux.HandleFunc("/api/runner/batch-upload", handler.BatchUpload)
	mux.HandleFunc("/api/telemetry/analyze", handler.AnalyzeTelemetry)

	// Device update handler with storage callback
	mux.HandleFunc("/api/runner/device-update", func(w http.ResponseWriter, r *http.Request) {
		handler.DeviceUpdate(w, r, storeDeviceInfo)
	})

	// Teacher panel routes (IP-based access control)
	mux.HandleFunc("/teacher", handler.TeacherPanel)
	mux.HandleFunc("/api/teacher/apply-profile", handler.ApplyTeacherProfile)
	mux.HandleFunc("/api/teacher/apply-policies", handler.ApplyTeacherPolicies)
	mux.HandleFunc("/api/teacher/reset-policies", handler.ResetTeacherPolicies)
	mux.HandleFunc("/api/teacher/end-session", handler.EndTeacherSession)
	mux.HandleFunc("/api/student/restart-browsers", handler.RestartStudentBrowsers)
	mux.HandleFunc("/ws/teacher-incidents", handler.TeacherIncidentsWebSocket)

	// Protected dashboard routes
	authMiddleware := handlers.AuthMiddleware(jwtSecret, db)
	mux.Handle("/", authMiddleware(http.HandlerFunc(handler.Dashboard)))
	mux.Handle("/dashboard", authMiddleware(http.HandlerFunc(handler.Dashboard)))
	mux.Handle("/change-password", authMiddleware(http.HandlerFunc(handler.ChangePassword)))

	// Admin management pages
	mux.Handle("/admin/domains", authMiddleware(http.HandlerFunc(handler.DomainsPage)))
	mux.Handle("/admin/domains/add", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.AddDomain))))
	mux.Handle("/admin/domains/remove", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.RemoveDomain))))

	mux.Handle("/admin/users", authMiddleware(http.HandlerFunc(handler.UsersPage)))
	mux.Handle("/admin/users/add", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.AddUser))))
	mux.Handle("/admin/users/edit", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.EditUser))))
	mux.Handle("/admin/users/delete", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.DeleteUser))))

	mux.Handle("/admin/runner", authMiddleware(http.HandlerFunc(handler.RunnerPage)))

	// WebSocket endpoint for live updates
	mux.Handle("/ws/incidents", authMiddleware(http.HandlerFunc(handler.IncidentsWebSocket)))
	mux.HandleFunc("/ws/runner", handler.RunnerWebSocket)

	// Admin endpoints for managing blocked domains
	mux.Handle("/api/admin/domains/block", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.AddBlockedDomain))))
	mux.Handle("/api/admin/domains/unblock", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.RemoveBlockedDomain))))
	mux.Handle("/api/admin/domains/blocked", authMiddleware(http.HandlerFunc(handler.GetBlockedDomains)))

	// Admin endpoints for managing categories
	mux.Handle("/api/admin/categories", authMiddleware(http.HandlerFunc(handler.GetCategories)))
	mux.Handle("/api/admin/categories/create", authMiddleware(handlers.RequireRole("admin")(http.HandlerFunc(handler.CreateCategory))))

	// Admin endpoint for queue status
	mux.Handle("/api/admin/queue/status", authMiddleware(http.HandlerFunc(handler.GetQueueStatus)))

	// Wrap with CORS middleware
	corsHandler := addCORSMiddleware(mux)

	// Create server
	addr := fmt.Sprintf("0.0.0.0:%d", cfg.Port)
	server := &http.Server{
		Addr:         addr,
		Handler:      corsHandler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Setup blocked page servers
	blockMux := http.NewServeMux()
	blockMux.HandleFunc("/", blockedPageHandler(db))
	blockMux.HandleFunc("/prohibido.png", blockedImageHandler("prohibido.png"))
	blockMux.HandleFunc("/lasenia.png", blockedImageHandler("lasenia.png"))

	go func() {
		blockAddr := "0.0.0.0:80"
		log.Printf("starting blocked page server (HTTP) on %s", blockAddr)
		if err := http.ListenAndServe(blockAddr, blockMux); err != nil {
			log.Printf("blocked page server (HTTP) error: %v", err)
		}
	}()

	go func() {
		blockAddr := "0.0.0.0:443"
		log.Printf("starting blocked page server (HTTPS) on %s", blockAddr)

		tlsAttempts := make(map[string]string) // clientIP -> domain
		var tlsAttemptsMutex sync.Mutex

		server := &http.Server{
			Addr:    blockAddr,
			Handler: blockMux,
			TLSConfig: &tls.Config{
				GetCertificate: func(clientHello *tls.ClientHelloInfo) (*tls.Certificate, error) {
					domain := clientHello.ServerName
					if domain == "" {
						domain = "localhost"
					}

					clientIP := ""
					if conn := clientHello.Conn; conn != nil {
						clientIP = conn.RemoteAddr().String()
						if idx := strings.LastIndex(clientIP, ":"); idx != -1 {
							clientIP = clientIP[:idx]
						}
						tlsAttemptsMutex.Lock()
						tlsAttempts[clientIP] = domain
						tlsAttemptsMutex.Unlock()
					}

					certDomain := domain
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					hostInfo, _ := db.GetHostname(ctx, domain)
					cancel()

					if hostInfo != nil && strings.HasPrefix(hostInfo.MatchedPattern, "*.") {
						// For TLD blocks, create cert for *.second-level-domain
						// e.g., for www.perplexity.ai -> *.perplexity.ai
						parts := strings.Split(domain, ".")
						if len(parts) >= 2 {
							// Extract second-level domain + TLD
							certDomain = "*." + strings.Join(parts[len(parts)-2:], ".")
						}
					}

					certCacheMutex.RLock()
					if cert, ok := certCache[certDomain]; ok {
						certCacheMutex.RUnlock()
						return cert, nil
					}
					certCacheMutex.RUnlock()

					log.Printf("generating certificate for domain: %s (cert domain: %s)", domain, certDomain)
					cert, err := generateCertForDomain(certDomain)
					if err != nil {
						return nil, err
					}

					certCacheMutex.Lock()
					certCache[certDomain] = cert
					certCacheMutex.Unlock()

					return cert, nil
				},
			},
			ErrorLog: log.New(log.Writer(), "", log.Flags()),
			ConnState: func(conn net.Conn, state http.ConnState) {
				if state == http.StateClosed {
					clientIP := conn.RemoteAddr().String()
					if idx := strings.LastIndex(clientIP, ":"); idx != -1 {
						clientIP = clientIP[:idx]
					}

					tlsAttemptsMutex.Lock()
					domain, exists := tlsAttempts[clientIP]
					delete(tlsAttempts, clientIP)
					tlsAttemptsMutex.Unlock()

					// If connection closed before any HTTP request, it was likely a TLS handshake failure.
					// This usually happens on Chromium browser when the site was visited before our root CA certificate was installed.
					if exists && domain != "" && domain != "localhost" {
						hostname, _ := getDeviceInfo(clientIP)

						blockID := generateBlockID()

						category := "blocked"
						matchedPattern := domain
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						hostInfo, _ := db.GetHostname(ctx, domain)
						cancel()
						if hostInfo != nil && hostInfo.Category != "" {
							category = hostInfo.Category
							matchedPattern = hostInfo.MatchedPattern
						}

						log.Printf("TLS handshake failure (certificate rejected): id=%s, domain=%s, category=%s, matched_pattern=%s, client_ip=%s, hostname=%s", blockID, domain, category, matchedPattern, clientIP, hostname)

						activeUsers, _ := db.GetActiveUsersByHostname(context.Background(), hostname)
						activeUsersStr := strings.Join(activeUsers, ", ")

						insertCtx, insertCancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer insertCancel()
						incident := &models.BlockIncident{
							BlockID:        blockID,
							Hostname:       domain,
							CategoryID:     nil,
							BlockedAt:      time.Now(),
							ClientIP:       clientIP,
							RunnerHostname: hostname,
							ActiveUsers:    activeUsersStr,
						}
						if err := db.CreateBlockIncident(insertCtx, incident); err != nil {
							log.Printf("failed to insert TLS handshake failure incident: %v", err)
						} else {
							handlers.NotifyNewIncident()
						}
					}
				}
			},
		}

		if err := server.ListenAndServeTLS("", ""); err != nil {
			log.Printf("blocked page server (HTTPS) error: %v", err)
		}
	}()

	// Graceful shutdown
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		<-sigChan

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := server.Shutdown(ctx); err != nil {
			log.Printf("server shutdown error: %v", err)
		}
	}()

	// Background job: Check and revert offline teacher policies
	go startClassroomPolicyChecker(db)

	// Background job: Send weekly reports
	go startWeeklyReportScheduler(handler)

	// Pre-pull Ollama models for AI analysis
	if err := pullOllamaModels(); err != nil {
		log.Printf("Warning: Failed to pull Ollama models: %v", err)
		log.Printf("AI analysis may be slower on first use")
	}

	log.Printf("starting server on %s", addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

func startWeeklyReportScheduler(h *handlers.Handler) {
	loc, err := time.LoadLocation(h.Config.NotificationTimezone)
	if err != nil {
		log.Printf("Invalid timezone %s, using UTC: %v", h.Config.NotificationTimezone, err)
		loc = time.UTC
	}

	parts := strings.Split(h.Config.NotificationTime, ":")
	if len(parts) != 2 {
		log.Printf("Invalid time format %s, using 08:00", h.Config.NotificationTime)
		parts = []string{"08", "00"}
	}
	hour, _ := strconv.Atoi(parts[0])
	min, _ := strconv.Atoi(parts[1])

	now := time.Now().In(loc)
	// Find next Tuesday
	daysUntilTuesday := (time.Tuesday - now.Weekday() + 7) % 7
	if daysUntilTuesday == 0 && (now.Hour() > hour || (now.Hour() == hour && now.Minute() >= min)) {
		daysUntilTuesday = 7
	}
	nextReport := now.AddDate(0, 0, int(daysUntilTuesday)).Truncate(24 * time.Hour).Add(time.Hour*time.Duration(hour) + time.Minute*time.Duration(min))
	duration := nextReport.Sub(now)

	log.Printf("Next weekly report scheduled for %v", nextReport)
	time.AfterFunc(duration, func() {
		sendReport(h)
		// Schedule next every 7 days
		ticker := time.NewTicker(7 * 24 * time.Hour)
		for range ticker.C {
			sendReport(h)
		}
	})
}

func sendReport(h *handlers.Handler) {
	ctx := context.Background()
	body, err := h.GenerateWeeklyReport(ctx)
	if err != nil {
		log.Printf("Failed to generate report: %v", err)
		return
	}
	err = h.SendEmail("Weekly Senia WebControl Report", body)
	if err != nil {
		log.Printf("Failed to send report email: %v", err)
	} else {
		log.Println("Weekly report sent successfully")
	}
}

func addCORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func generateSelfSignedCert() (*tls.Certificate, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}

	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization: []string{"Senia Web Control"},
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return nil, err
	}

	cert := &tls.Certificate{
		Certificate: [][]byte{certDER},
		PrivateKey:  priv,
	}

	return cert, nil
}

func loadCACertAndKey(caCertPath, caKeyPath string) (*x509.Certificate, *rsa.PrivateKey, error) {
	caCertData, err := os.ReadFile(caCertPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read CA certificate: %w", err)
	}

	block, _ := pem.Decode(caCertData)
	if block == nil {
		return nil, nil, fmt.Errorf("failed to decode CA certificate PEM")
	}

	caCert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse CA certificate: %w", err)
	}

	caKeyData, err := os.ReadFile(caKeyPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read CA private key: %w", err)
	}

	keyBlock, _ := pem.Decode(caKeyData)
	if keyBlock == nil {
		return nil, nil, fmt.Errorf("failed to decode CA private key PEM")
	}

	caKey, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse CA private key: %w", err)
	}

	rsaKey, ok := caKey.(*rsa.PrivateKey)
	if !ok {
		return nil, nil, fmt.Errorf("CA private key is not RSA")
	}

	return caCert, rsaKey, nil
}

func generateCertForDomain(domain string) (*tls.Certificate, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}

	dnsNames := []string{domain}
	if strings.HasPrefix(domain, "*.") {
		// If it's a wildcard like *.openrouter.ai, also add the base domain (openrouter.ai)
		baseDomain := strings.TrimPrefix(domain, "*.")
		dnsNames = append(dnsNames, baseDomain)
	} else {
		dnsNames = append(dnsNames, "*."+domain)
	}

	template := x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject: pkix.Name{
			Organization: []string{"Senia Web Control"},
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, caCert, &priv.PublicKey, caKey)
	if err != nil {
		return nil, err
	}

	cert := &tls.Certificate{
		Certificate: [][]byte{certDER, caCert.Raw},
		PrivateKey:  priv,
	}

	return cert, nil
}

// startClassroomPolicyChecker periodically checks if teacher devices are still online
// and reverts policies if the teacher has gone offline
func startClassroomPolicyChecker(db database.Repository) {
	ticker := time.NewTicker(1 * time.Minute) // Check every minute
	defer ticker.Stop()

	for range ticker.C {
		checkAndRevertOfflineTeachers(db)
	}
}

func checkAndRevertOfflineTeachers(db database.Repository) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	runners, err := db.GetAllRunners(ctx)
	if err != nil {
		log.Printf("classroom policy checker: failed to get runners: %v", err)
		return
	}

	// Get all classroom policies
	// Since there's no GetAllClassroomPolicies, we iterate through classrooms
	classrooms := make(map[int]bool)
	for _, runner := range runners {
		if runner.ClassroomNumber > 0 {
			classrooms[runner.ClassroomNumber] = true
		}
	}

	for classroom := range classrooms {
		policy, err := db.GetClassroomPolicy(ctx, classroom)
		if err != nil {
			if err != database.ErrNotFound {
				log.Printf("classroom policy checker: failed to get classroom %d policy: %v", classroom, err)
			}
			continue
		}

		if policy == nil || policy.ActiveTeacherDeviceID == nil {
			continue
		}

		// Check if the teacher device is still online
		teacher, err := db.GetRunner(ctx, *policy.ActiveTeacherDeviceID)
		if err != nil {
			if err == database.ErrNotFound {
				// Device no longer exists, clear the policy
				log.Printf("classroom policy checker: teacher device %s for classroom %d no longer exists, clearing policy", *policy.ActiveTeacherDeviceID, classroom)
				if err := db.ClearClassroomActiveProfile(ctx, classroom); err != nil {
					log.Printf("classroom policy checker: failed to clear policy for classroom %d: %v", classroom, err)
				}
			}
			continue
		}

		if time.Since(teacher.LastSeen) > 5*time.Minute {
			log.Printf("classroom policy checker: teacher device %s for classroom %d offline (last seen %v), clearing policy", teacher.ID, classroom, teacher.LastSeen)
			if err := db.ClearClassroomActiveProfile(ctx, classroom); err != nil {
				log.Printf("classroom policy checker: failed to clear policy for classroom %d: %v", classroom, err)
			}
		}
	}
}
