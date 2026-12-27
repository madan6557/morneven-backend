package lore

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/lorecontract"
	"morneven.com/backend/internal/security"
)

type Service struct {
	Pool *pgxpool.Pool
	Auth *auth.Service
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service) *Service {
	return &Service{Pool: pool, Auth: authSvc}
}

func categoryToEntity(cat string) string {
	switch cat {
	case "characters":
		return "character"
	case "places":
		return "place"
	case "technology":
		return "technology"
	case "creatures":
		return "creature"
	case "events":
		return "event"
	case "other", "others":
		return "other"
	default:
		return ""
	}
}

var mentionRe = regexp.MustCompile(`@([\w.-]+)`)

func extractMentions(text string) []map[string]any {
	matches := mentionRe.FindAllStringSubmatchIndex(text, -1)
	out := make([]map[string]any, 0, len(matches))
	for _, m := range matches {
		out = append(out, map[string]any{"username": text[m[2]:m[3]], "start": m[0], "end": m[1]})
	}
	return out
}

func LoadDocs(ctx context.Context, pool *pgxpool.Pool, entityIDs []string) map[string][]map[string]any {
	out := make(map[string][]map[string]any, len(entityIDs))
	if len(entityIDs) == 0 {
		return out
	}
	rows, err := pool.Query(ctx, `SELECT "entityType"::text,"entityId","type"::text,"url","thumbnail","caption","date" FROM "EntityDoc" WHERE "entityId"=ANY($1)`, entityIDs)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var et, eid, typ, url string
		var th, cp, dt *string
		if rows.Scan(&et, &eid, &typ, &url, &th, &cp, &dt) == nil {
			thumb := ""
			if th != nil {
				thumb = *th
			}
			caption := ""
			if cp != nil {
				caption = *cp
			}
			if typ == "image" {
				if url == "" {
					url = thumb
				}
				if thumb == "" {
					thumb = url
				}
			}
			d := map[string]any{"type": typ, "url": url, "thumbnail": thumb, "caption": caption}
			if dt != nil && *dt != "" {
				d["date"] = *dt
			}
			out[et+":"+eid] = append(out[et+":"+eid], d)
		}
	}
	return out
}

