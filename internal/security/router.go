package security

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/httpapi"
)

func Router(pool *pgxpool.Pool, policy *Policy, defense *ActiveDefense, authMW func(http.Handler) http.Handler, allowManage func(http.Handler) http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(authMW)
	r.Use(allowManage)

	r.Get("/status", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, policy.Status())
	})

	r.Get("/events", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 50, 200)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "SecurityEvent"`).Scan(&total)
		rows, err := pool.Query(r.Context(), `
			SELECT "id","requestId","actorUsername","action","resource","severity","riskScore","decision","metadata","createdAt"
			FROM "SecurityEvent" ORDER BY "createdAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err != nil {
			httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, action, severity, decision string
			var reqID, actor, resource *string
			var risk int
			var metaRaw []byte
			var cr time.Time
			if rows.Scan(&id, &reqID, &actor, &action, &resource, &severity, &risk, &decision, &metaRaw, &cr) == nil {
				var meta any
				_ = json.Unmarshal(metaRaw, &meta)
				items = append(items, map[string]any{
					"id": id, "requestId": reqID, "actorUsername": actor, "action": action,
					"resource": resource, "severity": severity, "riskScore": risk, "decision": decision,
					"metadata": meta, "createdAt": httpapi.FormatISO(cr),
				})
			}
		}
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.Get("/blocks", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `
			SELECT "id","subjectType","subjectHash","reason","severity","expiresAt","createdAt"
			FROM "SecurityBlock" WHERE "revokedAt" IS NULL AND "expiresAt" > now() ORDER BY "createdAt" DESC LIMIT 200`)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, st, sh, reason, sev string
			var exp, cr time.Time
			if rows.Scan(&id, &st, &sh, &reason, &sev, &exp, &cr) == nil {
				out = append(out, map[string]any{"id": id, "subjectType": st, "subjectHash": sh, "reason": reason, "severity": sev, "expiresAt": httpapi.FormatISO(exp), "createdAt": httpapi.FormatISO(cr)})
			}
		}
		httpapi.OK(w, out)
	})

	r.Delete("/blocks/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		var st, sh string
		err := pool.QueryRow(r.Context(), `UPDATE "SecurityBlock" SET "revokedAt"=now() WHERE "id"=$1 RETURNING "subjectType","subjectHash"`, id).Scan(&st, &sh)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Block not found", "NOT_FOUND")
			return
		}
		defense.UnbanInMemory(BlockSubjectType(st), sh)
		httpapi.OK(w, map[string]any{"id": id, "revoked": true})
	})

	return r
}
