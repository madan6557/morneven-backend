package activity

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/lore"
	"morneven.com/backend/internal/lorecontract"
)

var contentEntityTypes = []string{
	"gallery",
	"character",
	"place",
	"technology",
	"creature",
	"event",
	"other",
}

var contentEntityTypeSet = map[string]bool{
	"gallery":    true,
	"character":  true,
	"place":      true,
	"technology": true,
	"creature":   true,
	"event":      true,
	"other":      true,
}

var categoryLabels = map[string]string{
	"gallery":    "Gallery",
	"character":  "Character",
	"place":      "Place",
	"technology": "Technology",
	"creature":   "Creature",
	"event":      "Event",
	"other":      "Other",
}

type visitRangeCfg struct {
	bucket      string
	bucketCount int
	step        time.Duration
}

var visitRangeConfigs = map[string]visitRangeCfg{
	"1d":  {bucket: "six_hour", bucketCount: 4, step: 6 * time.Hour},
	"7d":  {bucket: "day", bucketCount: 7, step: 24 * time.Hour},
	"30d": {bucket: "day", bucketCount: 30, step: 24 * time.Hour},
	"90d": {bucket: "day", bucketCount: 90, step: 24 * time.Hour},
}

type contentRow struct {
	ID         string
	EntityType string
	Category   string
	Title      string
	Thumbnail  string
	Subtitle   string
	Date       string
	URL        string
}

type contentMetric struct {
	Views    int
	Likes    int
	Dislikes int
	Stars    int
}

type viewerSummary struct {
	Label string `json:"label"`
	Count int    `json:"count"`
	Kind  string `json:"kind"`
}

type topContentItem struct {
	ID         string `json:"id"`
	EntityType string `json:"entityType"`
	Category   string `json:"category"`
	Title      string `json:"title"`
	Thumbnail  string `json:"thumbnail"`
	URL        string `json:"url"`
	Views      int    `json:"views"`
}

type visitPoint struct {
	BucketStart    string           `json:"bucketStart"`
	BucketLabel    string           `json:"bucketLabel"`
	Views          int              `json:"views"`
	Visitors       int              `json:"visitors"`
	Visits         int              `json:"visits"`
	UniqueVisitors int              `json:"uniqueVisitors"`
	Viewers        []viewerSummary  `json:"viewers"`
	ViewerOverflow int              `json:"viewerOverflow"`
	TopContent     []topContentItem `json:"topContent"`
}

type siteVisitEvent struct {
	UserID        string
	VisitorKey    string
	BucketStart   time.Time
	Hits          int
	Username      string
	AccountStatus string
}

type contentViewEvent struct {
	EntityType  string
	EntityID    string
	BucketStart time.Time
}

type entityKey struct {
	EntityType string
	EntityID   string
}

func (k entityKey) String() string {
	return k.EntityType + ":" + k.EntityID
}

func contentURL(entityType, entityID string) string {
	switch entityType {
	case "gallery":
		return "/gallery/" + entityID
	case "character":
		return "/lore/characters/" + entityID
	case "place":
		return "/lore/places/" + entityID
	case "technology":
		return "/lore/tech/" + entityID
	case "creature":
		return "/lore/creatures/" + entityID
	case "event":
		return "/lore/events/" + entityID
	default:
		return "/lore/other/" + entityID
	}
}

func parseCategory(raw string) string {
	cat := strings.TrimSpace(raw)
	if contentEntityTypeSet[cat] {
		return cat
	}
	return "all"
}

func parseVisitRange(raw string) string {
	rng := strings.TrimSpace(raw)
	if _, ok := visitRangeConfigs[rng]; ok {
		return rng
	}
	return "7d"
}

func parseSort(raw string, category string) string {
	s := strings.TrimSpace(raw)
	switch s {
	case "views", "likes", "dislikes", "stars", "comments", "title", "recent":
	default:
		s = "views"
	}
	if category == "gallery" && s == "stars" {
		return "views"
	}
	if category != "all" && category != "gallery" && (s == "likes" || s == "dislikes") {
		return "views"
	}
	return s
}

func displayUserLabel(username, accountStatus string) string {
	if username == "" || accountStatus == "deleted" {
		return "Deleted User"
	}
	return username
}

