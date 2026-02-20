package handlers

import (
	"log"
	"net/http"
	"strconv"

	"swc/internal/auth"
	"swc/internal/database"
	"swc/internal/models"
	"swc/internal/templates"
)

func (h *Handler) DomainsPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	user, ok := GetUserFromContext(ctx)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	page := 1
	pageSize := 50
	search := r.URL.Query().Get("search")

	if pageStr := r.URL.Query().Get("page"); pageStr != "" {
		if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
			page = p
		}
	}

	domains, total, err := h.repo.GetBlockedDomainsPage(ctx, page, pageSize, search)
	if err != nil {
		log.Printf("Error fetching blocked domains: %v", err)
		http.Error(w, "Failed to fetch domains", http.StatusInternalServerError)
		return
	}

	categories, err := h.repo.GetCategories(ctx)
	if err != nil {
		log.Printf("Error fetching categories: %v", err)
		categories = []*models.Category{} // Use empty list on error
	}

	totalPages := (total + pageSize - 1) / pageSize

	templates.RenderDomains(w, user.Role, user.Username, domains, categories, page, totalPages, total, search)
}

func (h *Handler) AddDomain(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	domain := r.FormValue("domain")
	category := r.FormValue("category")

	if domain == "" || category == "" {
		http.Error(w, "Missing required fields", http.StatusBadRequest)
		return
	}

	err := h.repo.AddBlockedDomain(r.Context(), domain, category)
	if err != nil {
		log.Printf("Error adding domain: %v", err)
		http.Error(w, "Failed to add domain", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/domains", http.StatusSeeOther)
}

func (h *Handler) RemoveDomain(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	domain := r.FormValue("domain")
	if domain == "" {
		http.Error(w, "Missing domain", http.StatusBadRequest)
		return
	}

	err := h.repo.RemoveBlockedDomain(r.Context(), domain)
	if err != nil {
		log.Printf("Error removing domain: %v", err)
		http.Error(w, "Failed to remove domain", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/domains", http.StatusSeeOther)
}

func (h *Handler) UsersPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	users, err := h.repo.GetAllUsers(ctx)
	if err != nil {
		log.Printf("Error fetching users: %v", err)
		http.Error(w, "Failed to fetch users", http.StatusInternalServerError)
		return
	}

	currentUser, _ := GetUserFromContext(r.Context())
	currentUserID := currentUser.ID

	templates.RenderUsers(w, users, currentUserID, currentUser.Username)
}

func (h *Handler) AddUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	username := r.FormValue("username")
	email := r.FormValue("email")
	password := r.FormValue("password")
	role := r.FormValue("role")

	if username == "" || email == "" || password == "" || role == "" {
		http.Error(w, "Missing required fields", http.StatusBadRequest)
		return
	}

	if len(password) < 8 {
		http.Error(w, "Password must be at least 8 characters", http.StatusBadRequest)
		return
	}

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		log.Printf("Error hashing password: %v", err)
		http.Error(w, "Failed to create user", http.StatusInternalServerError)
		return
	}

	user := &models.User{
		Username:     username,
		Email:        email,
		PasswordHash: passwordHash,
		Role:         role,
	}

	err = h.repo.CreateUser(r.Context(), user)
	if err != nil {
		log.Printf("Error creating user: %v", err)
		http.Error(w, "Failed to create user", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

func (h *Handler) EditUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userIDStr := r.FormValue("user_id")
	userID, err := strconv.Atoi(userIDStr)
	if err != nil {
		http.Error(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	username := r.FormValue("username")
	email := r.FormValue("email")
	role := r.FormValue("role")

	if username == "" || email == "" || role == "" {
		http.Error(w, "Missing required fields", http.StatusBadRequest)
		return
	}

	user := &models.User{
		ID:       userID,
		Username: username,
		Email:    email,
		Role:     role,
	}

	err = h.repo.UpdateUser(r.Context(), user)
	if err != nil {
		log.Printf("Error updating user: %v", err)
		http.Error(w, "Failed to update user", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

func (h *Handler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userIDStr := r.FormValue("user_id")
	userID, err := strconv.Atoi(userIDStr)
	if err != nil {
		http.Error(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	currentUser, _ := GetUserFromContext(r.Context())
	if currentUser.ID == userID {
		http.Error(w, "Cannot delete current user", http.StatusBadRequest)
		return
	}

	err = h.repo.DeleteUser(r.Context(), userID)
	if err != nil {
		log.Printf("Error deleting user: %v", err)
		http.Error(w, "Failed to delete user", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

func (h *Handler) RunnerPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runnerID := r.URL.Query().Get("id")

	if runnerID == "" {
		http.Error(w, "Missing runner ID", http.StatusBadRequest)
		return
	}

	runner, err := h.repo.GetRunner(ctx, runnerID)
	if err != nil {
		log.Printf("Error fetching runner: %v", err)
		http.Error(w, "Runner not found", http.StatusNotFound)
		return
	}

	stats, err := h.repo.GetRunnerStats(ctx, runnerID)
	if err != nil {
		log.Printf("Error fetching runner stats: %v", err)
		stats = &database.RunnerStats{} // Use empty stats on error
	}

	activity, err := h.repo.GetRunnerActivity(ctx, runnerID, 100)
	if err != nil {
		log.Printf("Error fetching runner activity: %v", err)
		activity = []*models.RequestLog{} // Use empty list on error
	}

	userSessions, err := h.repo.GetRunnerUsers(ctx, runnerID)
	if err != nil {
		log.Printf("Error fetching runner users: %v", err)
		userSessions = []*models.UserSession{} // Use empty list on error
	}

	search := r.URL.Query().Get("search")
	usernameFilter := r.URL.Query().Get("user")

	var blockIncidents []*models.BlockIncident
	if search != "" || usernameFilter != "" {
		blockIncidents, err = h.repo.GetRunnerBlockIncidentsFiltered(ctx, runner.Hostname, 100, search, usernameFilter)
	} else {
		blockIncidents, err = h.repo.GetRunnerBlockIncidents(ctx, runner.Hostname, 100)
	}
	if err != nil {
		log.Printf("Error fetching runner block incidents: %v", err)
		blockIncidents = []*models.BlockIncident{} // Use empty list on error
	}

	serverBlocklistHash, err := h.repo.GetBlocklistVersionHash(ctx)
	if err != nil {
		log.Printf("Error fetching blocklist hash: %v", err)
		serverBlocklistHash = "unknown"
	}

	user, _ := GetUserFromContext(r.Context())
	templates.RenderRunner(w, runner, stats, activity, userSessions, blockIncidents, search, usernameFilter, user.Username, serverBlocklistHash)
}
