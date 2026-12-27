package projects

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/gdrive"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/lore"
	"morneven.com/backend/internal/lorecontract"
	"morneven.com/backend/internal/security"
)

type Service struct {
	Cfg  *config.Config
	Pool *pgxpool.Pool
	Auth *auth.Service
}

func NewService(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service) *Service {
	return &Service{Cfg: cfg, Pool: pool, Auth: authSvc}
}

func statusToAPI(s string) string {
	switch s {
	case "OnProgress":
		return "On Progress"
	case "OnHold":
		return "On Hold"
	default:
		return s
	}
}

func statusFromAPI(s string) string {
	switch s {
	case "On Progress", "OnProgress":
		return "OnProgress"
	case "On Hold", "OnHold":
		return "OnHold"
	case "Completed":
		return "Completed"
	case "Canceled":
		return "Canceled"
	default:
		return "Planning"
	}
}

func (s *Service) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(s.Auth.Middleware)
	r.Get("/", s.list)
	r.Get("/{id}", s.get)
	r.With(auth.Allow(auth.CanWriteProjects)).Post("/", s.create)
	r.With(auth.Allow(auth.CanWriteProjects)).Put("/{id}", s.update)
	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level == 7 || (u.Level == 6 && u.Track == "executive") })).Post("/{id}/archive", s.archive)
	r.With(auth.Allow(auth.CanWriteProjects)).Delete("/{id}", s.remove)
	r.Post("/{id}/comments", s.addComment)
	r.Put("/{id}/comments/{commentId}", s.editComment)
	r.Delete("/{id}/comments/{commentId}", s.deleteComment)
	r.Post("/{id}/comments/{commentId}/replies", s.addReply)
	r.Put("/{id}/comments/{commentId}/replies/{replyId}", s.editReply)
	r.Delete("/{id}/comments/{commentId}/replies/{replyId}", s.deleteReply)
	return r
}

func loadPatches(ctx context.Context, pool *pgxpool.Pool, projIDs []string) map[string][]map[string]any {
	out := make(map[string][]map[string]any, len(projIDs))
	if len(projIDs) == 0 {
		return out
	}
	rows, err := pool.Query(ctx, `SELECT "projectId","version","patchDate","notes" FROM "ProjectPatch" WHERE "projectId"=ANY($1) ORDER BY "patchDate" DESC`, projIDs)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var pid, ver, notes string
		var pd time.Time
		if rows.Scan(&pid, &ver, &pd, &notes) == nil {
			out[pid] = append(out[pid], map[string]any{"version": ver, "date": httpapi.FormatDate(pd), "notes": notes})
		}
	}
	return out
}

