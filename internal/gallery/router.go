package gallery

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/lore"
	"morneven.com/backend/internal/security"
)

type Service struct {
	Pool *pgxpool.Pool
	Auth *auth.Service
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service) *Service {
	return &Service{Pool: pool, Auth: authSvc}
}

func (s *Service) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(s.Auth.Middleware)
	r.Get("/", s.list)
	r.Get("/{id}", s.get)
	r.With(auth.Allow(auth.CanWriteGallery)).Post("/", s.create)
	r.With(auth.Allow(auth.CanWriteGallery)).Put("/{id}", s.update)
	r.With(auth.Allow(auth.CanWriteGallery)).Delete("/{id}", s.remove)
	r.Post("/{id}/reaction", s.react)
	r.Post("/{id}/comments", s.addComment)
	r.Put("/{id}/comments/{commentId}", s.editComment)
	r.Delete("/{id}/comments/{commentId}", s.deleteComment)
	r.Post("/{id}/comments/{commentId}/replies", s.addReply)
	r.Put("/{id}/comments/{commentId}/replies/{replyId}", s.editReply)
	r.Delete("/{id}/comments/{commentId}/replies/{replyId}", s.deleteReply)
	return r
}

func (s *Service) loadOne(ctx context.Context, id string, u *auth.AuthUser, withComments bool) (map[string]any, error) {
	var typ, title, thumb, caption, uploader, upStatus string
	var mediaURL, videoURL *string
	var upDate time.Time
	err := s.Pool.QueryRow(ctx, `
		SELECT g."type"::text,g."title",g."thumbnail",g."mediaUrl",g."videoUrl",g."caption",g."uploadDate",u."username",u."accountStatus"::text
		FROM "GalleryItem" g JOIN "User" u ON u."id"=g."uploadedBy" WHERE g."id"=$1`, id).
		Scan(&typ, &title, &thumb, &mediaURL, &videoURL, &caption, &upDate, &uploader, &upStatus)
	if err != nil {
		return nil, err
	}
	if upStatus == "deleted" {
		uploader = "Deleted User"
	}
	tags := []string{}
	if tr, err := s.Pool.Query(ctx, `SELECT "tag" FROM "GalleryTag" WHERE "galleryItemId"=$1 ORDER BY "tag" ASC`, id); err == nil {
		for tr.Next() {
			var t string
			if tr.Scan(&t) == nil {
				tags = append(tags, t)
			}
		}
		tr.Close()
	}
	var likes, dislikes, views int
	var viewerReaction *string
	_ = s.Pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE "kind"='like'), COUNT(*) FILTER (WHERE "kind"='dislike') FROM "ContentReaction" WHERE "entityType"='gallery' AND "entityId"=$1`, id).Scan(&likes, &dislikes)
	_ = s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ContentViewEvent" WHERE "entityType"='gallery' AND "entityId"=$1`, id).Scan(&views)
	if u != nil && u.ID != "guest" {
		var r string
		if s.Pool.QueryRow(ctx, `SELECT "kind"::text FROM "ContentReaction" WHERE "entityType"='gallery' AND "entityId"=$1 AND "userId"=$2 AND "kind" IN ('like','dislike') LIMIT 1`, id, u.ID).Scan(&r) == nil {
			viewerReaction = &r
		}
	}
	out := map[string]any{
		"id": id, "type": typ, "title": title, "thumbnail": thumb, "caption": caption,
		"tags": tags, "date": httpapi.FormatDate(upDate), "uploadedBy": uploader,
		"views": views, "likes": likes, "dislikes": dislikes, "viewerReaction": viewerReaction,
		"comments": []map[string]any{},
	}
	if mediaURL != nil {
		out["mediaUrl"] = *mediaURL
	}
	if videoURL != nil {
		out["videoUrl"] = *videoURL
	}
	if withComments {
		out["comments"] = lore.LoadDiscussions(ctx, s.Pool, "gallery", id)
	}
	return out, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	p := httpapi.ParsePagination(r, 24, 100)
	q := httpapi.SearchQuery(r)
	var total int
	var ids []string
	if q != "" {
		pat := "%" + q + "%"
		_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "GalleryItem" WHERE "title" ILIKE $1 OR "caption" ILIKE $1`, pat).Scan(&total)
		rows, err := s.Pool.Query(r.Context(), `SELECT "id" FROM "GalleryItem" WHERE "title" ILIKE $1 OR "caption" ILIKE $1 ORDER BY "uploadDate" DESC LIMIT $2 OFFSET $3`, pat, p.Take, p.Skip)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
		}
	} else {
		_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "GalleryItem"`).Scan(&total)
		rows, err := s.Pool.Query(r.Context(), `SELECT "id" FROM "GalleryItem" ORDER BY "uploadDate" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
		}
	}
	items := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		if item, err := s.loadOne(r.Context(), id, u, false); err == nil {
			items = append(items, item)
		}
	}
	httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	item, err := s.loadOne(r.Context(), chi.URLParam(r, "id"), auth.UserFromContext(r.Context()), true)
	if err != nil {
		httpapi.Fail(w, http.StatusNotFound, "Gallery item not found", "NOT_FOUND")
		return
	}
	httpapi.OK(w, item)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type     string   `json:"type"`
		Title    string   `json:"title"`
		Thumb    string   `json:"thumbnail"`
		MediaURL *string  `json:"mediaUrl"`
		VideoURL *string  `json:"videoUrl"`
		Caption  string   `json:"caption"`
		Tags     []string `json:"tags"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Title) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	typ := "image"
	if body.Type == "video" {
		typ = "video"
	}
	u := auth.UserFromContext(r.Context())
	id := uuid.NewString()
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	_, err = tx.Exec(r.Context(), `
		INSERT INTO "GalleryItem" ("id","type","title","thumbnail","mediaUrl","videoUrl","caption","uploadDate","uploadedBy")
		VALUES ($1,$2::"MediaType",$3,$4,$5,$6,$7,now(),$8)`,
		id, typ, body.Title, body.Thumb, body.MediaURL, body.VideoURL, body.Caption, u.ID)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to create gallery item", "INTERNAL_SERVER_ERROR")
		return
	}
	for _, t := range body.Tags {
		if tt := strings.TrimSpace(t); tt != "" {
			_, _ = tx.Exec(r.Context(), `INSERT INTO "GalleryTag" ("id","galleryItemId","tag") VALUES ($1,$2,$3)`, uuid.NewString(), id, tt)
		}
	}
	_ = security.WriteAudit(r.Context(), tx, u.Username, "gallery.create", "GalleryItem", id, nil)
	_ = tx.Commit(r.Context())
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OKStatus(w, http.StatusCreated, item)
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	var ownerID string
	if s.Pool.QueryRow(r.Context(), `SELECT "uploadedBy" FROM "GalleryItem" WHERE "id"=$1`, id).Scan(&ownerID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Gallery item not found", "NOT_FOUND")
		return
	}
	if ownerID != u.ID && u.Level < 7 {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	if v, ok := body["title"].(string); ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "GalleryItem" SET "title"=$2 WHERE "id"=$1`, id, v)
	}
	if v, ok := body["caption"].(string); ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "GalleryItem" SET "caption"=$2 WHERE "id"=$1`, id, v)
	}
	if v, ok := body["thumbnail"].(string); ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "GalleryItem" SET "thumbnail"=$2 WHERE "id"=$1`, id, v)
	}
	if _, ok := body["mediaUrl"]; ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "GalleryItem" SET "mediaUrl"=$2 WHERE "id"=$1`, id, body["mediaUrl"])
	}
	if _, ok := body["videoUrl"]; ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "GalleryItem" SET "videoUrl"=$2 WHERE "id"=$1`, id, body["videoUrl"])
	}
	if tags, ok := body["tags"].([]any); ok {
		_, _ = tx.Exec(r.Context(), `DELETE FROM "GalleryTag" WHERE "galleryItemId"=$1`, id)
		for _, t := range tags {
			if ts, ok := t.(string); ok && strings.TrimSpace(ts) != "" {
				_, _ = tx.Exec(r.Context(), `INSERT INTO "GalleryTag" ("id","galleryItemId","tag") VALUES ($1,$2,$3)`, uuid.NewString(), id, strings.TrimSpace(ts))
			}
		}
	}
	_ = security.WriteAudit(r.Context(), tx, u.Username, "gallery.update", "GalleryItem", id, nil)
	_ = tx.Commit(r.Context())
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OK(w, item)
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	var ownerID string
	if s.Pool.QueryRow(r.Context(), `SELECT "uploadedBy" FROM "GalleryItem" WHERE "id"=$1`, id).Scan(&ownerID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Gallery item not found", "NOT_FOUND")
		return
	}
	if ownerID != u.ID && u.Level < 7 {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "GalleryItem" WHERE "id"=$1`, id)
	_ = security.WriteAudit(r.Context(), s.Pool, u.Username, "gallery.delete", "GalleryItem", id, nil)
	httpapi.OK(w, map[string]any{"deleted": true})
}