func floorVisitBucket(t time.Time, bucket string) time.Time {
	u := t.UTC()
	if bucket == "six_hour" {
		return floorSiteVisitBucket(u)
	}
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

func formatVisitBucketLabel(t time.Time, bucket string) string {
	u := t.UTC()
	if bucket == "six_hour" {
		return u.Format("01-02 15:04") + " UTC"
	}
	return u.Format("2006-01-02")
}

func requireRegistered(w http.ResponseWriter, r *http.Request) (*auth.AuthUser, bool) {
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusForbidden, "Registered account access required", "FORBIDDEN")
		return nil, false
	}
	return u, true
}

func loadContentRows(ctx context.Context, pool *pgxpool.Pool, category, rawQuery string, readerLevel int, entityID string) []contentRow {
	q := strings.TrimSpace(rawQuery)
	if len(q) > 100 {
		q = q[:100]
	}
	qLower := strings.ToLower(q)

	var types []string
	if category == "all" {
		types = contentEntityTypes
	} else {
		types = []string{category}
	}

	includeGallery := false
	loreTypes := make([]string, 0, len(types))
	for _, t := range types {
		if t == "gallery" {
			includeGallery = true
		} else {
			loreTypes = append(loreTypes, t)
		}
	}

	rows := []contentRow{}

	if includeGallery {
		args := []any{}
		conds := []string{}
		if entityID != "" {
			args = append(args, entityID)
			conds = append(conds, `g."id" = $1`)
		}
		if q != "" {
			args = append(args, "%"+q+"%")
			idx := len(args)
			p := strconv.Itoa(idx)
			conds = append(conds, `(g."title" ILIKE $`+p+` OR g."caption" ILIKE $`+p+` OR EXISTS (SELECT 1 FROM "GalleryTag" gt WHERE gt."galleryItemId"=g."id" AND gt."tag" ILIKE $`+p+`))`)
		}
		where := ""
		if len(conds) > 0 {
			where = " WHERE " + strings.Join(conds, " AND ")
		}
		gr, err := pool.Query(ctx, `
			SELECT g."id", g."title", COALESCE(g."thumbnail",''), COALESCE(g."mediaUrl",''), COALESCE(g."caption",''), g."uploadDate"
			FROM "GalleryItem" g`+where+`
			ORDER BY g."uploadDate" DESC
			LIMIT 200`, args...)
		if err == nil {
			for gr.Next() {
				var id, title, thumb, mediaURL, caption string
				var uploadDate time.Time
				if gr.Scan(&id, &title, &thumb, &mediaURL, &caption, &uploadDate) == nil {
					if thumb == "" {
						thumb = mediaURL
					}
					rows = append(rows, contentRow{
						ID:         id,
						EntityType: "gallery",
						Category:   categoryLabels["gallery"],
						Title:      title,
						Thumbnail:  thumb,
						Subtitle:   caption,
						Date:       httpapi.FormatDate(uploadDate),
						URL:        contentURL("gallery", id),
					})
				}
			}
			gr.Close()
		}
	}

	if len(loreTypes) > 0 {
		args := []any{loreTypes}
		conds := []string{`"category"::text = ANY($1)`}
		if entityID != "" {
			args = append(args, entityID)
			conds = append(conds, `"id" = $2`)
		}
		// Match TS readableMatches behavior when searching fullDesc.
		lr, err := pool.Query(ctx, `
			SELECT "id", "category"::text, "name", COALESCE("type",''), COALESCE("thumbnail",''), COALESCE("shortDesc",''), COALESCE("fullDesc",''), "createdAt"
			FROM "LoreItem"
			WHERE `+strings.Join(conds, " AND ")+`
			ORDER BY "createdAt" DESC
			LIMIT 200`, args...)
		if err == nil {
			for lr.Next() {
				var id, cat, name, typ, thumb, shortDesc, fullDesc string
				var createdAt time.Time
				if lr.Scan(&id, &cat, &name, &typ, &thumb, &shortDesc, &fullDesc, &createdAt) == nil {
					if qLower != "" {
						redacted := strings.ToLower(lorecontract.RedactRestricted(fullDesc, readerLevel))
						if !strings.Contains(strings.ToLower(name), qLower) &&
							!strings.Contains(strings.ToLower(typ), qLower) &&
							!strings.Contains(strings.ToLower(shortDesc), qLower) &&
							!strings.Contains(redacted, qLower) {
							continue
						}
					}
					subtitle := typ
					if subtitle == "" {
						subtitle = shortDesc
					}
					rows = append(rows, contentRow{
						ID:         id,
						EntityType: cat,
						Category:   categoryLabels[cat],
						Title:      name,
						Thumbnail:  thumb,
						Subtitle:   subtitle,
						Date:       httpapi.FormatDate(createdAt),
						URL:        contentURL(cat, id),
					})
				}
			}
			lr.Close()
		}
	}

	return rows
}