func (s *Service) loadOne(ctx context.Context, id string, readerLevel int, withDisc bool) (map[string]any, error) {
	var title, status, thumb, shortD, fullD string
	var docsRaw, metaRaw []byte
	var archived bool
	var contrib *string
	err := s.Pool.QueryRow(ctx, `SELECT "title","status"::text,"thumbnail","shortDesc","fullDesc","docs","meta","archived","contributor" FROM "Project" WHERE "id"=$1`, id).
		Scan(&title, &status, &thumb, &shortD, &fullD, &docsRaw, &metaRaw, &archived, &contrib)
	if err != nil {
		return nil, err
	}
	patches := loadPatches(ctx, s.Pool, []string{id})[id]
	if patches == nil {
		patches = []map[string]any{}
	}
	var docs []any
	_ = json.Unmarshal(docsRaw, &docs)
	if docs == nil {
		docs = []any{}
	}
	meta := map[string]any{}
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &meta)
	}
	out := map[string]any{
		"id": id, "title": title, "status": statusToAPI(status), "thumbnail": thumb,
		"shortDesc": shortD, "fullDesc": lorecontract.RedactRestricted(fullD, readerLevel),
		"patches": patches, "docs": docs, "archived": archived, "meta": meta,
		"features": lorecontract.NormalizeFeatureItems(meta["features"]),
	}
	if hi, ok := meta["headerImage"].(string); ok && hi != "" {
		out["headerImage"] = hi
	}
	if contrib != nil {
		out["contributor"] = *contrib
	}
	if withDisc {
		out["discussions"] = lore.LoadDiscussions(ctx, s.Pool, "project", id)
	}
	return out, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	p := httpapi.ParsePagination(r, 24, 100)
	q := httpapi.SearchQuery(r)
	archived := r.URL.Query().Get("archived") == "true"
	args := []any{archived}
	conds := []string{`"archived" = $1`}
	if st := r.URL.Query().Get("status"); st != "" {
		args = append(args, statusFromAPI(st))
		conds = append(conds, `"status" = $2::"ProjectStatus"`)
	}
	if q != "" {
		args = append(args, "%"+q+"%")
		p := strconv.Itoa(len(args))
		conds = append(conds, `("title" ILIKE $`+p+` OR "shortDesc" ILIKE $`+p+` OR "fullDesc" ILIKE $`+p+`)`)
	}
	where := strings.Join(conds, " AND ")
	var total int
	_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "Project" WHERE `+where, args...).Scan(&total)
	order := `"createdAt" DESC`
	switch r.URL.Query().Get("sort") {
	case "title":
		order = `"title" ASC`
	case "title-desc":
		order = `"title" DESC`
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT "id" FROM "Project" WHERE `+where+` ORDER BY `+order+` LIMIT $`+strconv.Itoa(len(args)+1)+` OFFSET $`+strconv.Itoa(len(args)+2), append(args, p.Take, p.Skip)...)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to list projects", "INTERNAL_SERVER_ERROR")
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	items := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		if item, err := s.loadOne(r.Context(), id, u.Level, false); err == nil {
			items = append(items, item)
		}
	}
	httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	item, err := s.loadOne(r.Context(), chi.URLParam(r, "id"), u.Level, true)
	if err != nil {
		httpapi.Fail(w, http.StatusNotFound, "Project not found", "NOT_FOUND")
		return
	}
	httpapi.OK(w, item)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	title, _ := body["title"].(string)
	shortD, _ := body["shortDesc"].(string)
	fullD, _ := body["fullDesc"].(string)
	if strings.TrimSpace(title) == "" || strings.TrimSpace(shortD) == "" || strings.TrimSpace(fullD) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	status, _ := body["status"].(string)
	thumb, _ := body["thumbnail"].(string)
	contrib, _ := body["contributor"].(string)
	meta := lorecontract.NormalizeProjectMeta(body["meta"], body["features"], body["headerImage"], nil)
	if gdrive.IsConfigured(s.Cfg) && gdrive.ExtractProjectDriveMeta(meta) == nil {
		if folder := gdrive.EnsureProjectFolder(r.Context(), s.Cfg, title); folder != nil {
			meta["drive"] = folder
		}
	}
	metaJSON, _ := json.Marshal(meta)
	docsJSON, _ := json.Marshal(lorecontract.AsSlice(body["docs"]))
	u := auth.UserFromContext(r.Context())
	id := uuid.NewString()

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var contribVal any
	if contrib != "" {
		contribVal = contrib
	}
	_, err = tx.Exec(r.Context(), `
		INSERT INTO "Project" ("id","creatorId","title","status","thumbnail","shortDesc","fullDesc","docs","archived","contributor","meta","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4::"ProjectStatus",$5,$6,$7,$8,false,$9,$10,now(),now())`,
		id, u.ID, title, statusFromAPI(status), thumb, shortD, fullD, docsJSON, contribVal, metaJSON)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to create project", "INTERNAL_SERVER_ERROR")
		return
	}
	savePatches(r.Context(), tx, id, body["patches"])
	_ = security.WriteAudit(r.Context(), tx, u.Username, "project.create", "Project", id, nil)
	_ = tx.Commit(r.Context())
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
	httpapi.OKStatus(w, http.StatusCreated, item)
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var existingMetaRaw []byte
	var existingTitle, existingStatus, existingThumb, existingShort, existingFull string
	err := s.Pool.QueryRow(r.Context(), `SELECT "title","status"::text,"thumbnail","shortDesc","fullDesc","meta" FROM "Project" WHERE "id"=$1`, id).
		Scan(&existingTitle, &existingStatus, &existingThumb, &existingShort, &existingFull, &existingMetaRaw)
	if err == pgx.ErrNoRows {
		httpapi.Fail(w, http.StatusNotFound, "Project not found", "NOT_FOUND")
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
	meta := lorecontract.NormalizeProjectMeta(body["meta"], body["features"], body["headerImage"], existingMeta)
	metaJSON, _ := json.Marshal(meta)
	nextTitle := existingTitle
	if v, ok := body["title"].(string); ok && v != "" {
		nextTitle = v
	}
	nextStatus := existingStatus
	if v, ok := body["status"].(string); ok && v != "" {
		nextStatus = statusFromAPI(v)
	}
	nextThumb := existingThumb
	if v, ok := body["thumbnail"].(string); ok {
		nextThumb = v
	}
	nextShort := existingShort
	if v, ok := body["shortDesc"].(string); ok {
		nextShort = v
	}
	nextFull := existingFull
	if v, ok := body["fullDesc"].(string); ok {
		nextFull = v
	}
	u := auth.UserFromContext(r.Context())
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	_, _ = tx.Exec(r.Context(), `UPDATE "Project" SET "title"=$2,"status"=$3::"ProjectStatus","thumbnail"=$4,"shortDesc"=$5,"fullDesc"=$6,"meta"=$7,"updatedAt"=now() WHERE "id"=$1`,
		id, nextTitle, nextStatus, nextThumb, nextShort, nextFull, metaJSON)
	if docs, ok := body["docs"]; ok {
		docsJSON, _ := json.Marshal(lorecontract.AsSlice(docs))
		_, _ = tx.Exec(r.Context(), `UPDATE "Project" SET "docs"=$2 WHERE "id"=$1`, id, docsJSON)
	}
	if patches, ok := body["patches"]; ok {
		savePatches(r.Context(), tx, id, patches)
	}
	_ = security.WriteAudit(r.Context(), tx, u.Username, "project.update", "Project", id, nil)
	_ = tx.Commit(r.Context())
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
	httpapi.OK(w, item)
}

