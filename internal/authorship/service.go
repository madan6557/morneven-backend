package authorship

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

type Key struct {
	EntityType string `json:"entityType"`
	EntityID   string `json:"entityId"`
}

func layoutKind(entityType string) string {
	switch entityType {
	case "technology":
		return "tech"
	case "news":
		return "news"
	case "character":
		return "characters"
	case "place":
		return "places"
	case "creature":
		return "creatures"
	case "event":
		return "events"
	default:
		return entityType
	}
}

func keyID(k Key) string {
	return k.EntityType + ":" + k.EntityID
}

type RevisionInfo struct {
	OpID     *string
	Title    string
	Revision string
}

// AssignExistingContent ensures existing unreviewed records get a verified owner record on startup.
func AssignExistingContent(ctx context.Context, pool *pgxpool.Pool, ownerUsername string) error {
	var ownerID string
	if err := pool.QueryRow(ctx, `SELECT "id" FROM "User" WHERE lower("username") = lower($1) LIMIT 1`, ownerUsername).Scan(&ownerID); err != nil {
		return nil // Owner not seeded yet.
	}
	_, _ = pool.Exec(ctx, `UPDATE "Project" SET "creatorId"=$1 WHERE "creatorId" IS NULL`, ownerID)
	_, _ = pool.Exec(ctx, `UPDATE "LoreItem" SET "creatorId"=$1 WHERE "creatorId" IS NULL`, ownerID)
	return nil
}

