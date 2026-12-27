package security

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type BlockSubjectType string

const (
	SubjectIP      BlockSubjectType = "ip"
	SubjectUser    BlockSubjectType = "user"
	SubjectSession BlockSubjectType = "session"
	SubjectCustom  BlockSubjectType = "custom"
)

type ActiveBlock struct {
	ID          string           `json:"id"`
	SubjectType BlockSubjectType `json:"subjectType"`
	SubjectHash string           `json:"subjectHash"`
	Reason      string           `json:"reason"`
	Severity    string           `json:"severity"`
	ExpiresAt   time.Time        `json:"expiresAt"`
}

type strikeState struct {
	count   int
	resetAt time.Time
}

const (
	maxCacheEntries    = 5000
	dbSyncInterval     = 30 * time.Second
	strikeWindow       = 10 * time.Minute
	strikeBanThreshold = 5
)

type ActiveDefense struct {
	policy *Policy
	pool   *pgxpool.Pool
	mu     sync.Mutex
	blocks map[string]ActiveBlock
	order  []string
	strike map[string]strikeState
	lastDB time.Time
	syncing bool
}

func NewActiveDefense(policy *Policy, pool *pgxpool.Pool) *ActiveDefense {
	return &ActiveDefense{
		policy: policy,
		pool:   pool,
		blocks: make(map[string]ActiveBlock),
		strike: make(map[string]strikeState),
	}
}

func blockKey(st BlockSubjectType, hash string) string {
	return string(st) + ":" + hash
}

func (ad *ActiveDefense) evictIfFull() {
	for len(ad.blocks) >= maxCacheEntries && len(ad.order) > 0 {
		oldest := ad.order[0]
		ad.order = ad.order[1:]
		delete(ad.blocks, oldest)
	}
	if len(ad.strike) >= maxCacheEntries {
		now := time.Now()
		for k, v := range ad.strike {
			if now.After(v.resetAt) {
				delete(ad.strike, k)
			}
		}
		for k := range ad.strike {
			if len(ad.strike) < maxCacheEntries {
				break
			}
			delete(ad.strike, k)
		}
	}
}

func (ad *ActiveDefense) SyncFromDB(ctx context.Context, force bool) {
	if ad == nil || !ad.policy.Features.ActiveDefense || ad.pool == nil {
		return
	}
	now := time.Now()
	ad.mu.Lock()
	if ad.syncing || (!force && now.Sub(ad.lastDB) < dbSyncInterval) {
		ad.mu.Unlock()
		return
	}
	ad.syncing = true
	ad.lastDB = now
	ad.mu.Unlock()

	defer func() {
		ad.mu.Lock()
		ad.syncing = false
		ad.mu.Unlock()
	}()

	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := ad.pool.Query(qCtx, `
		SELECT "id", "subjectType", "subjectHash", "reason", "severity", "expiresAt"
		FROM "SecurityBlock"
		WHERE "revokedAt" IS NULL AND "expiresAt" > now()
		ORDER BY "createdAt" DESC
		LIMIT 1000`)
	if err != nil {
		return
	}
	defer rows.Close()

	var loaded []ActiveBlock
	for rows.Next() {
		var b ActiveBlock
		var st string
		if err := rows.Scan(&b.ID, &st, &b.SubjectHash, &b.Reason, &b.Severity, &b.ExpiresAt); err == nil {
			b.SubjectType = BlockSubjectType(st)
			loaded = append(loaded, b)
		}
	}

	ad.mu.Lock()
	defer ad.mu.Unlock()
	for _, b := range loaded {
		k := blockKey(b.SubjectType, b.SubjectHash)
		if _, exists := ad.blocks[k]; !exists {
			ad.evictIfFull()
			ad.order = append(ad.order, k)
		}
		ad.blocks[k] = b
	}
	for k, v := range ad.blocks {
		if now.After(v.ExpiresAt) {
			delete(ad.blocks, k)
		}
	}
}

func (ad *ActiveDefense) FindBlockInMemory(st BlockSubjectType, hash string) *ActiveBlock {
	if ad == nil || !ad.policy.Features.ActiveDefense || hash == "" {
		return nil
	}
	now := time.Now()
	ad.mu.Lock()
	needSync := ad.pool != nil && now.Sub(ad.lastDB) >= dbSyncInterval && !ad.syncing
	k := blockKey(st, hash)
	entry, ok := ad.blocks[k]
	if ok && now.After(entry.ExpiresAt) {
		delete(ad.blocks, k)
		ok = false
	}
	ad.mu.Unlock()

	if needSync {
		go ad.SyncFromDB(context.Background(), false)
	}
	if !ok {
		return nil
	}
	return &entry
}

func (ad *ActiveDefense) FindRequestBlock(sc *RequestContext) *ActiveBlock {
	if sc == nil {
		return nil
	}
	return ad.FindBlockInMemory(SubjectIP, sc.IPHash)
}

func (ad *ActiveDefense) BanInMemory(st BlockSubjectType, hash, reason, severity string, ttl time.Duration) *ActiveBlock {
	if ad == nil || !ad.policy.Features.ActiveDefense || hash == "" {
		return nil
	}
	if ttl <= 0 {
		ttl = time.Duration(ad.policy.Cfg.SecurityBlockTTLMs) * time.Millisecond
	}
	if severity == "" {
		severity = "high"
	}
	entry := ActiveBlock{
		ID:          fmt.Sprintf("mem-%d-%06x", time.Now().UnixMilli(), rand.Intn(0xffffff)),
		SubjectType: st,
		SubjectHash: hash,
		Reason:      reason,
		Severity:    severity,
		ExpiresAt:   time.Now().Add(ttl),
	}
	k := blockKey(st, hash)
	ad.mu.Lock()
	if _, exists := ad.blocks[k]; !exists {
		ad.evictIfFull()
		ad.order = append(ad.order, k)
	}
	ad.blocks[k] = entry
	ad.mu.Unlock()
	return &entry
}

func (ad *ActiveDefense) RecordStrike(ipHash, reason string, weight int) bool {
	if ad == nil || !ad.policy.Features.ActiveDefense || ipHash == "" {
		return false
	}
	if weight <= 0 {
		weight = 1
	}
	now := time.Now()
	ad.mu.Lock()
	st, ok := ad.strike[ipHash]
	nextCount := weight
	if ok && now.Before(st.resetAt) {
		nextCount = st.count + weight
	}
	if !ok {
		ad.evictIfFull()
	}
	ad.strike[ipHash] = strikeState{count: nextCount, resetAt: now.Add(strikeWindow)}
	shouldBan := nextCount >= strikeBanThreshold
	if shouldBan {
		delete(ad.strike, ipHash)
	}
	ad.mu.Unlock()

	if shouldBan {
		ad.BanInMemory(SubjectIP, ipHash, fmt.Sprintf("Auto-ban (%d strikes): %s", nextCount, reason), "high", 0)
		return true
	}
	return false
}

func (ad *ActiveDefense) UnbanInMemory(st BlockSubjectType, hash string) {
	if ad == nil || hash == "" {
		return
	}
	ad.mu.Lock()
	delete(ad.blocks, blockKey(st, hash))
	ad.mu.Unlock()
}
