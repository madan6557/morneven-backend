package activity

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
)

const sixHours = 6 * time.Hour

type visitKey struct {
	visitorKey  string
	bucketStart time.Time
}

type pendingVisit struct {
	userID      string
	visitorKey  string
	bucketStart time.Time
	hits        int
	lastSeenAt  time.Time
}

const maxPendingVisits = 5000

type SiteVisits struct {
	pool   *pgxpool.Pool
	mu     sync.Mutex
	counts map[visitKey]*pendingVisit
}

func NewSiteVisits(pool *pgxpool.Pool) *SiteVisits {
	return &SiteVisits{
		pool:   pool,
		counts: make(map[visitKey]*pendingVisit),
	}
}

// floorSiteVisitBucket aligns a timestamp down to a 6-hour UTC boundary, matching site-visits.ts.
func floorSiteVisitBucket(t time.Time) time.Time {
	u := t.UTC()
	ms := u.UnixMilli()
	step := sixHours.Milliseconds()
	floored := (ms / step) * step
	if ms < 0 && ms%step != 0 {
		floored -= step
	}
	return time.UnixMilli(floored).UTC()
}

func (sv *SiteVisits) Record(u *auth.AuthUser) {
	if sv == nil || u == nil || u.ID == "" || u.ID == "guest" {
		return
	}
	now := time.Now().UTC()
	bucketStart := floorSiteVisitBucket(now)
	visitorKey := "user:" + u.ID
	if u.SessionID != "" {
		visitorKey = "session:" + u.SessionID
	}
	key := visitKey{visitorKey: visitorKey, bucketStart: bucketStart}

	sv.mu.Lock()
	if cur, ok := sv.counts[key]; ok {
		cur.hits++
		if now.After(cur.lastSeenAt) {
			cur.lastSeenAt = now
		}
	} else if len(sv.counts) < maxPendingVisits {
		sv.counts[key] = &pendingVisit{
			userID:      u.ID,
			visitorKey:  visitorKey,
			bucketStart: bucketStart,
			hits:        1,
			lastSeenAt:  now,
		}
	}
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
	sv.counts = make(map[visitKey]*pendingVisit)
	sv.mu.Unlock()

	for _, v := range batch {
		_, _ = sv.pool.Exec(ctx, `
			INSERT INTO "SiteVisitEvent" ("id","userId","visitorKey","bucketStart","hits","createdAt","lastSeenAt")
			VALUES ($1,$2,$3,$4,$5,now(),$6)
			ON CONFLICT ("visitorKey","bucketStart") DO UPDATE
			SET "hits"="SiteVisitEvent"."hits"+EXCLUDED."hits",
			    "lastSeenAt"=GREATEST("SiteVisitEvent"."lastSeenAt", EXCLUDED."lastSeenAt")`,
			uuid.NewString(), v.userID, v.visitorKey, v.bucketStart, v.hits, v.lastSeenAt)
	}
}