// MarkAIPlaceholder marks delegated bot creations/updates as requiring review.
func MarkAIPlaceholder(ctx context.Context, pool *pgxpool.Pool, k Key) error {
	revs, err := ReadContentRevisions(ctx, pool, []Key{k})
	if err != nil {
		return err
	}
	rev, ok := revs[keyID(k)]
	if !ok {
		return nil
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO "ContentAuthorship" ("entityType","entityId","placeholderRevision","reviewStatus","updatedAt")
		VALUES ($1,$2,$3,'ai-placeholder',now())
		ON CONFLICT ("entityType","entityId") DO UPDATE
		SET "placeholderRevision"=EXCLUDED."placeholderRevision", "reviewStatus"='ai-placeholder', "updatedAt"=now()`,
		k.EntityType, k.EntityID, rev.Revision,
	)
	return err
}

func ReadContentRevisions(ctx context.Context, pool *pgxpool.Pool, keys []Key) (map[string]RevisionInfo, error) {
	out := make(map[string]RevisionInfo, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	var projIDs, galIDs, newsIDs []string
	var loreKeys []Key
	for _, k := range keys {
		switch k.EntityType {
		case "project":
			projIDs = append(projIDs, k.EntityID)
		case "gallery":
			galIDs = append(galIDs, k.EntityID)
		case "news":
			newsIDs = append(newsIDs, k.EntityID)
		default:
			loreKeys = append(loreKeys, k)
		}
	}

	layouts := map[string]any{}
	if rows, err := pool.Query(ctx, `SELECT "kind","entityId","published" FROM "ContentLayout"`); err == nil {
		for rows.Next() {
			var kind, eid string
			var pub []byte
			if rows.Scan(&kind, &eid, &pub) == nil {
				var parsed any
				if len(pub) > 0 {
					_ = json.Unmarshal(pub, &parsed)
				}
				layouts[kind+":"+eid] = parsed
			}
		}
		rows.Close()
	}

	add := func(k Key, opID *string, title string, content map[string]any, loreDocs []any) {
		layout := layouts[layoutKind(k.EntityType)+":"+k.EntityID]
		var payload []any
		if loreDocs != nil {
			payload = []any{opID, content, loreDocs, layout}
		} else {
			payload = []any{opID, content, layout}
		}
		rev, err := RevisionHash(payload)
		if err != nil {
			return
		}
		out[keyID(k)] = RevisionInfo{OpID: opID, Title: title, Revision: rev}
	}

	if len(projIDs) > 0 {
		rows, err := pool.Query(ctx, `SELECT "id","creatorId","title","thumbnail","shortDesc","fullDesc","docs","meta","contributor" FROM "Project" WHERE "id"=ANY($1)`, projIDs)
		if err == nil {
			type pRec struct {
				id, title, thumb, shortD, fullD string
				creatorID, contrib              *string
				docs, meta                      []byte
			}
			var ps []pRec
			for rows.Next() {
				var p pRec
				if rows.Scan(&p.id, &p.creatorID, &p.title, &p.thumb, &p.shortD, &p.fullD, &p.docs, &p.meta, &p.contrib) == nil {
					ps = append(ps, p)
				}
			}
			rows.Close()
			patchMap := map[string][]any{}
			if pr, pErr := pool.Query(ctx, `SELECT "projectId","patchDate","version","notes" FROM "ProjectPatch" WHERE "projectId"=ANY($1) ORDER BY "patchDate" ASC, "version" ASC, "notes" ASC`, projIDs); pErr == nil {
				for pr.Next() {
					var pid, ver, notes string
					var pd time.Time
					if pr.Scan(&pid, &pd, &ver, &notes) == nil {
						patchMap[pid] = append(patchMap[pid], map[string]any{"patchDate": pd, "version": ver, "notes": notes})
					}
				}
				pr.Close()
			}
			wsMap := map[string]any{}
			if wr, wErr := pool.Query(ctx, `SELECT "projectId","published" FROM "ProjectWorkspace" WHERE "projectId"=ANY($1)`, projIDs); wErr == nil {
				for wr.Next() {
					var pid string
					var pub []byte
					if wr.Scan(&pid, &pub) == nil {
						var parsed any
						_ = json.Unmarshal(pub, &parsed)
						wsMap[pid] = map[string]any{"published": parsed}
					}
				}
				wr.Close()
			}
			for _, p := range ps {
				var docs, meta any
				_ = json.Unmarshal(p.docs, &docs)
				if len(p.meta) > 0 {
					_ = json.Unmarshal(p.meta, &meta)
				}
				patches := patchMap[p.id]
				if patches == nil {
					patches = []any{}
				}
				add(Key{EntityType: "project", EntityID: p.id}, p.creatorID, p.title, map[string]any{
					"title": p.title, "thumbnail": p.thumb, "shortDesc": p.shortD, "fullDesc": p.fullD,
					"docs": docs, "meta": meta, "contributor": p.contrib, "patches": patches, "workspace": wsMap[p.id],
				}, nil)
			}
		}
	}

	if len(galIDs) > 0 {
		rows, err := pool.Query(ctx, `SELECT "id","uploadedBy","type"::text,"title","thumbnail","mediaUrl","videoUrl","caption" FROM "GalleryItem" WHERE "id"=ANY($1)`, galIDs)
		if err == nil {
			type gRec struct {
				id, upBy, typ, title, thumb, caption string
				mediaURL, videoURL                   *string
			}
			var gs []gRec
			for rows.Next() {
				var g gRec
				if rows.Scan(&g.id, &g.upBy, &g.typ, &g.title, &g.thumb, &g.mediaURL, &g.videoURL, &g.caption) == nil {
					gs = append(gs, g)
				}
			}
			rows.Close()
			tagMap := map[string][]any{}
			if tr, tErr := pool.Query(ctx, `SELECT "galleryItemId","tag" FROM "GalleryTag" WHERE "galleryItemId"=ANY($1) ORDER BY "tag" ASC`, galIDs); tErr == nil {
				for tr.Next() {
					var gid, tag string
					if tr.Scan(&gid, &tag) == nil {
						tagMap[gid] = append(tagMap[gid], map[string]any{"tag": tag})
					}
				}
				tr.Close()
			}
			for _, g := range gs {
				tags := tagMap[g.id]
				if tags == nil {
					tags = []any{}
				}
				op := g.upBy
				add(Key{EntityType: "gallery", EntityID: g.id}, &op, g.title, map[string]any{
					"type": g.typ, "title": g.title, "thumbnail": g.thumb, "mediaUrl": g.mediaURL, "videoUrl": g.videoURL, "caption": g.caption, "tags": tags,
				}, nil)
			}
		}
	}

	if len(newsIDs) > 0 {
		rows, err := pool.Query(ctx, `SELECT "id","authorId","text","body","thumbnail","hasDetail" FROM "News" WHERE "id"=ANY($1)`, newsIDs)
		if err == nil {
			type nRec struct {
				id, authorID, text string
				body, thumb        *string
				hasDetail          bool
			}
			var ns []nRec
			for rows.Next() {
				var n nRec
				if rows.Scan(&n.id, &n.authorID, &n.text, &n.body, &n.thumb, &n.hasDetail) == nil {
					ns = append(ns, n)
				}
			}
			rows.Close()
			attMap := map[string][]any{}
			if ar, aErr := pool.Query(ctx, `SELECT "newsId","url","caption","type"::text FROM "NewsAttachment" WHERE "newsId"=ANY($1) ORDER BY "url" ASC, "type" ASC, "caption" ASC`, newsIDs); aErr == nil {
				for ar.Next() {
					var nid, url, typ string
					var capS *string
					if ar.Scan(&nid, &url, &capS, &typ) == nil {
						attMap[nid] = append(attMap[nid], map[string]any{"url": url, "caption": capS, "type": typ})
					}
				}
				ar.Close()
			}
			for _, n := range ns {
				atts := attMap[n.id]
				if atts == nil {
					atts = []any{}
				}
				title := n.text
				if len(title) > 160 {
					title = title[:160]
				}
				op := n.authorID
				add(Key{EntityType: "news", EntityID: n.id}, &op, title, map[string]any{
					"text": n.text, "body": n.body, "thumbnail": n.thumb, "hasDetail": n.hasDetail, "attachments": atts,
				}, nil)
			}
		}
	}

	if len(loreKeys) > 0 {
		ids := make([]string, 0, len(loreKeys))
		want := make(map[string]bool, len(loreKeys))
		for _, k := range loreKeys {
			ids = append(ids, k.EntityID)
			want[keyID(k)] = true
		}
		rows, err := pool.Query(ctx, `SELECT "id","category"::text,"creatorId","name","type","thumbnail","shortDesc","fullDesc","metadata" FROM "LoreItem" WHERE "id"=ANY($1)`, ids)
		if err == nil {
			type lRec struct {
				id, cat, name, shortD, fullD string
				creatorID, typ, thumb        *string
				meta                         []byte
			}
			var ls []lRec
			for rows.Next() {
				var l lRec
				if rows.Scan(&l.id, &l.cat, &l.creatorID, &l.name, &l.typ, &l.thumb, &l.shortD, &l.fullD, &l.meta) == nil && want[l.cat+":"+l.id] {
					ls = append(ls, l)
				}
			}
			rows.Close()
			docMap := map[string][]any{}
			if dr, dErr := pool.Query(ctx, `SELECT "entityType"::text,"entityId","url","thumbnail","caption","type"::text,"date" FROM "EntityDoc" WHERE "entityId"=ANY($1) ORDER BY "url" ASC, "type" ASC, "caption" ASC, "thumbnail" ASC, "date" ASC`, ids); dErr == nil {
				for dr.Next() {
					var et, eid, url, typ string
					var th, cp, dt *string
					if dr.Scan(&et, &eid, &url, &th, &cp, &typ, &dt) == nil {
						docMap[et+":"+eid] = append(docMap[et+":"+eid], map[string]any{"url": url, "thumbnail": th, "caption": cp, "type": typ, "date": dt})
					}
				}
				dr.Close()
			}
			for _, l := range ls {
				var meta any
				if len(l.meta) > 0 {
					_ = json.Unmarshal(l.meta, &meta)
				}
				docs := docMap[l.cat+":"+l.id]
				if docs == nil {
					docs = []any{}
				}
				add(Key{EntityType: l.cat, EntityID: l.id}, l.creatorID, l.name, map[string]any{
					"category": l.cat, "name": l.name, "type": l.typ, "thumbnail": l.thumb, "shortDesc": l.shortD, "fullDesc": l.fullD, "metadata": meta,
				}, docs)
			}
		}
	}

	return out, nil
}

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)
	r.Get("/{entityType}/{entityId}", func(w http.ResponseWriter, r *http.Request) {
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		var status, evidence, note *string
		var reviewedByID *string
		var reviewedAt *time.Time
		var placeholderRev, reviewRev *string
		err := pool.QueryRow(r.Context(), `
			SELECT "placeholderRevision","reviewRevision","reviewStatus","evidence","reviewedById","reviewedAt","reviewNote"
			FROM "ContentAuthorship" WHERE "entityType"=$1 AND "entityId"=$2`, et, eid).Scan(
			&placeholderRev, &reviewRev, &status, &evidence, &reviewedByID, &reviewedAt, &note)
		revStatus := "unverified"
		if err == nil && status != nil {
			revStatus = *status
		}
		out := map[string]any{
			"entityType":   et,
			"entityId":     eid,
			"reviewStatus": revStatus,
		}
		if evidence != nil {
			out["evidence"] = *evidence
		}
		if note != nil {
			out["reviewNote"] = *note
		}
		if reviewedAt != nil {
			out["reviewedAt"] = httpapi.FormatISO(*reviewedAt)
		}
		httpapi.OK(w, out)
	})
	r.With(auth.Allow(auth.IsPL7Author)).Get("/queue", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 24, 100)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ContentAuthorship"`).Scan(&total)
		rows, err := pool.Query(r.Context(), `
			SELECT "entityType","entityId","reviewStatus","evidence","reviewNote","updatedAt"
			FROM "ContentAuthorship" ORDER BY "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load authorship queue", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var et, eid, rs string
			var ev, rn *string
			var upd time.Time
			if rows.Scan(&et, &eid, &rs, &ev, &rn, &upd) == nil {
				items = append(items, map[string]any{"entityType": et, "entityId": eid, "reviewStatus": rs, "evidence": ev, "reviewNote": rn, "updatedAt": httpapi.FormatISO(upd)})
			}
		}
		sort.SliceStable(items, func(i, j int) bool { return false })
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})
	r.Get("/queue/{entityType}/{entityId}", func(w http.ResponseWriter, r *http.Request) {
		viewer := auth.UserFromContext(r.Context())
		if viewer == nil || viewer.Role == "guest" || !auth.CanModerateDiscussion(viewer) {
			httpapi.Fail(w, http.StatusForbidden, "Moderator PL6 or PL7 required", "FORBIDDEN")
			return
		}
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		revs, _ := ReadContentRevisions(r.Context(), pool, []Key{{EntityType: et, EntityID: eid}})
		info, ok := revs[et+":"+eid]
		if !ok || info.OpID == nil || *info.OpID == viewer.ID {
			httpapi.Fail(w, http.StatusNotFound, "Submission not found", "NOT_FOUND")
			return
		}
		var status, ev *string
		var upd time.Time
		if pool.QueryRow(r.Context(), `SELECT "reviewStatus","evidence","updatedAt" FROM "ContentAuthorship" WHERE "entityType"=$1 AND "entityId"=$2`, et, eid).Scan(&status, &ev, &upd) != nil || status == nil || *status != "pending-review" || ev == nil {
			httpapi.Fail(w, http.StatusNotFound, "Submission not found", "NOT_FOUND")
			return
		}
		var opUsername string
		if pool.QueryRow(r.Context(), `SELECT "username" FROM "User" WHERE "id"=$1`, *info.OpID).Scan(&opUsername) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Submission not found", "NOT_FOUND")
			return
		}
		httpapi.OK(w, map[string]any{
			"entityType": et, "entityId": eid, "title": info.Title,
			"opUsername": opUsername, "submittedAt": httpapi.FormatISO(upd),
			"revision": info.Revision, "submissionVersion": info.Revision, "evidence": *ev,
		})
	})
	r.Post("/{entityType}/{entityId}/placeholder", func(w http.ResponseWriter, r *http.Request) {
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		viewer := auth.UserFromContext(r.Context())
		revs, _ := ReadContentRevisions(r.Context(), pool, []Key{{EntityType: et, EntityID: eid}})
		info, ok := revs[et+":"+eid]
		if !ok {
			httpapi.Fail(w, http.StatusNotFound, "Content not found", "NOT_FOUND")
			return
		}
		if info.OpID == nil || viewer == nil || viewer.Role == "guest" || *info.OpID != viewer.ID {
			httpapi.Fail(w, http.StatusForbidden, "Only the recorded OP can mark this item", "CONTENT_OP_REQUIRED")
			return
		}
		if err := MarkAIPlaceholder(r.Context(), pool, Key{EntityType: et, EntityID: eid}); err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to update authorship", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"status": "ai-placeholder"})
	})
	r.Post("/{entityType}/{entityId}/submit", func(w http.ResponseWriter, r *http.Request) {
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		viewer := auth.UserFromContext(r.Context())
		var body struct {
			Revision string `json:"revision"`
			Evidence string `json:"evidence"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.Evidence) < 10 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Evidence is required", "VALIDATION_ERROR")
			return
		}
		revs, _ := ReadContentRevisions(r.Context(), pool, []Key{{EntityType: et, EntityID: eid}})
		info, ok := revs[et+":"+eid]
		if !ok {
			httpapi.Fail(w, http.StatusNotFound, "Content not found", "NOT_FOUND")
			return
		}
		if info.OpID == nil || viewer == nil || viewer.Role == "guest" || *info.OpID != viewer.ID {
			httpapi.Fail(w, http.StatusForbidden, "Only the recorded OP can submit this item", "CONTENT_OP_REQUIRED")
			return
		}
		if body.Revision != "" && body.Revision != info.Revision {
			httpapi.Fail(w, http.StatusConflict, "Content changed; reload and retry", "CONTENT_REVISION_CONFLICT")
			return
		}
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "ContentAuthorship" ("entityType","entityId","reviewRevision","reviewStatus","evidence","reviewedById","reviewedAt","reviewNote","updatedAt")
			VALUES ($1,$2,$3,'pending-review',$4,NULL,NULL,NULL,now())
			ON CONFLICT ("entityType","entityId") DO UPDATE
			SET "reviewRevision"=EXCLUDED."reviewRevision","reviewStatus"='pending-review',"evidence"=EXCLUDED."evidence","reviewedById"=NULL,"reviewedAt"=NULL,"reviewNote"=NULL,"updatedAt"=now()`,
			et, eid, info.Revision, body.Evidence)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to submit authorship", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"status": "pending-review"})
	})
	r.Post("/{entityType}/{entityId}/attribute", func(w http.ResponseWriter, r *http.Request) {
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		viewer := auth.UserFromContext(r.Context())
		if viewer == nil || viewer.Role == "guest" || !auth.CanModerateDiscussion(viewer) {
			httpapi.Fail(w, http.StatusForbidden, "Moderator PL6 or PL7 required", "FORBIDDEN")
			return
		}
		var body struct {
			Username string `json:"username"`
			Note     string `json:"note"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Username == "" || len(body.Note) < 10 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Username and note required", "VALIDATION_ERROR")
			return
		}
		revs, _ := ReadContentRevisions(r.Context(), pool, []Key{{EntityType: et, EntityID: eid}})
		info, ok := revs[et+":"+eid]
		if !ok {
			httpapi.Fail(w, http.StatusNotFound, "Content not found", "NOT_FOUND")
			return
		}
		if info.OpID != nil {
			httpapi.Fail(w, http.StatusConflict, "OP is already recorded", "OP_ALREADY_RECORDED")
			return
		}
		var authorID string
		if pool.QueryRow(r.Context(), `SELECT "id" FROM "User" WHERE lower("username")=lower($1) AND "id"<>$2 AND "isBot"=false AND "accountStatus"='active' AND "role"<>'guest' LIMIT 1`, body.Username, viewer.ID).Scan(&authorID) != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Active OP account not found", "OP_NOT_FOUND")
			return
		}
		if et == "project" {
			_, _ = pool.Exec(r.Context(), `UPDATE "Project" SET "creatorId"=$1 WHERE "id"=$2`, authorID, eid)
		} else if et != "gallery" && et != "news" {
			_, _ = pool.Exec(r.Context(), `UPDATE "LoreItem" SET "creatorId"=$1 WHERE "id"=$2 AND "category"=$3::"EntityType"`, authorID, eid, et)
		}
		httpapi.OK(w, map[string]any{"attributed": true})
	})
	r.With(auth.Allow(auth.IsPL7Author)).Post("/{entityType}/{entityId}/review", func(w http.ResponseWriter, r *http.Request) {
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		var body struct {
			ReviewStatus string  `json:"reviewStatus"`
			Evidence     *string `json:"evidence"`
			ReviewNote   *string `json:"reviewNote"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		u := auth.UserFromContext(r.Context())
		revs, _ := ReadContentRevisions(r.Context(), pool, []Key{{EntityType: et, EntityID: eid}})
		revStr := ""
		if info, ok := revs[et+":"+eid]; ok {
			revStr = info.Revision
		}
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "ContentAuthorship" ("entityType","entityId","reviewRevision","reviewStatus","evidence","reviewedById","reviewedAt","reviewNote","updatedAt")
			VALUES ($1,$2,$3,$4,$5,$6,now(),$7,now())
			ON CONFLICT ("entityType","entityId") DO UPDATE
			SET "reviewRevision"=EXCLUDED."reviewRevision","reviewStatus"=EXCLUDED."reviewStatus","evidence"=EXCLUDED."evidence","reviewedById"=EXCLUDED."reviewedById","reviewedAt"=now(),"reviewNote"=EXCLUDED."reviewNote","updatedAt"=now()`,
			et, eid, revStr, body.ReviewStatus, body.Evidence, u.ID, body.ReviewNote)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to update authorship", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"entityType": et, "entityId": eid, "reviewStatus": body.ReviewStatus})
	})
	return r
}
