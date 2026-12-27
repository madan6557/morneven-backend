package news

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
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
	r.With(auth.Allow(auth.CanWriteNews)).Post("/", s.create)
	r.With(auth.Allow(auth.CanWriteNews)).Put("/{id}", s.update)
	r.With(auth.Allow(auth.CanWriteNews)).Delete("/{id}", s.remove)
	return r
}

func loadAttachments(ctx context.Context, pool *pgxpool.Pool, newsIDs []string) map[string][]map[string]any {
	out := make(map[string][]map[string]any, len(newsIDs))
	if len(newsIDs) == 0 {
		return out
	}
	rows, err := pool.Query(ctx, `SELECT "newsId","type"::text,"url","caption" FROM "NewsAttachment" WHERE "newsId" = ANY($1)`, newsIDs)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var nid, typ, url string
		var caption *string
		if rows.Scan(&nid, &typ, &url, &caption) == nil {
			att := map[string]any{"type": typ, "url": url}
			if caption != nil && *caption != "" {
				att["caption"] = *caption
			}
			out[nid] = append(out[nid], att)
		}
	}
	return out
}

func (s *Service) loadOne(ctx context.Context, id string) (map[string]any, error) {
	var text string
	var pubDate, createdAt time.Time
	var hasDetail bool
	var thumb, body *string
	err := s.Pool.QueryRow(ctx, `SELECT "text","publishDate","createdAt","hasDetail","thumbnail","body" FROM "News" WHERE "id"=$1`, id).
		Scan(&text, &pubDate, &createdAt, &hasDetail, &thumb, &body)
	if err != nil {
		return nil, err
	}
	atts := loadAttachments(ctx, s.Pool, []string{id})[id]
	if atts == nil {
		atts = []map[string]any{}
	}
	item := map[string]any{
		"id":          id,
		"text":        text,
		"date":        httpapi.FormatDate(pubDate),
		"createdAt":   httpapi.FormatISO(createdAt),
		"hasDetail":   hasDetail,
		"attachments": atts,
	}
	if thumb != nil && *thumb != "" {
		item["thumbnail"] = *thumb
	}
	if body != nil && *body != "" {
		item["body"] = *body
	}
	return item, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	p := httpapi.ParsePagination(r, 24, 100)
	q := httpapi.SearchQuery(r)
	var total int
	var rows pgx.Rows
	var err error
	if q != "" {
		pat := "%" + q + "%"
		_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "News" WHERE "text" ILIKE $1 OR COALESCE("body",'') ILIKE $1`, pat).Scan(&total)
		rows, err = s.Pool.Query(r.Context(), `SELECT "id","text","publishDate","createdAt","hasDetail","thumbnail","body" FROM "News" WHERE "text" ILIKE $1 OR COALESCE("body",'') ILIKE $1 ORDER BY "publishDate" DESC LIMIT $2 OFFSET $3`, pat, p.Take, p.Skip)
	} else {
		_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "News"`).Scan(&total)
		rows, err = s.Pool.Query(r.Context(), `SELECT "id","text","publishDate","createdAt","hasDetail","thumbnail","body" FROM "News" ORDER BY "publishDate" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
	}
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to load news", "INTERNAL_SERVER_ERROR")
		return
	}
	defer rows.Close()
	type rowItem struct {
		id, text          string
		pub, created      time.Time
		hasDetail         bool
		thumb, body       *string
	}
	list := make([]rowItem, 0, p.Take)
	ids := make([]string, 0, p.Take)
	for rows.Next() {
		var ri rowItem
		if rows.Scan(&ri.id, &ri.text, &ri.pub, &ri.created, &ri.hasDetail, &ri.thumb, &ri.body) == nil {
			list = append(list, ri)
			ids = append(ids, ri.id)
		}
	}
	attMap := loadAttachments(r.Context(), s.Pool, ids)
	items := make([]map[string]any, 0, len(list))
	for _, ri := range list {
		atts := attMap[ri.id]
		if atts == nil {
			atts = []map[string]any{}
		}
		m := map[string]any{
			"id": ri.id, "text": ri.text, "date": httpapi.FormatDate(ri.pub),
			"createdAt": httpapi.FormatISO(ri.created), "hasDetail": ri.hasDetail, "attachments": atts,
		}
		if ri.thumb != nil && *ri.thumb != "" {
			m["thumbnail"] = *ri.thumb
		}
		if ri.body != nil && *ri.body != "" {
			m["body"] = *ri.body
		}
		items = append(items, m)
	}
	httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	item, err := s.loadOne(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpapi.Fail(w, http.StatusNotFound, "News not found", "NOT_FOUND")
		return
	}
	httpapi.OK(w, item)
}

func parseNewsDate(raw string) time.Time {
	if raw == "" {
		return time.Now().UTC()
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

func toMediaEnum(t string) string {
	switch t {
	case "video":
		return "video"
	case "link":
		return "link"
	default:
		return "image"
	}
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text        string `json:"text"`
		HasDetail   bool   `json:"hasDetail"`
		Thumbnail   *string `json:"thumbnail"`
		Body        *string `json:"body"`
		PublishDate string `json:"publishDate"`
		Date        string `json:"date"`
		Attachments []struct {
			Type    string  `json:"type"`
			URL     string  `json:"url"`
			Caption *string `json:"caption"`
		} `json:"attachments"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || body.Text == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	rawDate := body.PublishDate
	if rawDate == "" {
		rawDate = body.Date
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
		INSERT INTO "News" ("id","authorId","text","publishDate","createdAt","hasDetail","thumbnail","body")
		VALUES ($1,$2,$3,$4,now(),$5,$6,$7)`,
		id, u.ID, body.Text, parseNewsDate(rawDate), body.HasDetail, body.Thumbnail, body.Body)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to create news", "INTERNAL_SERVER_ERROR")
		return
	}
	for _, a := range body.Attachments {
		_, _ = tx.Exec(r.Context(), `INSERT INTO "NewsAttachment" ("id","newsId","type","url","caption") VALUES ($1,$2,$3::"MediaType",$4,$5)`,
			uuid.NewString(), id, toMediaEnum(a.Type), a.URL, a.Caption)
	}
	_ = security.WriteAudit(r.Context(), tx, u.Username, "news.create", "News", id, nil)
	if err := tx.Commit(r.Context()); err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Commit failed", "INTERNAL_SERVER_ERROR")
		return
	}
	item, _ := s.loadOne(r.Context(), id)
	httpapi.OKStatus(w, http.StatusCreated, item)
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var exists string
	if s.Pool.QueryRow(r.Context(), `SELECT "id" FROM "News" WHERE "id"=$1`, id).Scan(&exists) != nil {
		httpapi.Fail(w, http.StatusNotFound, "News not found", "NOT_FOUND")
		return
	}
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	u := auth.UserFromContext(r.Context())
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	if v, ok := body["text"].(string); ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "News" SET "text"=$2 WHERE "id"=$1`, id, v)
	}
	if v, ok := body["hasDetail"].(bool); ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "News" SET "hasDetail"=$2 WHERE "id"=$1`, id, v)
	}
	if _, ok := body["thumbnail"]; ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "News" SET "thumbnail"=$2 WHERE "id"=$1`, id, body["thumbnail"])
	}
	if _, ok := body["body"]; ok {
		_, _ = tx.Exec(r.Context(), `UPDATE "News" SET "body"=$2 WHERE "id"=$1`, id, body["body"])
	}
	if d, ok := body["publishDate"].(string); ok && d != "" {
		_, _ = tx.Exec(r.Context(), `UPDATE "News" SET "publishDate"=$2 WHERE "id"=$1`, id, parseNewsDate(d))
	} else if d, ok := body["date"].(string); ok && d != "" {
		_, _ = tx.Exec(r.Context(), `UPDATE "News" SET "publishDate"=$2 WHERE "id"=$1`, id, parseNewsDate(d))
	}
	if atts, ok := body["attachments"].([]any); ok {
		_, _ = tx.Exec(r.Context(), `DELETE FROM "NewsAttachment" WHERE "newsId"=$1`, id)
		for _, raw := range atts {
			if m, ok := raw.(map[string]any); ok {
				typ, _ := m["type"].(string)
				url, _ := m["url"].(string)
				capVal := m["caption"]
				_, _ = tx.Exec(r.Context(), `INSERT INTO "NewsAttachment" ("id","newsId","type","url","caption") VALUES ($1,$2,$3::"MediaType",$4,$5)`,
					uuid.NewString(), id, toMediaEnum(typ), url, capVal)
			}
		}
	}
	_ = security.WriteAudit(r.Context(), tx, u.Username, "news.update", "News", id, nil)
	_ = tx.Commit(r.Context())
	item, _ := s.loadOne(r.Context(), id)
	httpapi.OK(w, item)
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	tag, err := s.Pool.Exec(r.Context(), `DELETE FROM "News" WHERE "id"=$1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		httpapi.Fail(w, http.StatusNotFound, "News not found", "NOT_FOUND")
		return
	}
	u := auth.UserFromContext(r.Context())
	_ = security.WriteAudit(r.Context(), s.Pool, u.Username, "news.delete", "News", id, nil)
	httpapi.OK(w, map[string]any{"deleted": true})
}
