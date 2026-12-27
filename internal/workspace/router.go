package workspace

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/gdrive"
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

func Router(pool *pgxpool.Pool, authSvc *auth.Service, cfgOpt ...*config.Config) http.Handler {
	var cfg *config.Config
	if len(cfgOpt) > 0 {
		cfg = cfgOpt[0]
	}
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/layouts/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		kind := chi.URLParam(r, "kind")
		eid := chi.URLParam(r, "id")
		var pubRaw []byte
		if pool.QueryRow(r.Context(), `SELECT "published" FROM "ContentLayout" WHERE "kind"=$1 AND "entityId"=$2`, kind, eid).Scan(&pubRaw) != nil || len(pubRaw) == 0 {
			httpapi.OK(w, nil)
			return
		}
		var pub any
		_ = json.Unmarshal(pubRaw, &pub)
		httpapi.OK(w, pub)
	})

	r.Get("/layouts/{kind}/{id}/draft", func(w http.ResponseWriter, r *http.Request) {
		kind := chi.URLParam(r, "kind")
		eid := chi.URLParam(r, "id")
		var draftRaw, pubRaw []byte
		var rev int
		err := pool.QueryRow(r.Context(), `SELECT "revision","draft","published" FROM "ContentLayout" WHERE "kind"=$1 AND "entityId"=$2`, kind, eid).Scan(&rev, &draftRaw, &pubRaw)
		var draft any = map[string]any{"schemaVersion": 1, "sections": []any{}}
		published := false
		if err == nil {
			_ = json.Unmarshal(draftRaw, &draft)
			published = len(pubRaw) > 0 && string(pubRaw) != "null"
		}
		httpapi.OK(w, map[string]any{"revision": rev, "draft": draft, "published": published, "progress": nil})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Put("/layouts/{kind}/{id}/draft", func(w http.ResponseWriter, r *http.Request) {
		kind := chi.URLParam(r, "kind")
		eid := chi.URLParam(r, "id")
		var body struct {
			Revision int    `json:"revision"`
			Draft    any    `json:"draft"`
			Action   string `json:"action"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		draftJSON, _ := json.Marshal(body.Draft)
		nextRev := body.Revision + 1
		var pubVal any
		if body.Action == "publish" {
			pubVal = draftJSON
		}
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "ContentLayout" ("kind","entityId","revision","draft","published","updatedAt")
			VALUES ($1,$2,$3,$4,$5,now())
			ON CONFLICT ("kind","entityId") DO UPDATE
			SET "revision"=$3,"draft"=$4,"published"=CASE WHEN $6='publish' THEN $4 WHEN $6='unpublish' THEN NULL ELSE "ContentLayout"."published" END,"updatedAt"=now()`,
			kind, eid, nextRev, draftJSON, pubVal, body.Action)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to save layout", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"revision": nextRev, "draft": body.Draft, "published": body.Action == "publish"})
	})

	r.Get("/projects/{projectId}/published", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		var pubRaw []byte
		if pool.QueryRow(r.Context(), `SELECT "published" FROM "ProjectWorkspace" WHERE "projectId"=$1`, pid).Scan(&pubRaw) != nil {
			httpapi.OK(w, []any{})
			return
		}
		var pub any
		_ = json.Unmarshal(pubRaw, &pub)
		if pub == nil {
			pub = []any{}
		}
		httpapi.OK(w, pub)
	})

	r.Get("/projects/{projectId}", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		u := auth.UserFromContext(r.Context())
		var title string
		var metaRaw []byte
		if pool.QueryRow(r.Context(), `SELECT "title","meta" FROM "Project" WHERE "id"=$1`, pid).Scan(&title, &metaRaw) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Project not found.", "WORKSPACE_ERROR")
			return
		}
		var meta map[string]any
		_ = json.Unmarshal(metaRaw, &meta)
		driveFolder := gdrive.ExtractProjectDriveMeta(meta)
		driveAvail := cfg != nil && gdrive.IsConfigured(cfg)

		var ownerID string
		var rev int
		var dataRaw, peopleRaw, teamsRaw, pubRaw []byte
		if pool.QueryRow(r.Context(), `SELECT "ownerId","revision","data","people","teams","published" FROM "ProjectWorkspace" WHERE "projectId"=$1`, pid).
			Scan(&ownerID, &rev, &dataRaw, &peopleRaw, &teamsRaw, &pubRaw) != nil {
			httpapi.OK(w, map[string]any{
				"title": title, "canActivate": u.Role != "guest" && auth.CanWriteProjects(u),
				"driveFolder": driveFolder, "driveAutoProvisionAvailable": driveAvail, "workspace": nil,
			})
			return
		}
		var data, people, teams, pub any
		_ = json.Unmarshal(dataRaw, &data)
		_ = json.Unmarshal(peopleRaw, &people)
		_ = json.Unmarshal(teamsRaw, &teams)
		_ = json.Unmarshal(pubRaw, &pub)
		role := "viewer"
		if ownerID == u.ID {
			role = "owner"
		} else if auth.CanWriteProjects(u) {
			role = "editor"
		}
		httpapi.OK(w, map[string]any{
			"title": title, "canActivate": false, "driveFolder": driveFolder, "driveAutoProvisionAvailable": driveAvail,
			"workspace": map[string]any{
				"role": role, "revision": rev, "data": data, "people": people, "teams": teams, "published": pub,
			},
		})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Post("/projects/{projectId}/drive-folder", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		if cfg == nil || !gdrive.IsConfigured(cfg) {
			httpapi.Fail(w, http.StatusServiceUnavailable, "Google Drive Service Account is not configured on the backend.", "WORKSPACE_ERROR")
			return
		}
		var title string
		var metaRaw []byte
		if pool.QueryRow(r.Context(), `SELECT "title","meta" FROM "Project" WHERE "id"=$1`, pid).Scan(&title, &metaRaw) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Project not found.", "WORKSPACE_ERROR")
			return
		}
		meta := map[string]any{}
		_ = json.Unmarshal(metaRaw, &meta)
		if existing := gdrive.ExtractProjectDriveMeta(meta); existing != nil {
			httpapi.OK(w, map[string]any{"driveFolder": existing, "created": false})
			return
		}
		folder := gdrive.EnsureProjectFolder(r.Context(), cfg, title)
		if folder == nil {
			httpapi.Fail(w, http.StatusBadGateway, "Unable to create or access the Google Drive project folder.", "WORKSPACE_ERROR")
			return
		}
		meta["drive"] = folder
		mJSON, _ := json.Marshal(meta)
		_, _ = pool.Exec(r.Context(), `UPDATE "Project" SET "meta"=$2,"updatedAt"=now() WHERE "id"=$1`, pid, mJSON)
		httpapi.OK(w, map[string]any{"driveFolder": folder, "created": true})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Post("/projects/{projectId}", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		u := auth.UserFromContext(r.Context())
		empty := []byte(`{"tasks":[],"pages":[],"reports":[],"databases":[],"diagrams":[]}`)
		_, err := pool.Exec(r.Context(), `INSERT INTO "ProjectWorkspace" ("projectId","ownerId","data","revision","updatedAt") VALUES ($1,$2,$3,0,now())`, pid, u.ID, empty)
		if err != nil {
			httpapi.Fail(w, http.StatusConflict, "Workspace already exists", "REVISION_CONFLICT")
			return
		}
		httpapi.OK(w, map[string]bool{"activated": true})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Put("/projects/{projectId}", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Revision int `json:"revision"`
			Data     any `json:"data"`
			Draft    any `json:"draft"`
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
		var rev int
		err := pool.QueryRow(r.Context(), `
			INSERT INTO "ProjectWorkspace" ("projectId","ownerId","data","revision","updatedAt")
			VALUES ($1,$2,$3,1,now())
			ON CONFLICT ("projectId") DO UPDATE SET "data"=EXCLUDED."data","revision"="ProjectWorkspace"."revision"+1,"updatedAt"=now()
			RETURNING "revision"`, pid, u.ID, dataJSON).Scan(&rev)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to save workspace", "INTERNAL_SERVER_ERROR")
			return
		}
		_, _ = pool.Exec(r.Context(), `INSERT INTO "ProjectWorkspaceRevision" ("projectId","revision","actor","action","data","createdAt") VALUES ($1,$2,$3,'Workspace updated',$4,now())`, pid, rev, u.Username, dataJSON)
		httpapi.OK(w, map[string]any{"revision": rev, "data": payload})
	})

	r.Get("/projects/{projectId}/catalog", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"resources": []any{}, "teams": []any{}, "people": []any{}, "assignees": []any{}})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Put("/projects/{projectId}/members", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		var body struct {
			Revision int `json:"revision"`
			People   any `json:"people"`
			Teams    any `json:"teams"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		pJSON, _ := json.Marshal(body.People)
		tJSON, _ := json.Marshal(body.Teams)
		var rev int
		if pool.QueryRow(r.Context(), `UPDATE "ProjectWorkspace" SET "people"=$2,"teams"=$3,"revision"="revision"+1,"updatedAt"=now() WHERE "projectId"=$1 RETURNING "revision"`, pid, pJSON, tJSON).Scan(&rev) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Workspace unavailable.", "WORKSPACE_ERROR")
			return
		}
		httpapi.OK(w, map[string]int{"revision": rev})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Post("/projects/{projectId}/reports", func(w http.ResponseWriter, r *http.Request) {
		httpapi.Fail(w, http.StatusNotImplemented, "Report generation is pending", "NOT_IMPLEMENTED")
	})

	r.Get("/projects/{projectId}/preview/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"id": chi.URLParam(r, "id"), "kind": chi.URLParam(r, "kind"), "title": "", "snapshot": nil, "publishedAt": ""})
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Post("/projects/{projectId}/publications", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		var rev int
		if pool.QueryRow(r.Context(), `UPDATE "ProjectWorkspace" SET "revision"="revision"+1,"updatedAt"=now() WHERE "projectId"=$1 RETURNING "revision"`, pid).Scan(&rev) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Workspace unavailable.", "WORKSPACE_ERROR")
			return
		}
		httpapi.OK(w, map[string]int{"revision": rev})
	})

	r.Get("/projects/{projectId}/history", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		rows, err := pool.Query(r.Context(), `SELECT "revision","actor","action","createdAt" FROM "ProjectWorkspaceRevision" WHERE "projectId"=$1 ORDER BY "revision" DESC LIMIT 50`, pid)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var rev int
			var actor, action string
			var cr time.Time
			if rows.Scan(&rev, &actor, &action, &cr) == nil {
				out = append(out, map[string]any{"revision": rev, "actor": actor, "action": action, "createdAt": httpapi.FormatISO(cr)})
			}
		}
		httpapi.OK(w, out)
	})

	r.Get("/projects/{projectId}/history/{revision}", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		rev, err := strconv.Atoi(chi.URLParam(r, "revision"))
		if err != nil || rev <= 0 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid revision", "VALIDATION_ERROR")
			return
		}
		var dataRaw []byte
		if pool.QueryRow(r.Context(), `SELECT "data" FROM "ProjectWorkspaceRevision" WHERE "projectId"=$1 AND "revision"=$2`, pid, rev).Scan(&dataRaw) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Revision not found.", "WORKSPACE_ERROR")
			return
		}
		var data any
		_ = json.Unmarshal(dataRaw, &data)
		httpapi.OK(w, data)
	})

	r.Get("/projects/{projectId}/comments", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		rows, err := pool.Query(r.Context(), `SELECT "id","projectId","author","body","createdAt" FROM "ProjectWorkspaceComment" WHERE "projectId"=$1 ORDER BY "createdAt" DESC LIMIT 100`, pid)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, p, author, body string
			var cr time.Time
			if rows.Scan(&id, &p, &author, &body, &cr) == nil {
				out = append(out, map[string]any{"id": id, "projectId": p, "author": author, "body": body, "createdAt": httpapi.FormatISO(cr)})
			}
		}
		httpapi.OK(w, out)
	})

	r.With(auth.Allow(auth.CanWriteProjects)).Post("/projects/{projectId}/comments", func(w http.ResponseWriter, r *http.Request) {
		pid := chi.URLParam(r, "projectId")
		u := auth.UserFromContext(r.Context())
		var body struct{ Body string `json:"body"` }
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Body == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Comment body required", "VALIDATION_ERROR")
			return
		}
		id := uuid.NewString()
		var cr time.Time
		if pool.QueryRow(r.Context(), `INSERT INTO "ProjectWorkspaceComment" ("id","projectId","author","body","createdAt") VALUES ($1,$2,$3,$4,now()) RETURNING "createdAt"`, id, pid, u.Username, body.Body).Scan(&cr) != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to post comment", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "projectId": pid, "author": u.Username, "body": body.Body, "createdAt": httpapi.FormatISO(cr)})
	})

	return r
}