func loadContentMetrics(ctx context.Context, pool *pgxpool.Pool, keys []entityKey) map[string]contentMetric {
	out := make(map[string]contentMetric, len(keys))
	if len(keys) == 0 {
		return out
	}
	idSet := make(map[string]bool, len(keys))
	ids := make([]string, 0, len(keys))
	for _, k := range keys {
		if !idSet[k.EntityID] {
			idSet[k.EntityID] = true
			ids = append(ids, k.EntityID)
		}
	}
	rows, err := pool.Query(ctx, `
		SELECT "entityType"::text, "entityId", "views", "likes", "dislikes", "stars"
		FROM "ContentMetric"
		WHERE "entityType"::text = ANY($1) AND "entityId" = ANY($2)`, contentEntityTypes, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var et, eid string
		var m contentMetric
		if rows.Scan(&et, &eid, &m.Views, &m.Likes, &m.Dislikes, &m.Stars) == nil {
			out[et+":"+eid] = m
		}
	}
	return out
}

func loadCommentCounts(ctx context.Context, pool *pgxpool.Pool, keys []entityKey) map[string]int {
	out := make(map[string]int, len(keys))
	if len(keys) == 0 {
		return out
	}
	wanted := make(map[string]bool, len(keys))
	idSet := make(map[string]bool, len(keys))
	ids := make([]string, 0, len(keys))
	for _, k := range keys {
		wanted[k.String()] = true
		if !idSet[k.EntityID] {
			idSet[k.EntityID] = true
			ids = append(ids, k.EntityID)
		}
	}
	rows, err := pool.Query(ctx, `
		SELECT c."entityType"::text, c."entityId", COUNT(r."id")::int
		FROM "Comment" c
		LEFT JOIN "Reply" r ON r."commentId" = c."id"
		WHERE c."entityType"::text = ANY($1) AND c."entityId" = ANY($2)
		GROUP BY c."id", c."entityType", c."entityId"`, contentEntityTypes, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var et, eid string
		var replyCount int
		if rows.Scan(&et, &eid, &replyCount) == nil {
			key := et + ":" + eid
			if wanted[key] {
				out[key] += 1 + replyCount
			}
		}
	}
	return out
}