func LoadDiscussions(ctx context.Context, pool *pgxpool.Pool, entityType, entityID string) []map[string]any {
	rows, err := pool.Query(ctx, `
		SELECT c."id",c."text",c."createdAt",u."username",u."accountStatus"::text
		FROM "Comment" c JOIN "User" u ON u."id"=c."authorId"
		WHERE c."entityType"=$1::"EntityType" AND c."entityId"=$2
		ORDER BY c."createdAt" DESC`, entityType, entityID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	type cRec struct {
		id, text, author, status string
		created                  time.Time
	}
	var cs []cRec
	var cIDs []string
	for rows.Next() {
		var c cRec
		if rows.Scan(&c.id, &c.text, &c.created, &c.author, &c.status) == nil {
			if c.status == "deleted" {
				c.author = "Deleted User"
			}
			cs = append(cs, c)
			cIDs = append(cIDs, c.id)
		}
	}
	repMap := map[string][]map[string]any{}
	if len(cIDs) > 0 {
		rr, rErr := pool.Query(ctx, `
			SELECT r."id",r."commentId",r."text",r."createdAt",u."username",u."accountStatus"::text
			FROM "Reply" r JOIN "User" u ON u."id"=r."authorId"
			WHERE r."commentId"=ANY($1) ORDER BY r."createdAt" ASC`, cIDs)
		if rErr == nil {
			for rr.Next() {
				var rid, cid, text, author, status string
				var cr time.Time
				if rr.Scan(&rid, &cid, &text, &cr, &author, &status) == nil {
					if status == "deleted" {
						author = "Deleted User"
					}
					repMap[cid] = append(repMap[cid], map[string]any{
						"id": rid, "author": author, "authorStatus": status, "text": text,
						"date": httpapi.FormatDate(cr), "mentions": extractMentions(text),
					})
				}
			}
			rr.Close()
		}
	}
	out := make([]map[string]any, 0, len(cs))
	for _, c := range cs {
		reps := repMap[c.id]
		if reps == nil {
			reps = []map[string]any{}
		}
		out = append(out, map[string]any{
			"id": c.id, "author": c.author, "authorStatus": c.status, "text": c.text,
			"date": httpapi.FormatDate(c.created), "mentions": extractMentions(c.text), "replies": reps,
		})
	}
	return out
}

func serializeLore(id, cat, name string, typ, thumb *string, shortD, fullD string, metaRaw []byte, docs []map[string]any, readerLevel int, discussions []map[string]any, views, stars int, starred bool) map[string]any {
	meta := map[string]any{}
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &meta)
	}
	out := map[string]any{}
	for k, v := range meta {
		out[k] = v
	}
	out["id"] = id
	if thumb != nil {
		out["thumbnail"] = *thumb
	} else {
		out["thumbnail"] = ""
	}
	out["shortDesc"] = shortD
	out["fullDesc"] = lorecontract.RedactRestricted(fullD, readerLevel)
	if docs == nil {
		docs = []map[string]any{}
	}
	out["docs"] = docs
	out["views"] = views
	out["stars"] = stars
	out["viewerStarred"] = starred
	if discussions != nil {
		out["discussions"] = discussions
	}
	t := ""
	if typ != nil {
		t = *typ
	}
	switch cat {
	case "creature":
		out["name"] = name
		out["classification"] = t
		out["stats"] = lorecontract.NormalizeCreatureStats(meta["stats"], meta["dangerLevel"])
		out["skills"] = lorecontract.NormalizeSkillItems(meta["skills"])
	case "character":
		out["name"] = name
		out["type"] = t
		out["stats"] = lorecontract.NormalizeCharacterStats(meta["stats"])
		out["skills"] = lorecontract.NormalizeSkillItems(meta["skills"])
	case "event":
		out["title"] = name
		out["category"] = t
		out["features"] = lorecontract.NormalizeFeatureItems(meta["features"])
	case "other":
		out["title"] = name
		out["category"] = t
		out["features"] = lorecontract.NormalizeFeatureItems(meta["features"])
	default:
		out["name"] = name
		out["type"] = t
		out["category"] = t
		out["features"] = lorecontract.NormalizeFeatureItems(meta["features"])
	}
	return out
}

