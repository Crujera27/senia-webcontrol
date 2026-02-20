package handlers

import (
	"log"
	"net/http"
	"os"
	"strings"

	"swc/internal/auth"
	"swc/internal/models"
	"swc/internal/templates"
)

// Login shows the login page
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.Login(w, "")
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		log.Printf("Login: failed to parse form: %v", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.Login(w, "Invalid form data")
		return
	}

	email := r.FormValue("email")
	password := r.FormValue("password")

	if email == "" || password == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.Login(w, "Email and password are required")
		return
	}

	user, err := h.repo.GetUserByEmail(r.Context(), email)
	if err != nil {
		log.Printf("Login: user not found for email %s: %v", email, err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.Login(w, "Invalid email or password")
		return
	}

	if err := auth.ValidatePassword(password, user.PasswordHash); err != nil {
		log.Printf("Login: invalid password for user %s", email)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.Login(w, "Invalid email or password")
		return
	}

	secretKey := os.Getenv("JWT_SECRET")
	if secretKey == "" {
		secretKey = "your-secret-key-change-this-in-production"
	}
	token, err := auth.GenerateToken(user.ID, user.Username, user.Email, user.Role, secretKey)
	if err != nil {
		log.Printf("Login: failed to generate token for user %s: %v", email, err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   86400, // 24 hours
	})

	ip := strings.Split(r.RemoteAddr, ":")[0]
	log.Printf("Login: %s logged in from %s", user.Username, ip)
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:   "auth_token",
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})

	log.Printf("Logout: user logged out")
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ChangePassword handles password change requests
func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "")
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		log.Printf("ChangePassword: failed to parse form: %v", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "Invalid form data")
		return
	}

	currentPassword := r.FormValue("current_password")
	newPassword := r.FormValue("new_password")
	confirmPassword := r.FormValue("confirm_password")

	if currentPassword == "" || newPassword == "" || confirmPassword == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "All fields are required")
		return
	}

	if newPassword != confirmPassword {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "Passwords do not match")
		return
	}

	if len(newPassword) < 8 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "Password must be at least 8 characters")
		return
	}

	// Verify current password
	if err := auth.ValidatePassword(currentPassword, user.PasswordHash); err != nil {
		log.Printf("ChangePassword: invalid current password for user %s", user.Email)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "Current password is incorrect")
		return
	}

	// Hash new password
	newPasswordHash, err := auth.HashPassword(newPassword)
	if err != nil {
		log.Printf("ChangePassword: failed to hash password: %v", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "Failed to change password")
		return
	}

	// Update password in database
	if err := h.repo.ChangePassword(r.Context(), user.ID, newPasswordHash); err != nil {
		log.Printf("ChangePassword: failed to update password for user %d: %v", user.ID, err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		templates.ChangePassword(w, user, "Failed to change password")
		return
	}

	log.Printf("ChangePassword: password changed for user %s", user.Email)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	templates.ChangePassword(w, user, "success")
}

func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	user, ok := GetUserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	stats, err := h.repo.GetDashboardStats(r.Context())
	if err != nil {
		log.Printf("Dashboard: failed to get stats: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	topDomains, err := h.repo.GetTopHostnames(r.Context(), 10)
	if err != nil {
		log.Printf("Dashboard: failed to get top domains: %v", err)
		topDomains = []*models.Hostname{}
	}

	runners, err := h.repo.GetAllRunners(r.Context())
	if err != nil {
		log.Printf("Dashboard: failed to get runners: %v", err)
		runners = []*models.Runner{}
	}

	latestIncidents, err := h.repo.GetLatestBlockIncidents(r.Context(), 10)
	if err != nil {
		log.Printf("Dashboard: failed to get latest incidents: %v", err)
		latestIncidents = []*models.BlockIncident{}
	}

	searchQuery := r.URL.Query().Get("search")

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	templates.RenderDashboard(w, user.Username, user.Role, stats, topDomains, runners, latestIncidents, searchQuery)
}