func summarizeSiteVisitors(events []siteVisitEvent, limit int) []viewerSummary {
	type acc struct {
		label string
		count int
		kind  string
	}
	byUser := make(map[string]*acc)
	for _, ev := range events {
		label := displayUserLabel(ev.Username, ev.AccountStatus)
		cur, ok := byUser[ev.UserID]
		if !ok {
			cur = &acc{label: label, count: 0, kind: "user"}
			byUser[ev.UserID] = cur
		}
		cur.count++
	}
	out := make([]viewerSummary, 0, len(byUser))
	for _, a := range byUser {
		out = append(out, viewerSummary{Label: a.label, Count: a.count, Kind: a.kind})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	if limit > 0 && len(out) > limit {
		return out[:limit]
	}
	return out
}

func buildVisitSeries(now time.Time, rng, category string, siteEvents []siteVisitEvent, contentEvents []contentViewEvent, rows []contentRow) map[string]any {
	cfg := visitRangeConfigs[rng]
	endBucket := floorVisitBucket(now, cfg.bucket)
	startBucket := endBucket.Add(-cfg.step * time.Duration(cfg.bucketCount-1))

	contentByKey := make(map[string]contentRow, len(rows))
	for _, row := range rows {
		contentByKey[row.EntityType+":"+row.ID] = row
	}

	siteByBucket := make(map[string][]siteVisitEvent)
	allVisitors := make(map[string]bool)
	for _, ev := range siteEvents {
		bs := floorVisitBucket(ev.BucketStart, cfg.bucket)
		key := httpapi.FormatISO(bs)
		siteByBucket[key] = append(siteByBucket[key], ev)
		allVisitors[ev.UserID] = true
	}

	contentByBucket := make(map[string][]contentViewEvent)
	for _, ev := range contentEvents {
		bs := floorVisitBucket(ev.BucketStart, cfg.bucket)
		key := httpapi.FormatISO(bs)
		contentByBucket[key] = append(contentByBucket[key], ev)
	}

	points := make([]visitPoint, 0, cfg.bucketCount)
	for i := 0; i < cfg.bucketCount; i++ {
		bs := startBucket.Add(cfg.step * time.Duration(i))
		bKey := httpapi.FormatISO(bs)
		bSite := siteByBucket[bKey]
		bContent := contentByBucket[bKey]

		allViewers := summarizeSiteVisitors(bSite, 0)
		viewerSlice := allViewers
		overflow := 0
		if len(viewerSlice) > 20 {
			overflow = len(viewerSlice) - 20
			viewerSlice = viewerSlice[:20]
		}
		if viewerSlice == nil {
			viewerSlice = []viewerSummary{}
		}

		visitorSet := make(map[string]bool, len(bSite))
		for _, ev := range bSite {
			visitorSet[ev.UserID] = true
		}

		contentCounts := make(map[string]int)
		for _, ev := range bContent {
			contentCounts[ev.EntityType+":"+ev.EntityID]++
		}
		topContent := make([]topContentItem, 0, len(contentCounts))
		for ck, views := range contentCounts {
			item, ok := contentByKey[ck]
			if !ok {
				continue
			}
			topContent = append(topContent, topContentItem{
				ID:         item.ID,
				EntityType: item.EntityType,
				Category:   item.Category,
				Title:      item.Title,
				Thumbnail:  item.Thumbnail,
				URL:        item.URL,
				Views:      views,
			})
		}
		sort.Slice(topContent, func(a, b int) bool {
			if topContent[a].Views != topContent[b].Views {
				return topContent[a].Views > topContent[b].Views
			}
			return topContent[a].Title < topContent[b].Title
		})
		if len(topContent) > 5 {
			topContent = topContent[:5]
		}

		points = append(points, visitPoint{
			BucketStart:    bKey,
			BucketLabel:    formatVisitBucketLabel(bs, cfg.bucket),
			Views:          len(bContent),
			Visitors:       len(visitorSet),
			Visits:         len(bSite),
			UniqueVisitors: len(visitorSet),
			Viewers:        viewerSlice,
			ViewerOverflow: overflow,
			TopContent:     topContent,
		})
	}

	return map[string]any{
		"range":          rng,
		"bucket":         cfg.bucket,
		"category":       category,
		"totalViews":     len(contentEvents),
		"totalVisitors":  len(allVisitors),
		"totalVisits":    len(siteEvents),
		"uniqueVisitors": len(allVisitors),
		"points":         points,
	}
}

func summarizeViewers(ctx context.Context, pool *pgxpool.Pool, entityType, entityID string) []viewerSummary {
	type rawEvent struct {
		viewerKey  string
		viewerKind string
	}
	rows, err := pool.Query(ctx, `
		SELECT "viewerKey", "viewerKind"
		FROM "ContentViewEvent"
		WHERE "entityType" = $1::"EntityType" AND "entityId" = $2
		ORDER BY "createdAt" DESC
		LIMIT 500`, entityType, entityID)
	if err != nil {
		return []viewerSummary{}
	}
	events := []rawEvent{}
	userIDSet := map[string]bool{}
	userIDs := []string{}
	for rows.Next() {
		var ev rawEvent
		if rows.Scan(&ev.viewerKey, &ev.viewerKind) == nil {
			events = append(events, ev)
			if strings.HasPrefix(ev.viewerKey, "user:") {
				uid := strings.TrimPrefix(ev.viewerKey, "user:")
				if uid != "" && !userIDSet[uid] {
					userIDSet[uid] = true
					userIDs = append(userIDs, uid)
				}
			}
		}
	}
	rows.Close()

	type uInfo struct {
		username string
		status   string
	}
	usersByID := make(map[string]uInfo, len(userIDs))
	if len(userIDs) > 0 {
		ur, uErr := pool.Query(ctx, `SELECT "id", "username", "accountStatus"::text FROM "User" WHERE "id" = ANY($1)`, userIDs)
		if uErr == nil {
			for ur.Next() {
				var id, username, status string
				if ur.Scan(&id, &username, &status) == nil {
					usersByID[id] = uInfo{username: username, status: status}
				}
			}
			ur.Close()
		}
	}

	agg := make(map[string]*viewerSummary)
	for _, ev := range events {
		label := "Anonymous"
		if strings.HasPrefix(ev.viewerKey, "user:") {
			uid := strings.TrimPrefix(ev.viewerKey, "user:")
			info, ok := usersByID[uid]
			if ok {
				label = displayUserLabel(info.username, info.status)
			} else {
				label = "Deleted User"
			}
		} else if ev.viewerKind == "guest" {
			label = "Guest"
		}
		key := ev.viewerKind + ":" + label + ":" + ev.viewerKey
		cur, ok := agg[key]
		if !ok {
			cur = &viewerSummary{Label: label, Count: 0, Kind: ev.viewerKind}
			agg[key] = cur
		}
		cur.Count++
	}
	out := make([]viewerSummary, 0, len(agg))
	for _, s := range agg {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	return out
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

	r.Get("/overview", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireRegistered(w, r); !ok {
			return
		}
		ctx := r.Context()

		var galleryCount, loreCount, commentsCount, repliesCount int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "GalleryItem"`).Scan(&galleryCount)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "LoreItem"`).Scan(&loreCount)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Comment" WHERE "entityType"::text = ANY($1)`, contentEntityTypes).Scan(&commentsCount)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Reply" r JOIN "Comment" c ON c."id"=r."commentId" WHERE c."entityType"::text = ANY($1)`, contentEntityTypes).Scan(&repliesCount)

		var totalViews, totalLikes, totalDislikes, totalStars int
		_ = pool.QueryRow(ctx, `
			SELECT COALESCE(SUM("views"),0), COALESCE(SUM("likes"),0), COALESCE(SUM("dislikes"),0), COALESCE(SUM("stars"),0)
			FROM "ContentMetric"
			WHERE "entityType"::text = ANY($1)`, contentEntityTypes).
			Scan(&totalViews, &totalLikes, &totalDislikes, &totalStars)

		rows := loadContentRows(ctx, pool, "all", "", 0, "")
		keys := make([]entityKey, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, entityKey{EntityType: row.EntityType, EntityID: row.ID})
		}
		metricMap := loadContentMetrics(ctx, pool, keys)

		type leaderEntry struct {
			row    contentRow
			metric contentMetric
		}
		ranked := make([]leaderEntry, 0, len(rows))
		for _, row := range rows {
			ranked = append(ranked, leaderEntry{
				row:    row,
				metric: metricMap[row.EntityType+":"+row.ID],
			})
		}
		sort.Slice(ranked, func(i, j int) bool {
			a, b := ranked[i], ranked[j]
			if a.metric.Views != b.metric.Views {
				return a.metric.Views > b.metric.Views
			}
			if a.metric.Stars != b.metric.Stars {
				return a.metric.Stars > b.metric.Stars
			}
			if a.metric.Likes != b.metric.Likes {
				return a.metric.Likes > b.metric.Likes
			}
			return a.row.Title < b.row.Title
		})
		if len(ranked) > 6 {
			ranked = ranked[:6]
		}

		leaderKeys := make([]entityKey, 0, len(ranked))
		for _, entry := range ranked {
			leaderKeys = append(leaderKeys, entityKey{EntityType: entry.row.EntityType, EntityID: entry.row.ID})
		}
		discussionMap := loadCommentCounts(ctx, pool, leaderKeys)

		leaders := make([]map[string]any, 0, len(ranked))
		for _, entry := range ranked {
			key := entry.row.EntityType + ":" + entry.row.ID
			leaders = append(leaders, map[string]any{
				"id":         entry.row.ID,
				"entityType": entry.row.EntityType,
				"category":   entry.row.Category,
				"title":      entry.row.Title,
				"thumbnail":  entry.row.Thumbnail,
				"subtitle":   entry.row.Subtitle,
				"date":       entry.row.Date,
				"url":        entry.row.URL,
				"views":      entry.metric.Views,
				"likes":      entry.metric.Likes,
				"dislikes":   entry.metric.Dislikes,
				"stars":      entry.metric.Stars,
				"comments":   discussionMap[key],
			})
		}

		httpapi.OK(w, map[string]any{
			"totals": map[string]int{
				"content":  galleryCount + loreCount,
				"gallery":  galleryCount,
				"lore":     loreCount,
				"comments": commentsCount + repliesCount,
				"views":    totalViews,
				"likes":    totalLikes,
				"dislikes": totalDislikes,
				"stars":    totalStars,
			},
			"leaders": leaders,
		})
	})

	r.Get("/visits", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireRegistered(w, r); !ok {
			return
		}
		ctx := r.Context()
		rng := parseVisitRange(r.URL.Query().Get("range"))
		category := parseCategory(r.URL.Query().Get("category"))
		cfg := visitRangeConfigs[rng]
		now := time.Now().UTC()
		endBucket := floorVisitBucket(now, cfg.bucket)
		startBucket := endBucket.Add(-cfg.step * time.Duration(cfg.bucketCount-1))
		queryEnd := endBucket.Add(cfg.step)

		var entityTypes []string
		if category == "all" {
			entityTypes = contentEntityTypes
		} else {
			entityTypes = []string{category}
		}

		siteEvents := []siteVisitEvent{}
		sr, err := pool.Query(ctx, `
			SELECT s."userId", s."visitorKey", s."bucketStart", s."hits", u."username", u."accountStatus"::text
			FROM "SiteVisitEvent" s
			JOIN "User" u ON u."id" = s."userId"
			WHERE s."bucketStart" >= $1 AND s."bucketStart" < $2
			ORDER BY s."bucketStart" ASC`, startBucket, queryEnd)
		if err == nil {
			for sr.Next() {
				var ev siteVisitEvent
				if sr.Scan(&ev.UserID, &ev.VisitorKey, &ev.BucketStart, &ev.Hits, &ev.Username, &ev.AccountStatus) == nil {
					siteEvents = append(siteEvents, ev)
				}
			}
			sr.Close()
		}

		contentEvents := []contentViewEvent{}
		cr, err := pool.Query(ctx, `
			SELECT "entityType"::text, "entityId", "bucketStart"
			FROM "ContentViewEvent"
			WHERE "entityType"::text = ANY($1) AND "bucketStart" >= $2 AND "bucketStart" < $3
			ORDER BY "bucketStart" ASC`, entityTypes, startBucket, queryEnd)
		if err == nil {
			for cr.Next() {
				var ev contentViewEvent
				if cr.Scan(&ev.EntityType, &ev.EntityID, &ev.BucketStart) == nil {
					contentEvents = append(contentEvents, ev)
				}
			}
			cr.Close()
		}

		rows := loadContentRows(ctx, pool, category, "", 0, "")
		httpapi.OK(w, buildVisitSeries(now, rng, category, siteEvents, contentEvents, rows))
	})

	r.Get("/content", func(w http.ResponseWriter, r *http.Request) {
		u, ok := requireRegistered(w, r)
		if !ok {
			return
		}
		ctx := r.Context()
		category := parseCategory(r.URL.Query().Get("category"))
		sortKey := parseSort(r.URL.Query().Get("sort"), category)
		order := "desc"
		if r.URL.Query().Get("order") == "asc" {
			order = "asc"
		}
		q := httpapi.SearchQuery(r)
		p := httpapi.ParsePagination(r, 24, 100)

		rows := loadContentRows(ctx, pool, category, q, u.Level, "")
		keys := make([]entityKey, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, entityKey{EntityType: row.EntityType, EntityID: row.ID})
		}
		metricMap := loadContentMetrics(ctx, pool, keys)
		discussionMap := loadCommentCounts(ctx, pool, keys)

		type enrichedItem struct {
			row      contentRow
			metric   contentMetric
			comments int
		}
		enriched := make([]enrichedItem, 0, len(rows))
		for _, row := range rows {
			key := row.EntityType + ":" + row.ID
			enriched = append(enriched, enrichedItem{
				row:      row,
				metric:   metricMap[key],
				comments: discussionMap[key],
			})
		}

		dir := -1
		if order == "asc" {
			dir = 1
		}
		sort.Slice(enriched, func(i, j int) bool {
			a, b := enriched[i], enriched[j]
			var cmp int
			switch sortKey {
			case "title":
				cmp = strings.Compare(strings.ToLower(a.row.Title), strings.ToLower(b.row.Title))
			case "recent":
				cmp = strings.Compare(a.row.Date, b.row.Date)
			case "likes":
				cmp = a.metric.Likes - b.metric.Likes
			case "dislikes":
				cmp = a.metric.Dislikes - b.metric.Dislikes
			case "stars":
				cmp = a.metric.Stars - b.metric.Stars
			case "comments":
				cmp = a.comments - b.comments
			default:
				cmp = a.metric.Views - b.metric.Views
			}
			if cmp != 0 {
				return cmp*dir < 0
			}
			return a.row.Title < b.row.Title
		})

		total := len(enriched)
		start := p.Skip
		if start > total {
			start = total
		}
		end := start + p.Take
		if end > total {
			end = total
		}
		items := make([]map[string]any, 0, end-start)
		for _, e := range enriched[start:end] {
			items = append(items, map[string]any{
				"id":         e.row.ID,
				"entityType": e.row.EntityType,
				"category":   e.row.Category,
				"title":      e.row.Title,
				"thumbnail":  e.row.Thumbnail,
				"subtitle":   e.row.Subtitle,
				"date":       e.row.Date,
				"url":        e.row.URL,
				"views":      e.metric.Views,
				"likes":      e.metric.Likes,
				"dislikes":   e.metric.Dislikes,
				"stars":      e.metric.Stars,
				"comments":   e.comments,
			})
		}

		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.Get("/content/{entityType}/{entityId}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireRegistered(w, r); !ok {
			return
		}
		ctx := r.Context()
		et := chi.URLParam(r, "entityType")
		eid := chi.URLParam(r, "entityId")
		if !contentEntityTypeSet[et] {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid activity content type", "VALIDATION_ERROR")
			return
		}
		rows := loadContentRows(ctx, pool, et, "", 0, eid)
		if len(rows) == 0 {
			httpapi.Fail(w, http.StatusNotFound, "Activity content not found", "NOT_FOUND")
			return
		}
		row := rows[0]

		metricMap := loadContentMetrics(ctx, pool, []entityKey{{EntityType: et, EntityID: eid}})
		metric := metricMap[et+":"+eid]
		viewers := summarizeViewers(ctx, pool, et, eid)
		discussion := lore.LoadDiscussions(ctx, pool, et, eid)
		totalComments := len(discussion)
		for _, c := range discussion {
			if reps, ok := c["replies"].([]map[string]any); ok {
				totalComments += len(reps)
			}
		}

		likedBy := []map[string]any{}
		dislikedBy := []map[string]any{}
		starredBy := []map[string]any{}
		rr, err := pool.Query(ctx, `
			SELECT cr."kind"::text, cr."createdAt", u."username", u."accountStatus"::text
			FROM "ContentReaction" cr
			JOIN "User" u ON u."id" = cr."userId"
			WHERE cr."entityType" = $1::"EntityType" AND cr."entityId" = $2
			ORDER BY cr."createdAt" DESC
			LIMIT 300`, et, eid)
		if err == nil {
			for rr.Next() {
				var kind, username, status string
				var cr time.Time
				if rr.Scan(&kind, &cr, &username, &status) == nil {
					entry := map[string]any{
						"username": displayUserLabel(username, status),
						"date":     httpapi.FormatDate(cr),
					}
					switch kind {
					case "like":
						likedBy = append(likedBy, entry)
					case "dislike":
						dislikedBy = append(dislikedBy, entry)
					case "star":
						starredBy = append(starredBy, entry)
					}
				}
			}
			rr.Close()
		}

		httpapi.OK(w, map[string]any{
			"id":         row.ID,
			"entityType": row.EntityType,
			"category":   row.Category,
			"title":      row.Title,
			"thumbnail":  row.Thumbnail,
			"subtitle":   row.Subtitle,
			"date":       row.Date,
			"url":        row.URL,
			"views":      metric.Views,
			"likes":      metric.Likes,
			"dislikes":   metric.Dislikes,
			"stars":      metric.Stars,
			"comments":   totalComments,
			"viewers":    viewers,
			"likedBy":    likedBy,
			"dislikedBy": dislikedBy,
			"starredBy":  starredBy,
			"discussion": discussion,
		})
	})

	return r
}
