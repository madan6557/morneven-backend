package memberbots

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

func SecretDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func IssueSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func OwnedRouter(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		rows, err := pool.Query(r.Context(), `
			SELECT b."id",b."name",b."description",b."active",b."allowMemberChat",b."allowContent",c."lastSeenAt",b."createdAt"
			FROM "MemberBot" b LEFT JOIN "MemberBotConnection" c ON c."botId"=b."id"
			WHERE b."ownerId"=$1 ORDER BY b."createdAt" DESC`, u.ID)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, desc string
			var active, memberChat, content bool
			var lastSeen *time.Time
			var cr time.Time
			if rows.Scan(&id, &name, &desc, &active, &memberChat, &content, &lastSeen, &cr) == nil {
				conn := lastSeen != nil && time.Since(*lastSeen) < 45*time.Second
				out = append(out, map[string]any{
					"id": id, "name": name, "description": desc, "active": active,
					"allowMemberChat": memberChat, "allowContent": content,
					"connected": conn, "lastSeenAt": httpapi.FormatISOPtr(lastSeen), "createdAt": httpapi.FormatISO(cr),
				})
			}
		}
		httpapi.OK(w, out)
	})

	r.Get("/directory", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `
			SELECT b."id",b."name",b."description",u."username"
			FROM "MemberBot" b LEFT JOIN "User" u ON u."id"=b."accountId"
			WHERE b."active"=true AND b."allowMemberChat"=true ORDER BY b."name" ASC`)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, desc string
			var uname *string
			if rows.Scan(&id, &name, &desc, &uname) == nil {
				out = append(out, map[string]any{"id": id, "name": name, "description": desc, "username": uname})
			}
		}
		httpapi.OK(w, out)
	})

	r.Get("/overview", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var total, active int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*), COUNT(*) FILTER (WHERE "active"=true) FROM "MemberBot" WHERE "ownerId"=$1`, u.ID).Scan(&total, &active)
		httpapi.OK(w, map[string]any{"total": total, "active": active})
	})

	r.Post("/", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u.Role == "guest" {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		var body struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Name is required", "VALIDATION_ERROR")
			return
		}
		id := uuid.NewString()
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "MemberBot" ("id","ownerId","name","description","active","allowMemberChat","allowContent","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,true,false,false,now(),now())`, id, u.ID, body.Name, body.Description)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to create bot", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "name": body.Name, "description": body.Description, "active": true})
	})

	r.Put("/{id}/active", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Active bool `json:"active"`
		}
		_ = httpapi.DecodeJSON(r, &body)
		tag, _ := pool.Exec(r.Context(), `UPDATE "MemberBot" SET "active"=$3,"updatedAt"=now() WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID, body.Active)
		if tag.RowsAffected() == 0 {
			httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
			return
		}
		httpapi.OK(w, map[string]any{"id": id, "active": body.Active})
	})

	return r
}

func RuntimeRouter(pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()
	r.Post("/pair", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Code string `json:"code"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Code == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Pairing code required", "VALIDATION_ERROR")
			return
		}
		httpapi.Fail(w, http.StatusNotFound, "Invalid or expired pairing code", "NOT_FOUND")
	})
	r.Post("/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Missing runtime token", "UNAUTHORIZED")
			return
		}
		digest := SecretDigest(tok)
		_, _ = pool.Exec(r.Context(), `UPDATE "MemberBotConnection" SET "lastSeenAt"=now() WHERE "tokenDigest"=$1`, digest)
		httpapi.OK(w, map[string]any{"ok": true, "serverTime": httpapi.FormatISO(time.Now())})
	})
	r.Get("/config", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Missing runtime token", "UNAUTHORIZED")
			return
		}
		httpapi.OK(w, map[string]any{"active": true, "leaseMs": 120000})
	})
	r.Post("/jobs/claim", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Missing runtime token", "UNAUTHORIZED")
			return
		}
		httpapi.OK(w, map[string]any{"job": nil})
	})
	return r
}
