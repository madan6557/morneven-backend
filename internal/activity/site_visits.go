package activity

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

type visitKey struct {
	userID string
	day    string
}

type SiteVisits struct {
	pool   *pgxpool.Pool
	mu     sync.Mutex
	counts map[visitKey]int
}

func NewSiteVisits(pool *pgxpool.Pool) *SiteVisits {
	return &SiteVisits{pool: pool, counts: make(map[visitKey]int)}
}

func (sv *SiteVisits) Record(u *auth.AuthUser) {
	if sv == nil || u == nil || u.ID == "" || u.ID == "guest" {
		return
	}
	day := time.Now().UTC().Format("2006-01-02")
	sv.mu.Lock()
	sv.counts[visitKey{userID: u.ID, day: day}]++
	sv.mu.Unlock()
}

func (sv *SiteVisits) Flush(ctx context.Context) {
	if sv == nil || sv.pool == nil {
		return
	}
	sv.mu.Lock()
	if len(sv.counts) == 0 {
		sv.mu.Unlock()
		return
	}
	batch := sv.counts
	sv.counts = make(map[visitKey]int)
	sv.mu.Unlock()

	for k, hits := range batch {
		dayTime, err := time.Parse("2006-01-02", k.day)
		if err != nil {
			continue
		}
		_, _ = sv.pool.Exec(ctx, `
			INSERT INTO "SiteVisitEvent" ("id","userId","visitorKey","bucketStart","hits","createdAt","lastSeenAt")
			VALUES ($1,$2,$3,$4,$5,now(),now())
			ON CONFLICT ("visitorKey","bucketStart") DO UPDATE SET "hits"="SiteVisitEvent"."hits"+EXCLUDED."hits","lastSeenAt"=now()`,
			uuid.NewString(), k.userID, "u:"+k.userID, dayTime, hits)
	}
}

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/summary", func(w http.ResponseWriter, r *http.Request) {
		var views, reactions, comments int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ContentViewEvent"`).Scan(&views)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ContentReaction"`).Scan(&reactions)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "Comment"`).Scan(&comments)
		httpapi.OK(w, map[string]int{"views": views, "reactions": reactions, "comments": comments})
	})

	r.Get("/content", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 24, 100)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "LoreItem"`).Scan(&total)
		rows, err := pool.Query(r.Context(), `SELECT "id","category"::text,"name","updatedAt" FROM "LoreItem" ORDER BY "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load activity", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, cat, name string
			var upd time.Time
			if rows.Scan(&id, &cat, &name, &upd) == nil {
				items = append(items, map[string]any{"id": id, "entityType": cat, "title": name, "updatedAt": httpapi.FormatISO(upd), "views": 0, "stars": 0, "comments": 0})
			}
		}
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.Get("/visits", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `SELECT "bucketStart", SUM("hits") FROM "SiteVisitEvent" GROUP BY "bucketStart" ORDER BY "bucketStart" DESC LIMIT 90`)
		if err != nil {
			httpapi.OK(w, map[string]any{"buckets": []any{}, "totalHits": 0})
			return
		}
		defer rows.Close()
		buckets := []map[string]any{}
		total := 0
		for rows.Next() {
			var dt time.Time
			var hits int
			if rows.Scan(&dt, &hits) == nil {
				buckets = append(buckets, map[string]any{"date": httpapi.FormatDate(dt), "hits": hits})
				total += hits
			}
		}
		httpapi.OK(w, map[string]any{"buckets": buckets, "totalHits": total})
	})

	r.Get("/overview", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u == nil || u.ID == "guest" {
			httpapi.Fail(w, http.StatusForbidden, "Registered account access required", "FORBIDDEN")
			return
		}
		var galleryCount, loreCount, comments, replies, views, likes, dislikes, stars int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "GalleryItem"`).Scan(&galleryCount)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "LoreItem"`).Scan(&loreCount)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "Comment"`).Scan(&comments)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "Reply"`).Scan(&replies)
		_ = pool.QueryRow(r.Context(), `SELECT COALESCE(SUM("views"),0), COALESCE(SUM("likes"),0), COALESCE(SUM("dislikes"),0), COALESCE(SUM("stars"),0) FROM "ContentMetric"`).Scan(&views, &likes, &dislikes, &stars)
		httpapi.OK(w, map[string]any{
			"totals": map[string]int{
				"content":  galleryCount + loreCount,
				"gallery":  galleryCount,
				"lore":     loreCount,
				"comments": comments + replies,
				"views":    views,
				"likes":    likes,
				"dislikes": dislikes,
				"stars":    stars,
			},
			"leaders": []any{},
		})
	})

	r.Get("/content/{entityType}/{entityId}", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u == nil || u.ID == "guest" {
			httpapi.Fail(w, http.StatusForbidden, "Registered account access required", "FORBIDDEN")
			return
		}
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		var views, likes, dislikes, stars int
		_ = pool.QueryRow(r.Context(), `SELECT "views","likes","dislikes","stars" FROM "ContentMetric" WHERE "entityType"=$1::"EntityType" AND "entityId"=$2`, et, eid).Scan(&views, &likes, &dislikes, &stars)
		var title, thumb, subtitle string
		var dt time.Time
		if et == "gallery" {
			if pool.QueryRow(r.Context(), `SELECT "title","thumbnail","caption","uploadDate" FROM "GalleryItem" WHERE "id"=$1`, eid).Scan(&title, &thumb, &subtitle, &dt) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Activity content not found", "NOT_FOUND")
				return
			}
		} else {
			if pool.QueryRow(r.Context(), `SELECT "name",COALESCE("thumbnail",''),COALESCE("type","shortDesc"),"createdAt" FROM "LoreItem" WHERE "id"=$1 AND "category"=$2::"EntityType"`, eid, et).Scan(&title, &thumb, &subtitle, &dt) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Activity content not found", "NOT_FOUND")
				return
			}
		}
		httpapi.OK(w, map[string]any{
			"id": eid, "entityType": et, "title": title, "thumbnail": thumb, "subtitle": subtitle,
			"date": httpapi.FormatDate(dt), "views": views, "likes": likes, "dislikes": dislikes, "stars": stars,
			"viewers": []any{}, "likedBy": []any{}, "dislikedBy": []any{}, "starredBy": []any{}, "discussion": []any{},
		})
	})

	return r
}
