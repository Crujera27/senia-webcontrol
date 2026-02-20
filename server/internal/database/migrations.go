package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"swc/internal/auth"
	"swc/internal/models"
)

func RunMigrations(repo Repository, migrationsPath string) error {
	files, err := os.ReadDir(migrationsPath)
	if err != nil {
		return fmt.Errorf("failed to read migrations directory: %w", err)
	}

	var migrations []string
	for _, file := range files {
		if !file.IsDir() && strings.HasSuffix(file.Name(), ".sql") {
			migrations = append(migrations, file.Name())
		}
	}
	sort.Strings(migrations)

	for _, migration := range migrations {
		log.Printf("running migration: %s", migration)

		content, err := os.ReadFile(filepath.Join(migrationsPath, migration))
		if err != nil {
			return fmt.Errorf("failed to read migration %s: %w", migration, err)
		}

		statements := strings.Split(string(content), ";")
		for _, stmt := range statements {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" || strings.HasPrefix(stmt, "--") {
				continue
			}

			if err := repo.ExecSQL(stmt); err != nil {
				if !strings.Contains(err.Error(), "already exists") {
					return fmt.Errorf("failed to execute migration %s: %w", migration, err)
				}
				log.Printf("skipping existing table in migration %s", migration)
			}
		}

		log.Printf("completed migration: %s", migration)
	}

	return nil
}

func EnsureAdminUser(repo Repository) (username, email, password string, created bool, err error) {
	ctx := context.Background()

	user, err := repo.GetUserByEmail(ctx, "admin@example.net")
	if err == nil && user != nil {
		// Admin already exists
		return "", "", "", false, nil
	}

	passwordBytes := make([]byte, 16)
	if _, err := rand.Read(passwordBytes); err != nil {
		return "", "", "", false, fmt.Errorf("failed to generate password: %w", err)
	}
	password = hex.EncodeToString(passwordBytes)

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		return "", "", "", false, fmt.Errorf("failed to hash password: %w", err)
	}

	username = "admin"
	email = "admin@example.net"

	newUser := &models.User{
		Username:     username,
		Email:        email,
		PasswordHash: passwordHash,
		Role:         "admin",
	}

	if err := repo.CreateUser(ctx, newUser); err != nil {
		// This fixes a race condition where multiple instances start at the same time and try to create the admin user
		if strings.Contains(err.Error(), "Duplicate") {
			return "", "", "", false, nil
		}
		return "", "", "", false, fmt.Errorf("failed to create admin user: %w", err)
	}

	return username, email, password, true, nil
}
