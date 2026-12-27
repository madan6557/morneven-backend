package personnel

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

func Router(pool *pgxpool.Pool, authSvc *auth.Service, presenceFn func(string) (bool, string)) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 50, 100)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "User" WHERE "isBot"=false`).Scan(&total)
		rows, err := pool.Query(r.Context(), `
			SELECT "id","username","email","isBot","role"::text,"accountStatus"::text,"level","track"::text,"note","statusReason","statusExpiresAt","updatedAt"
			FROM "User" WHERE "isBot"=false ORDER BY "level" DESC, "username" ASC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load personnel", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var u auth.UserRow
			if rows.Scan(&u.ID, &u.Username, &u.Email, &u.IsBot, &u.Role, &u.AccountStatus, &u.Level, &u.Track, &u.Note, &u.StatusReason, &u.StatusExpiresAt, &u.UpdatedAt) == nil {
				items = append(items, auth.SerializeUser(u, presenceFn))
			}
		}
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Patch("/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		var body struct {
			Level *int    `json:"level"`
			Track *string `json:"track"`
			Role  *string `json:"role"`
			Note  *string `json:"note"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		if body.Level != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "level"=$2,"updatedAt"=now() WHERE "id"=$1`, id, *body.Level)
		}
		if body.Track != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "track"=$2::"Track","updatedAt"=now() WHERE "id"=$1`, id, *body.Track)
		}
		if body.Role != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "role"=$2::"Role","updatedAt"=now() WHERE "id"=$1`, id, *body.Role)
		}
		if body.Note != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "note"=$2,"updatedAt"=now() WHERE "id"=$1`, id, *body.Note)
		}
		actor := auth.UserFromContext(r.Context())
		_ = security.WriteAudit(r.Context(), pool, actor.Username, "personnel.update", "User", id, body)
		httpapi.OK(w, map[string]any{"id": id, "updated": true})
	})

	r.Post("/reports", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var body struct {
			TargetID string `json:"targetId"`
			Category string `json:"category"`
			Details  string `json:"details"`
			Reason   string `json:"reason"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.TargetID == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		details := body.Details
		if details == "" {
			details = body.Reason
		}
		if details == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		category := body.Category
		if category == "" {
			category = "conduct"
		}
		id := uuid.NewString()
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "PersonnelReport" ("id","reporterId","targetUserId","category","details","status","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,$5,'open',now(),now())`, id, u.ID, body.TargetID, category, details)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to submit report", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "status": "open"})
	})

	return r
}
