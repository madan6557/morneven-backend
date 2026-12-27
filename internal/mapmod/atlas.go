package mapmod

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/db"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

const keptRevisions = 100

func emptyEdits() map[string]any {
	return map[string]any{
		"sites":  []any{},
		"routes": []any{},
		"labels": []any{},
		"shapes": []any{},
	}
}

func atlasRouter(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		var rev int
		var editsRaw []byte
		var createdAt time.Time
		err := pool.QueryRow(r.Context(), `SELECT "revision","edits","createdAt" FROM "MapAtlasRevision" ORDER BY "revision" DESC LIMIT 1`).Scan(&rev, &editsRaw, &createdAt)
		if err != nil {
			httpapi.OK(w, map[string]any{"revision": 0, "updatedAt": nil, "edits": emptyEdits()})
			return
		}
		var edits any
		_ = json.Unmarshal(editsRaw, &edits)
		httpapi.OK(w, map[string]any{"revision": rev, "updatedAt": httpapi.FormatISO(createdAt), "edits": edits})
	})

	r.With(authSvc.Middleware, auth.Allow(auth.IsPL7Author)).Put("/", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			BaseRevision int            `json:"baseRevision"`
			Edits        map[string]any `json:"edits"`
			Note         string         `json:"note"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Edits == nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		var currentRev int
		if err := pool.QueryRow(r.Context(), `SELECT "revision" FROM "MapAtlasRevision" ORDER BY "revision" DESC LIMIT 1`).Scan(&currentRev); err != nil && err != pgx.ErrNoRows {
			httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
			return
		}
		if currentRev != body.BaseRevision {
			httpapi.Fail(w, http.StatusConflict, "A newer map version was published", "MAP_REVISION_CONFLICT")
			return
		}
		nextRev := body.BaseRevision + 1
		editsJSON, _ := json.Marshal(body.Edits)
		u := auth.UserFromContext(r.Context())
		tx, err := pool.Begin(r.Context())
		if err != nil {
			httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
			return
		}
		defer func() { _ = tx.Rollback(r.Context()) }()
		var createdAt time.Time
		err = tx.QueryRow(r.Context(), `
			INSERT INTO "MapAtlasRevision" ("revision","edits","note","authorId","authorName","createdAt")
			VALUES ($1,$2,$3,$4,$5,now()) RETURNING "createdAt"`,
			nextRev, editsJSON, body.Note, u.ID, u.Username).Scan(&createdAt)
		if err != nil {
			if db.IsUniqueViolation(err) {
				httpapi.Fail(w, http.StatusConflict, "A newer map version was published", "MAP_REVISION_CONFLICT")
				return
			}
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to publish map revision", "INTERNAL_SERVER_ERROR")
			return
		}
		_, _ = tx.Exec(r.Context(), `DELETE FROM "MapAtlasRevision" WHERE "revision" <= $1`, nextRev-keptRevisions)
		_ = security.WriteAudit(r.Context(), tx, u.Username, "map.atlas.publish", "map", strconv.Itoa(nextRev), map[string]any{"note": body.Note})
		_ = tx.Commit(r.Context())
		httpapi.OK(w, map[string]any{"revision": nextRev, "updatedAt": httpapi.FormatISO(createdAt), "edits": body.Edits})
	})

	r.With(authSvc.Middleware, auth.Allow(auth.IsPL7Author)).Get("/history", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `SELECT "revision","note","authorName","createdAt" FROM "MapAtlasRevision" ORDER BY "revision" DESC`)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load history", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var rev int
			var note, author string
			var cr time.Time
			if rows.Scan(&rev, &note, &author, &cr) == nil {
				out = append(out, map[string]any{"revision": rev, "note": note, "authorName": author, "createdAt": httpapi.FormatISO(cr)})
			}
		}
		httpapi.OK(w, out)
	})

	r.With(authSvc.Middleware, auth.Allow(auth.IsPL7Author)).Get("/history/{revision}", func(w http.ResponseWriter, r *http.Request) {
		rev, err := strconv.Atoi(chi.URLParam(r, "revision"))
		if err != nil || rev <= 0 {
			httpapi.Fail(w, http.StatusNotFound, "Map version not found", "NOT_FOUND")
			return
		}
		var editsRaw []byte
		var cr time.Time
		if pool.QueryRow(r.Context(), `SELECT "edits","createdAt" FROM "MapAtlasRevision" WHERE "revision"=$1`, rev).Scan(&editsRaw, &cr) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Map version not found", "NOT_FOUND")
			return
		}
		var edits any
		_ = json.Unmarshal(editsRaw, &edits)
		httpapi.OK(w, map[string]any{"revision": rev, "updatedAt": httpapi.FormatISO(cr), "edits": edits})
	})
	return r
}
