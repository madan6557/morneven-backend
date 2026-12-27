package me

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/notifications"
)

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)
	r.Get("/navigation-badges", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		notifs := notifications.UnreadCount(r.Context(), pool, u.Username)
		var pendingReqs int
		if u.Level >= 6 {
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ManagementRequest" WHERE "status"='pending'`).Scan(&pendingReqs)
		}
		httpapi.OK(w, map[string]any{
			"notifications": notifs,
			"management":    pendingReqs,
			"chat":          0,
			"total":         notifs + pendingReqs,
		})
	})
	return r
}