func (s *Service) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(s.Auth.Middleware)
	r.Get("/{category}", s.list)
	r.Get("/{category}/{id}", s.get)
	r.Post("/{category}", s.create)
	r.Put("/{category}/{id}", s.update)
	r.Delete("/{category}/{id}", s.remove)
	r.Post("/{category}/{id}/star", s.toggleStar)
	r.Post("/{category}/{id}/view", s.recordView)
	r.Post("/{category}/{id}/comments", s.addComment)
	r.Put("/{category}/{id}/comments/{commentId}", s.editComment)
	r.Delete("/{category}/{id}/comments/{commentId}", s.deleteComment)
	r.Post("/{category}/{id}/comments/{commentId}/replies", s.addReply)
	r.Put("/{category}/{id}/comments/{commentId}/replies/{replyId}", s.editReply)
	r.Delete("/{category}/{id}/comments/{commentId}/replies/{replyId}", s.deleteReply)
	return r
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	if cat == "" {
		httpapi.Fail(w, http.StatusBadRequest, "Unsupported lore category", "BAD_REQUEST")
		return
	}
	u := auth.UserFromContext(r.Context())
	p := httpapi.ParsePagination(r, 24, 100)
	q := httpapi.SearchQuery(r)
	ids := httpapi.ParseIDs(r)
	order := `ASC`
	if r.URL.Query().Get("sort") == "name-desc" {
		order = `DESC`
	}

	args := []any{cat}
	conds := []string{`"category" = $1::"EntityType"`}
	if len(ids) > 0 {
		args = append(args, ids)
		conds = append(conds, `"id" = ANY($`+itoa(len(args))+`)`)
	}
	if q != "" {
		pat := "%" + q + "%"
		args = append(args, pat)
		pi := itoa(len(args))
		conds = append(conds, `("name" ILIKE $`+pi+` OR COALESCE("type",'') ILIKE $`+pi+` OR "shortDesc" ILIKE $`+pi+` OR "fullDesc" ILIKE $`+pi+`)`)
	}
	where := strings.Join(conds, " AND ")
	var total int
	_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "LoreItem" WHERE `+where, args...).Scan(&total)
	args = append(args, p.Take, p.Skip)
	rows, err := s.Pool.Query(r.Context(), `SELECT "id","category"::text,"name","type","thumbnail","shortDesc","fullDesc","metadata" FROM "LoreItem" WHERE `+where+` ORDER BY "name" `+order+` LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to load lore", "INTERNAL_SERVER_ERROR")
		return
	}
	defer rows.Close()
	type lRow struct {
		id, cat, name, shortD, fullD string
		typ, thumb                   *string
		meta                         []byte
	}
	var list []lRow
	var itemIDs []string
	for rows.Next() {
		var lr lRow
		if rows.Scan(&lr.id, &lr.cat, &lr.name, &lr.typ, &lr.thumb, &lr.shortD, &lr.fullD, &lr.meta) == nil {
			list = append(list, lr)
			itemIDs = append(itemIDs, lr.id)
		}
	}
	docMap := LoadDocs(r.Context(), s.Pool, itemIDs)
	out := make([]map[string]any, 0, len(list))
	for _, lr := range list {
		out = append(out, serializeLore(lr.id, lr.cat, lr.name, lr.typ, lr.thumb, lr.shortD, lr.fullD, lr.meta, docMap[lr.cat+":"+lr.id], u.Level, nil, 0, 0, false))
	}
	httpapi.OK(w, httpapi.Paginated(out, p.Page, p.PageSize, total))
}