func (s *Service) archive(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	tag, err := s.Pool.Exec(r.Context(), `UPDATE "Project" SET "archived"=true,"updatedAt"=now() WHERE "id"=$1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		httpapi.Fail(w, http.StatusNotFound, "Project not found", "NOT_FOUND")
		return
	}
	u := auth.UserFromContext(r.Context())
	_ = security.WriteAudit(r.Context(), s.Pool, u.Username, "project.archive", "Project", id, nil)
	item, err := s.loadOne(r.Context(), id, u.Level, false)
	if err != nil {
		httpapi.Fail(w, http.StatusNotFound, "Project not found", "NOT_FOUND")
		return
	}
	httpapi.OK(w, item)
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	tag, err := s.Pool.Exec(r.Context(), `DELETE FROM "Project" WHERE "id"=$1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		httpapi.Fail(w, http.StatusNotFound, "Project not found", "NOT_FOUND")
		return
	}
	u := auth.UserFromContext(r.Context())
	_ = security.WriteAudit(r.Context(), s.Pool, u.Username, "project.delete", "Project", id, nil)
	httpapi.OK(w, map[string]any{"deleted": true})
}

func (s *Service) addComment(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "guest" {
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
	_, _ = s.Pool.Exec(r.Context(), `INSERT INTO "Comment" ("id","entityType","entityId","authorId","text","createdAt") VALUES ($1,'project',$2,$3,$4,now())`, uuid.NewString(), id, u.ID, body.Text)
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
	httpapi.OK(w, item)
}

func (s *Service) editComment(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	u := auth.UserFromContext(r.Context())
	var body struct{ Text string `json:"text"` }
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
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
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
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
	httpapi.OK(w, item)
}

func (s *Service) addReply(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cid := chi.URLParam(r, "commentId")
	u := auth.UserFromContext(r.Context())
	var body struct{ Text string `json:"text"` }
	if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Reply text required", "VALIDATION_ERROR")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `INSERT INTO "Reply" ("id","commentId","authorId","text","createdAt") VALUES ($1,$2,$3,$4,now())`, uuid.NewString(), cid, u.ID, body.Text)
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
	httpapi.OK(w, item)
}

func (s *Service) editReply(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rid := chi.URLParam(r, "replyId")
	u := auth.UserFromContext(r.Context())
	var body struct{ Text string `json:"text"` }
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
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
	httpapi.OK(w, item)
}

func (s *Service) deleteReply(w http.ResponseWriter, r *http.Request) {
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
	item, _ := s.loadOne(r.Context(), id, u.Level, true)
	httpapi.OK(w, item)
}

func savePatches(ctx context.Context, tx pgx.Tx, projectID string, raw any) {
	_, _ = tx.Exec(ctx, `DELETE FROM "ProjectPatch" WHERE "projectId"=$1`, projectID)
	for _, p := range lorecontract.AsSlice(raw) {
		m, ok := p.(map[string]any)
		if !ok {
			continue
		}
		ver, _ := m["version"].(string)
		notes, _ := m["notes"].(string)
		dtRaw, _ := m["date"].(string)
		pd := time.Now().UTC()
		if t, err := time.Parse("2006-01-02", dtRaw); err == nil {
			pd = t
		} else if t, err := time.Parse(time.RFC3339, dtRaw); err == nil {
			pd = t
		}
		if ver != "" && notes != "" {
			_, _ = tx.Exec(ctx, `INSERT INTO "ProjectPatch" ("id","projectId","version","patchDate","notes") VALUES ($1,$2,$3,$4,$5)`,
				uuid.NewString(), projectID, ver, pd, notes)
		}
	}
}
