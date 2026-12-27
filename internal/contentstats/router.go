package contentstats

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.With(authSvc.Middleware).Get("/", func(w http.ResponseWriter, r *http.Request) {
		var totalProjects, activeProjects, totalLore, totalGallery int
		ctx := r.Context()
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Project"`).Scan(&totalProjects)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Project" WHERE "status" = 'OnProgress'`).Scan(&activeProjects)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "LoreItem"`).Scan(&totalLore)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "GalleryItem"`).Scan(&totalGallery)
		httpapi.OK(w, map[string]int{
			"totalProjects":  totalProjects,
			"activeProjects": activeProjects,
			"totalLore":      totalLore,
			"totalGallery":   totalGallery,
		})
	})
	return r
}
