package middleware

import (
	"context"
	"net/http"

	"github.com/shokh2369-arch/atelier/backend/internal/auth"
)

type ctxKey int

const ClaimsKey ctxKey = 1

func OptionalAuth(s *auth.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := auth.BearerToken(r)
			if token != "" {
				if claims, err := s.Parse(token); err == nil {
					ctx := context.WithValue(r.Context(), ClaimsKey, claims)
					r = r.WithContext(ctx)
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func RequireUser(s *auth.Service) func(http.Handler) http.Handler {
	return requireRole(s, "user")
}

func RequireAdmin(s *auth.Service) func(http.Handler) http.Handler {
	return requireRole(s, "admin")
}

func requireRole(s *auth.Service, role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := auth.BearerToken(r)
			claims, err := s.Parse(token)
			if err != nil || claims.Role != role {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(r.Context(), ClaimsKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
