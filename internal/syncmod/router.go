package syncmod

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/changes", func(w http.ResponseWriter, r *http.Request) {
		var after int64
		if raw := r.URL.Query().Get("cursor"); raw != "" {
			after, _ = strconv.ParseInt(raw, 10, 64)
		} else if raw := r.URL.Query().Get("after"); raw != "" {
			after, _ = strconv.ParseInt(raw, 10, 64)
		}
		limit := 200
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
				limit = n
			}
		}
		rows, err := pool.Query(r.Context(), `
			SELECT "sequence","entity"::text,"entityId","action"::text,"record","actorId","createdAt"
			FROM "SyncChange" WHERE "sequence" > $1 ORDER BY "sequence" ASC LIMIT $2`, after, limit)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load sync changes", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		changes := []map[string]any{}
		lastSeq := after
		for rows.Next() {
			var seq int64
			var entity, eid, action string
			var actorID *string
			var recordRaw []byte
			var cr time.Time
			if rows.Scan(&seq, &entity, &eid, &action, &recordRaw, &actorID, &cr) == nil {
				var record any
				if len(recordRaw) > 0 {
					_ = json.Unmarshal(recordRaw, &record)
				}
				seqStr := strconv.FormatInt(seq, 10)
				changes = append(changes, map[string]any{
					"sequence": seqStr, "seq": seqStr, "entity": entity, "entityId": eid,
					"action": action, "record": record, "actorId": actorID, "createdAt": httpapi.FormatISO(cr),
				})
				lastSeq = seq
			}
		}
		httpapi.OK(w, map[string]any{
			"changes": changes,
			"cursor":  strconv.FormatInt(lastSeq, 10),
			"hasMore": len(changes) == limit,
		})
	})

	return r
}