func (s *Service) react(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct {
		Reaction *string `json:"reaction"`
	}
	_ = httpapi.DecodeJSON(r, &body)
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "ContentReaction" WHERE "entityType"='gallery' AND "entityId"=$1 AND "userId"=$2 AND "kind" IN ('like','dislike')`, id, u.ID)
	if body.Reaction != nil && (*body.Reaction == "like" || *body.Reaction == "dislike") {
		_, _ = s.Pool.Exec(r.Context(), `INSERT INTO "ContentReaction" ("id","entityType","entityId","userId","kind","createdAt","updatedAt") VALUES ($1,'gallery',$2,$3,$4::"ContentReactionKind",now(),now())`,
			uuid.NewString(), id, u.ID, *body.Reaction)
	}
	item, _ := s.loadOne(r.Context(), id, u, false)
	httpapi.OK(w, item)
}

func (s *Service) addComment(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct{ Text string `json:"text"` }
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Comment text required", "VALIDATION_ERROR")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `INSERT INTO "Comment" ("id","entityType","entityId","authorId","text","createdAt") VALUES ($1,'gallery',$2,$3,$4,now())`, uuid.NewString(), id, u.ID, body.Text)
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OK(w, item)
}

func (s *Service) editComment(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct{ Text string `json:"text"` }
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Comment text required", "VALIDATION_ERROR")
		return
	}
	var authorID string
	if s.Pool.QueryRow(r.Context(), `SELECT "authorId" FROM "Comment" WHERE "id"=$1 AND "entityType"='gallery' AND "entityId"=$2`, cid, id).Scan(&authorID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Comment not found", "NOT_FOUND")
		return
	}
	if authorID != u.ID {
		httpapi.Fail(w, http.StatusForbidden, "Only the comment owner can edit this discussion item", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `UPDATE "Comment" SET "text"=$2 WHERE "id"=$1`, cid, strings.TrimSpace(body.Text))
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OK(w, item)
}

func (s *Service) deleteComment(w http.ResponseWriter, r *http.Request) {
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
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OK(w, item)
}

func (s *Service) addReply(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct{ Text string `json:"text"` }
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Reply text required", "VALIDATION_ERROR")
		return
	}
	var exists string
	if s.Pool.QueryRow(r.Context(), `SELECT "id" FROM "Comment" WHERE "id"=$1 AND "entityType"='gallery' AND "entityId"=$2`, cid, id).Scan(&exists) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Comment not found", "NOT_FOUND")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `INSERT INTO "Reply" ("id","commentId","authorId","text","createdAt") VALUES ($1,$2,$3,$4,now())`, uuid.NewString(), cid, u.ID, strings.TrimSpace(body.Text))
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OK(w, item)
}

func (s *Service) editReply(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	rid := chi.URLParam(r, "replyId")
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	var body struct{ Text string `json:"text"` }
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Reply text required", "VALIDATION_ERROR")
		return
	}
	var authorID string
	if s.Pool.QueryRow(r.Context(), `
		SELECT rp."authorId" FROM "Reply" rp
		JOIN "Comment" c ON c."id"=rp."commentId"
		WHERE rp."id"=$1 AND rp."commentId"=$2 AND c."entityType"='gallery' AND c."entityId"=$3`, rid, cid, id).Scan(&authorID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Reply not found", "NOT_FOUND")
		return
	}
	if authorID != u.ID {
		httpapi.Fail(w, http.StatusForbidden, "Only the reply owner can edit this discussion item", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `UPDATE "Reply" SET "text"=$2 WHERE "id"=$1`, rid, strings.TrimSpace(body.Text))
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OK(w, item)
}

func (s *Service) deleteReply(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	rid := chi.URLParam(r, "replyId")
	u := auth.UserFromContext(r.Context())
	var authorID string
	if s.Pool.QueryRow(r.Context(), `
		SELECT rp."authorId" FROM "Reply" rp
		JOIN "Comment" c ON c."id"=rp."commentId"
		WHERE rp."id"=$1 AND rp."commentId"=$2 AND c."entityType"='gallery' AND c."entityId"=$3`, rid, cid, id).Scan(&authorID) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Reply not found", "NOT_FOUND")
		return
	}
	if authorID != u.ID && !auth.CanModerateDiscussion(u) {
		httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "Reply" WHERE "id"=$1`, rid)
	item, _ := s.loadOne(r.Context(), id, u, true)
	httpapi.OK(w, item)
}