func (s *Service) loadDetail(ctx context.Context, cat, id string, u *auth.AuthUser) (map[string]any, error) {
	var name, shortD, fullD string
	var typ, thumb *string
	var meta []byte
	err := s.Pool.QueryRow(ctx, `SELECT "name","type","thumbnail","shortDesc","fullDesc","metadata" FROM "LoreItem" WHERE "id"=$1 AND "category"=$2::"EntityType"`, id, cat).
		Scan(&name, &typ, &thumb, &shortD, &fullD, &meta)
	if err != nil {
		return nil, err
	}
	docMap := LoadDocs(ctx, s.Pool, []string{id})
	disc := LoadDiscussions(ctx, s.Pool, cat, id)
	var views, stars int
	var starred bool
	_ = s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ContentViewEvent" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2`, cat, id).Scan(&views)
	_ = s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ContentReaction" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2 AND "kind"='star'`, cat, id).Scan(&stars)
	if u != nil && u.ID != "guest" {
		var tmp string
		if s.Pool.QueryRow(ctx, `SELECT "id" FROM "ContentReaction" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2 AND "userId"=$3 AND "kind"='star'`, cat, id, u.ID).Scan(&tmp) == nil {
			starred = true
		}
	}
	return serializeLore(id, cat, name, typ, thumb, shortD, fullD, meta, docMap[cat+":"+id], u.Level, disc, views, stars, starred), nil
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	if cat == "" {
		httpapi.Fail(w, http.StatusBadRequest, "Unsupported lore category", "BAD_REQUEST")
		return
	}
	item, err := s.loadDetail(r.Context(), cat, chi.URLParam(r, "id"), auth.UserFromContext(r.Context()))
	if err != nil {
		httpapi.Fail(w, http.StatusNotFound, "Lore item not found", "NOT_FOUND")
		return
	}
	httpapi.OK(w, item)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	catSlug := chi.URLParam(r, "category")
	cat := categoryToEntity(catSlug)
	if cat == "" {
		httpapi.Fail(w, http.StatusBadRequest, "Unsupported lore category", "BAD_REQUEST")
		return
	}
	u := auth.UserFromContext(r.Context())
	if !auth.CanWriteLore(u, catSlug) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	name := firstStr(body, "name", "title")
	if name == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Name or title is required", "VALIDATION_ERROR")
		return
	}
	typ := firstStr(body, "type", "category", "classification")
	thumb := strVal(body, "thumbnail")
	shortD := strVal(body, "shortDesc")
	fullD := strVal(body, "fullDesc")
	meta := lorecontract.NormalizeLoreMetadata(cat, body, nil)
	metaJSON, _ := json.Marshal(meta)
	id := uuid.NewString()

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	_, err = tx.Exec(r.Context(), `
		INSERT INTO "LoreItem" ("id","category","creatorId","name","type","thumbnail","shortDesc","fullDesc","metadata","createdAt","updatedAt")
		VALUES ($1,$2::"EntityType",$3,$4,$5,$6,$7,$8,$9,now(),now())`,
		id, cat, u.ID, name, nullIfEmpty(typ), nullIfEmpty(thumb), shortD, fullD, metaJSON)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to create lore item", "INTERNAL_SERVER_ERROR")
		return
	}
	saveDocs(r.Context(), tx, cat, id, body["docs"])
	_ = security.WriteAudit(r.Context(), tx, u.Username, "lore.create", cat, id, nil)
	_ = tx.Commit(r.Context())
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OKStatus(w, http.StatusCreated, item)
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	catSlug := chi.URLParam(r, "category")
	cat := categoryToEntity(catSlug)
	id := chi.URLParam(r, "id")
	if cat == "" {
		httpapi.Fail(w, http.StatusBadRequest, "Unsupported lore category", "BAD_REQUEST")
		return
	}
	u := auth.UserFromContext(r.Context())
	if !auth.CanWriteLore(u, catSlug) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var existingMetaRaw []byte
	var existingName, existingShort, existingFull string
	var existingType, existingThumb *string
	err := s.Pool.QueryRow(r.Context(), `SELECT "name","type","thumbnail","shortDesc","fullDesc","metadata" FROM "LoreItem" WHERE "id"=$1 AND "category"=$2::"EntityType"`, id, cat).
		Scan(&existingName, &existingType, &existingThumb, &existingShort, &existingFull, &existingMetaRaw)
	if err == pgx.ErrNoRows {
		httpapi.Fail(w, http.StatusNotFound, "Lore item not found", "NOT_FOUND")
		return
	}
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	if fd, ok := body["fullDesc"].(string); ok && lorecontract.HasLockedNotice(fd) {
		httpapi.Fail(w, http.StatusConflict, lorecontract.LockedCopyMessage, "LOCKED_COPY")
		return
	}
	existingMeta := map[string]any{}
	if len(existingMetaRaw) > 0 {
		_ = json.Unmarshal(existingMetaRaw, &existingMeta)
	}
	mergedMeta := lorecontract.NormalizeLoreMetadata(cat, body, existingMeta)
	metaJSON, _ := json.Marshal(mergedMeta)

	nextName := existingName
	if v := firstStr(body, "name", "title"); v != "" {
		nextName = v
	}
	nextType := existingType
	if v := firstStr(body, "type", "category", "classification"); v != "" {
		nextType = &v
	}
	nextThumb := existingThumb
	if v, ok := body["thumbnail"].(string); ok {
		nextThumb = &v
	}
	nextShort := existingShort
	if v, ok := body["shortDesc"].(string); ok {
		nextShort = v
	}
	nextFull := existingFull
	if v, ok := body["fullDesc"].(string); ok {
		nextFull = v
	}

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	_, _ = tx.Exec(r.Context(), `
		UPDATE "LoreItem" SET "name"=$2,"type"=$3,"thumbnail"=$4,"shortDesc"=$5,"fullDesc"=$6,"metadata"=$7,"updatedAt"=now()
		WHERE "id"=$1 AND "category"=$8::"EntityType"`,
		id, nextName, nextType, nextThumb, nextShort, nextFull, metaJSON, cat)
	if _, hasDocs := body["docs"]; hasDocs {
		saveDocs(r.Context(), tx, cat, id, body["docs"])
	}
	_ = security.WriteAudit(r.Context(), tx, u.Username, "lore.update", cat, id, nil)
	_ = tx.Commit(r.Context())
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OK(w, item)
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	catSlug := chi.URLParam(r, "category")
	cat := categoryToEntity(catSlug)
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	if cat == "" || !auth.CanWriteLore(u, catSlug) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	tag, err := s.Pool.Exec(r.Context(), `DELETE FROM "LoreItem" WHERE "id"=$1 AND "category"=$2::"EntityType"`, id, cat)
	if err != nil || tag.RowsAffected() == 0 {
		httpapi.Fail(w, http.StatusNotFound, "Lore item not found", "NOT_FOUND")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "EntityDoc" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2`, cat, id)
	_ = security.WriteAudit(r.Context(), s.Pool, u.Username, "lore.delete", cat, id, nil)
	httpapi.OK(w, map[string]any{"deleted": true})
}

func (s *Service) toggleStar(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	if cat == "" || u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct {
		Starred bool `json:"starred"`
	}
	_ = httpapi.DecodeJSON(r, &body)
	if body.Starred {
		_, _ = s.Pool.Exec(r.Context(), `
			INSERT INTO "ContentReaction" ("id","entityType","entityId","userId","kind","createdAt","updatedAt")
			VALUES ($1,$2::"EntityType",$3,$4,'star',now(),now()) ON CONFLICT DO NOTHING`, uuid.NewString(), cat, id, u.ID)
	} else {
		_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "ContentReaction" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2 AND "userId"=$3 AND "kind"='star'`, cat, id, u.ID)
	}
	var views, stars int
	_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ContentViewEvent" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2`, cat, id).Scan(&views)
	_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ContentReaction" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2 AND "kind"='star'`, cat, id).Scan(&stars)
	httpapi.OK(w, map[string]any{"views": views, "stars": stars, "viewerStarred": body.Starred})
}

