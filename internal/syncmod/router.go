package syncmod

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		var maxSeq *int64
		_ = pool.QueryRow(r.Context(), `SELECT MAX("sequence") FROM "SyncChange"`).Scan(&maxSeq)
		cursor := "0"
		if maxSeq != nil {
			cursor = strconv.FormatInt(*maxSeq, 10)
		}
		projects := []map[string]any{}
		if pr, err := pool.Query(r.Context(), `SELECT "id","title","status"::text,"thumbnail","shortDesc","fullDesc","archived","updatedAt" FROM "Project" ORDER BY "createdAt" ASC`); err == nil {
			for pr.Next() {
				var id, title, status, thumb, shortD, fullD string
				var arch bool
				var upd time.Time
				if pr.Scan(&id, &title, &status, &thumb, &shortD, &fullD, &arch, &upd) == nil {
					projects = append(projects, map[string]any{"id": id, "title": title, "status": status, "thumbnail": thumb, "shortDesc": shortD, "fullDesc": fullD, "archived": arch, "updatedAt": httpapi.FormatISO(upd)})
				}
			}
			pr.Close()
		}
		lore := []map[string]any{}
		if lr, err := pool.Query(r.Context(), `SELECT "id","category"::text,"name","type","thumbnail","shortDesc","fullDesc","metadata" FROM "LoreItem" ORDER BY "createdAt" ASC`); err == nil {
			for lr.Next() {
				var id, cat, name, shortD, fullD string
				var typ, thumb *string
				var metaRaw []byte
				if lr.Scan(&id, &cat, &name, &typ, &thumb, &shortD, &fullD, &metaRaw) == nil {
					var meta any
					_ = json.Unmarshal(metaRaw, &meta)
					lore = append(lore, map[string]any{"id": id, "loreCategory": cat, "name": name, "type": typ, "thumbnail": thumb, "shortDesc": shortD, "fullDesc": fullD, "metadata": meta})
				}
			}
			lr.Close()
		}
		gallery := []map[string]any{}
		if gr, err := pool.Query(r.Context(), `SELECT "id","type"::text,"title","thumbnail","mediaUrl","videoUrl","caption","uploadDate" FROM "GalleryItem" ORDER BY "uploadDate" ASC`); err == nil {
			for gr.Next() {
				var id, typ, title, thumb, capS string
				var mURL, vURL *string
				var dt time.Time
				if gr.Scan(&id, &typ, &title, &thumb, &mURL, &vURL, &capS, &dt) == nil {
					gallery = append(gallery, map[string]any{"id": id, "type": typ, "title": title, "thumbnail": thumb, "mediaUrl": mURL, "videoUrl": vURL, "caption": capS, "date": httpapi.FormatDate(dt)})
				}
			}
			gr.Close()
		}
		httpapi.OK(w, map[string]any{"cursor": cursor, "projects": projects, "lore": lore, "gallery": gallery})
	})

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
					"sequence": seqStr, "seq": seqStr, "entity": entity, "id": eid, "entityId": eid,
					"action": action, "record": record, "actorId": actorID, "createdAt": httpapi.FormatISO(cr),
				})
				lastSeq = seq
			}
		}
		httpapi.OK(w, map[string]any{
			"changes":    changes,
			"cursor":     strconv.FormatInt(lastSeq, 10),
			"nextCursor": strconv.FormatInt(lastSeq, 10),
			"hasMore":    len(changes) == limit,
		})
	})

	r.Post("/push", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var body struct {
			ClientID string `json:"clientId"`
			Changes  []struct {
				OpID         string  `json:"opId"`
				Entity       string  `json:"entity"`
				ID           string  `json:"id"`
				Action       string  `json:"action"`
				BaseSequence *string `json:"baseSequence"`
				Record       any     `json:"record"`
			} `json:"changes"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.ClientID == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		applied := []map[string]any{}
		conflicts := []map[string]any{}
		rejected := []map[string]any{}
		for _, ch := range body.Changes {
			var priorSeq int64
			var priorRec []byte
			if pool.QueryRow(r.Context(), `SELECT "sequence","record" FROM "SyncChange" WHERE "operationId"=$1`, ch.OpID).Scan(&priorSeq, &priorRec) == nil {
				var rec any
				_ = json.Unmarshal(priorRec, &rec)
				applied = append(applied, map[string]any{"opId": ch.OpID, "entity": ch.Entity, "id": ch.ID, "sequence": strconv.FormatInt(priorSeq, 10), "record": rec})
				continue
			}
			allowed := (ch.Entity == "project" && auth.CanWriteProjects(u)) ||
				(ch.Entity == "gallery" && auth.CanWriteGallery(u)) ||
				(ch.Entity == "lore" && u.Level >= 3)
			if !allowed {
				rejected = append(rejected, map[string]any{"opId": ch.OpID, "reason": "REJECTED", "message": "Permission denied for this entity."})
				continue
			}
			var latestSeq int64
			var latestRec []byte
			hasLatest := pool.QueryRow(r.Context(), `SELECT "sequence","record" FROM "SyncChange" WHERE "entity"=$1::"SyncEntity" AND "entityId"=$2 ORDER BY "sequence" DESC LIMIT 1`, ch.Entity, ch.ID).Scan(&latestSeq, &latestRec) == nil
			if hasLatest && (ch.BaseSequence == nil || func() bool { b, _ := strconv.ParseInt(*ch.BaseSequence, 10, 64); return b < latestSeq }()) {
				var rec any
				_ = json.Unmarshal(latestRec, &rec)
				conflicts = append(conflicts, map[string]any{"opId": ch.OpID, "entity": ch.Entity, "id": ch.ID, "serverSequence": strconv.FormatInt(latestSeq, 10), "serverRecord": rec})
				continue
			}
			recJSON, _ := json.Marshal(ch.Record)
			opID := ch.OpID
			if opID == "" {
				opID = uuid.NewString()
			}
			var newSeq int64
			err := pool.QueryRow(r.Context(), `
				INSERT INTO "SyncChange" ("operationId","clientId","entity","entityId","action","record","actorId","createdAt")
				VALUES ($1,$2,$3::"SyncEntity",$4,$5::"SyncAction",$6,$7,now()) RETURNING "sequence"`,
				opID, body.ClientID, ch.Entity, ch.ID, ch.Action, recJSON, u.ID).Scan(&newSeq)
			if err != nil {
				rejected = append(rejected, map[string]any{"opId": ch.OpID, "reason": "REJECTED", "message": err.Error()})
				continue
			}
			applied = append(applied, map[string]any{"opId": ch.OpID, "entity": ch.Entity, "id": ch.ID, "sequence": strconv.FormatInt(newSeq, 10), "record": ch.Record})
		}
		httpapi.OK(w, map[string]any{"applied": applied, "conflicts": conflicts, "rejected": rejected})
	})

	return r
}
