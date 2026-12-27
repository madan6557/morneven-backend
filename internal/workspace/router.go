package workspace

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

type TaskNode struct {
	ID       string     `json:"id"`
	Status   string     `json:"status"`
	Archived bool       `json:"archived"`
	Children []TaskNode `json:"children"`
}

// ComputeProgress counts active leaf tasks only, matching src/modules/workspace/contracts.ts.
func ComputeProgress(tasks []TaskNode) int {
	total, done := countLeaves(tasks)
	if total == 0 {
		return 0
	}
	return (done * 100) / total
}

func countLeaves(tasks []TaskNode) (total, done int) {
	for _, t := range tasks {
		if t.Archived {
			continue
		}
		activeChildren := make([]TaskNode, 0, len(t.Children))
		for _, c := range t.Children {
			if !c.Archived {
				activeChildren = append(activeChildren, c)
			}
		}
		if len(activeChildren) > 0 {
			ct, cd := countLeaves(activeChildren)
			total += ct
			done += cd
			continue
		}
		total++
		if t.Status == "done" || t.Status == "completed" {
			done++
		}
	}
	return total, done
}

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/projects/{projectId}", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		var dataRaw, pubRaw []byte
		var rev int
		var upd time.Time
		err := pool.QueryRow(r.Context(), `
			SELECT "data","published","revision","updatedAt" FROM "ProjectWorkspace" WHERE "projectId"=$1`, pid).
			Scan(&dataRaw, &pubRaw, &rev, &upd)
		if err != nil {
			httpapi.OK(w, map[string]any{"projectId": pid, "revision": 0, "data": nil, "published": nil, "updatedAt": nil})
			return
		}
		var data, pub any
		_ = json.Unmarshal(dataRaw, &data)
		_ = json.Unmarshal(pubRaw, &pub)
		httpapi.OK(w, map[string]any{"projectId": pid, "revision": rev, "data": data, "published": pub, "updatedAt": httpapi.FormatISO(upd)})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Put("/projects/{projectId}", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Data      any  `json:"data"`
			Draft     any  `json:"draft"`
			Published any  `json:"published"`
			Publish   bool `json:"publish"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		payload := body.Data
		if payload == nil {
			payload = body.Draft
		}
		dataJSON, _ := json.Marshal(payload)
		pubJSON := dataJSON
		if !body.Publish && body.Published != nil {
			pubJSON, _ = json.Marshal(body.Published)
		}
		var rev int
		var upd time.Time
		err := pool.QueryRow(r.Context(), `
			INSERT INTO "ProjectWorkspace" ("projectId","ownerId","data","published","revision","updatedAt")
			VALUES ($1,$2,$3,$4,1,now())
			ON CONFLICT ("projectId") DO UPDATE
			SET "data"=EXCLUDED."data","published"=CASE WHEN $5 THEN EXCLUDED."data" ELSE "ProjectWorkspace"."published" END,"revision"="ProjectWorkspace"."revision"+1,"updatedAt"=now()
			RETURNING "revision","updatedAt"`, pid, u.ID, dataJSON, pubJSON, body.Publish).Scan(&rev, &upd)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to save workspace", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"projectId": pid, "revision": rev, "updatedAt": httpapi.FormatISO(upd)})
	})

	r.Get("/layouts/{kind}/{entityId}", func(w http.ResponseWriter, r *http.Request) {
		kind := chi.URLParam(r, "kind")
		eid := chi.URLParam(r, "entityId")
		var draftRaw, pubRaw []byte
		var upd time.Time
		err := pool.QueryRow(r.Context(), `SELECT "draft","published","updatedAt" FROM "ContentLayout" WHERE "kind"=$1 AND "entityId"=$2`, kind, eid).
			Scan(&draftRaw, &pubRaw, &upd)
		if err != nil {
			httpapi.OK(w, map[string]any{"kind": kind, "entityId": eid, "draft": nil, "published": nil})
			return
		}
		var draft, pub any
		_ = json.Unmarshal(draftRaw, &draft)
		_ = json.Unmarshal(pubRaw, &pub)
		httpapi.OK(w, map[string]any{"kind": kind, "entityId": eid, "draft": draft, "published": pub, "updatedAt": httpapi.FormatISO(upd)})
	})

	r.With(auth.Allow(auth.IsPL7Author)).Put("/layouts/{kind}/{entityId}", func(w http.ResponseWriter, r *http.Request) {
		kind := chi.URLParam(r, "kind")
		eid := chi.URLParam(r, "entityId")
		var body struct {
			Draft   any  `json:"draft"`
			Publish bool `json:"publish"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		draftJSON, _ := json.Marshal(body.Draft)
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "ContentLayout" ("kind","entityId","draft","published","updatedAt")
			VALUES ($1,$2,$3,$4,now())
			ON CONFLICT ("kind","entityId") DO UPDATE
			SET "draft"=EXCLUDED."draft","published"=CASE WHEN $5 THEN EXCLUDED."draft" ELSE "ContentLayout"."published" END,"updatedAt"=now()`,
			kind, eid, draftJSON, draftJSON, body.Publish)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to save layout", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"kind": kind, "entityId": eid, "saved": true})
	})

	return r
}