func (s *Service) recordView(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	if cat == "" {
		httpapi.Fail(w, http.StatusBadRequest, "Unsupported lore category", "BAD_REQUEST")
		return
	}
	sc := security.FromContext(r.Context())
	vk := "anon"
	viewerKind := "anon"
	if u != nil && u.ID != "guest" {
		vk = "u:" + u.ID
		viewerKind = "user"
	} else if sc != nil && sc.IPHash != "" {
		vk = "ip:" + sc.IPHash
		viewerKind = "ip"
	}
	bucketStart := time.Now().UTC().Truncate(time.Hour)
	_, _ = s.Pool.Exec(r.Context(), `
		INSERT INTO "ContentViewEvent" ("id","entityType","entityId","viewerKey","viewerKind","bucketStart","createdAt")
		VALUES ($1,$2::"EntityType",$3,$4,$5,$6,now())
		ON CONFLICT ("entityType","entityId","viewerKey","bucketStart") DO NOTHING`,
		uuid.NewString(), cat, id, vk, viewerKind, bucketStart)
	var views int
	_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ContentViewEvent" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2`, cat, id).Scan(&views)
	httpapi.OK(w, map[string]any{"views": views})
}

func (s *Service) addComment(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	if cat == "" || u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Comment text required", "VALIDATION_ERROR")
		return
	}
	_, err := s.Pool.Exec(r.Context(), `INSERT INTO "Comment" ("id","entityType","entityId","authorId","text","createdAt") VALUES ($1,$2::"EntityType",$3,$4,$5,now())`,
		uuid.NewString(), cat, id, u.ID, body.Text)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to post comment", "INTERNAL_SERVER_ERROR")
		return
	}
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OK(w, item)
}

