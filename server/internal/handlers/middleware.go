package handlers

import (
	"context"
	"log"
	"net/http"
	"strings"

	"swc/internal/auth"
	"swc/internal/database"
	"swc/internal/models"
)

type contextKey string

const userContextKey contextKey = "user"

// AuthMiddleware validates JWT tokens and adds user to context
func AuthMiddleware(secretKey string, repo database.Repository) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie("auth_token")
			var tokenString string

			if err == nil {
				tokenString = cookie.Value
			} else {
				authHeader := r.Header.Get("Authorization")
				if authHeader == "" {
					log.Printf("AuthMiddleware: No auth token found for %s", r.URL.Path)
					http.Redirect(w, r, "/login", http.StatusSeeOther)
					return
				}

				parts := strings.SplitN(authHeader, " ", 2)
				if len(parts) != 2 || parts[0] != "Bearer" {
					log.Printf("AuthMiddleware: Invalid auth header format for %s", r.URL.Path)
					http.Redirect(w, r, "/login", http.StatusSeeOther)
					return
				}

				tokenString = parts[1]
			}

			claims, err := auth.ValidateToken(tokenString, secretKey)
			if err != nil {
				log.Printf("AuthMiddleware: Invalid token for %s: %v", r.URL.Path, err)
				http.SetCookie(w, &http.Cookie{
					Name:   "auth_token",
					Value:  "",
					Path:   "/",
					MaxAge: -1,
				})
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}

			user, err := repo.GetUserByID(r.Context(), claims.UserID)
			if err != nil {
				log.Printf("AuthMiddleware: User %d not found: %v", claims.UserID, err)
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}

			ctx := context.WithValue(r.Context(), userContextKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func GetUserFromContext(ctx context.Context) (*models.User, bool) {
	user, ok := ctx.Value(userContextKey).(*models.User)
	return user, ok
}

func RequireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := GetUserFromContext(r.Context())
			if !ok {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			if user.Role != role && user.Role != "admin" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