func (s *Service) editComment(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	u := auth.UserFromContext(r.Context())
	var body struct {
		Text string `json:"text"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Comment text required", "VALIDATION_ERROR")
		return
	}
	var authorID string
	if s.Pool.QueryRow(r.Context(), `SELECT "authorId" FROM "Comment" WHERE "id"=$1`, cid).Scan(&authorID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Comment not found", "NOT_FOUND")
		return
	}
	if authorID != u.ID && !auth.CanModerateDiscussion(u) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `UPDATE "Comment" SET "text"=$2 WHERE "id"=$1`, cid, body.Text)
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OK(w, item)
}

func (s *Service) deleteComment(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	u := auth.UserFromContext(r.Context())
	var authorID string
	if s.Pool.QueryRow(r.Context(), `SELECT "authorId" FROM "Comment" WHERE "id"=$1`, cid).Scan(&authorID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Comment not found", "NOT_FOUND")
		return
	}
	if authorID != u.ID && !auth.CanModerateDiscussion(u) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "Comment" WHERE "id"=$1`, cid)
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OK(w, item)
}

func (s *Service) addReply(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	u := auth.UserFromContext(r.Context())
	if cat == "" || u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Reply text required", "VALIDATION_ERROR")
		return
	}
	_, err := s.Pool.Exec(r.Context(), `INSERT INTO "Reply" ("id","commentId","authorId","text","createdAt") VALUES ($1,$2,$3,$4,now())`,
		uuid.NewString(), cid, u.ID, body.Text)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to post reply", "INTERNAL_SERVER_ERROR")
		return
	}
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OK(w, item)
}

func (s *Service) editReply(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	rid := chi.URLParam(r, "replyId")
	u := auth.UserFromContext(r.Context())
	var body struct {
		Text string `json:"text"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Reply text required", "VALIDATION_ERROR")
		return
	}
	var authorID string
	if s.Pool.QueryRow(r.Context(), `SELECT "authorId" FROM "Reply" WHERE "id"=$1`, rid).Scan(&authorID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Reply not found", "NOT_FOUND")
		return
	}
	if authorID != u.ID && !auth.CanModerateDiscussion(u) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `UPDATE "Reply" SET "text"=$2 WHERE "id"=$1`, rid, body.Text)
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OK(w, item)
}

func (s *Service) deleteReply(w http.ResponseWriter, r *http.Request) {
	cat := categoryToEntity(chi.URLParam(r, "category"))
	id := chi.URLParam(r, "id")
	rid := chi.URLParam(r, "replyId")
	u := auth.UserFromContext(r.Context())
	var authorID string
	if s.Pool.QueryRow(r.Context(), `SELECT "authorId" FROM "Reply" WHERE "id"=$1`, rid).Scan(&authorID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Reply not found", "NOT_FOUND")
		return
	}
	if authorID != u.ID && !auth.CanModerateDiscussion(u) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "Reply" WHERE "id"=$1`, rid)
	item, _ := s.loadDetail(r.Context(), cat, id, u)
	httpapi.OK(w, item)
}

func saveDocs(ctx context.Context, tx pgx.Tx, cat, id string, raw any) {
	_, _ = tx.Exec(ctx, `DELETE FROM "EntityDoc" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2`, cat, id)
	docs, ok := raw.([]any)
	if !ok {
		return
	}
	for _, d := range docs {
		m, ok := d.(map[string]any)
		if !ok {
			continue
		}
		typ := strVal(m, "type")
		if typ != "video" && typ != "file" {
			typ = "image"
		}
		_, _ = tx.Exec(ctx, `INSERT INTO "EntityDoc" ("id","entityType","entityId","type","url","thumbnail","caption","date") VALUES ($1,$2::"EntityType",$3,$4::"MediaType",$5,$6,$7,$8)`,
			uuid.NewString(), cat, id, typ, strVal(m, "url"), nullIfEmpty(strVal(m, "thumbnail")), strVal(m, "caption"), nullIfEmpty(strVal(m, "date")))
	}
}

func strVal(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}

func firstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(strVal(m, k)); v != "" {
			return v
		}
	}
	return ""
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
