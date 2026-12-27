package security

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type EventInput struct {
	Action     string
	Resource   string
	ResourceID string
	Severity   string
	RiskScore  int
	Decision   string
	Metadata   map[string]any
}

type queuedEvent struct {
	requestID     string
	actorID       string
	actorUsername string
	sessionID     string
	ipHash        string
	userAgentHash string
	action        string
	resource      string
	resourceID    string
	severity      string
	riskScore     int
	decision      string
	metadata      []byte
}

const (
	maxAuditQueue      = 500
	auditFlushBatch    = 50
	auditFlushInterval = 5 * time.Second
)

type Auditor struct {
	policy   *Policy
	pool     *pgxpool.Pool
	mu       sync.Mutex
	queue    []queuedEvent
	flushing bool
	timer    *time.Timer
	opsMu    sync.Mutex
	opsQueue []map[string]any
}

func NewAuditor(policy *Policy, pool *pgxpool.Pool) *Auditor {
	return &Auditor{
		policy: policy,
		pool:   pool,
		queue:  make([]queuedEvent, 0, 64),
	}
}

func (a *Auditor) Record(sc *RequestContext, input EventInput) {
	if a == nil || !a.policy.Features.Audit {
		return
	}
	meta := make(map[string]any, len(input.Metadata)+4)
	for k, v := range input.Metadata {
		meta[k] = v
	}
	ev := queuedEvent{
		action:     input.Action,
		resource:   input.Resource,
		resourceID: input.ResourceID,
		severity:   input.Severity,
		riskScore:  input.RiskScore,
		decision:   input.Decision,
	}
	if ev.severity == "" {
		ev.severity = "low"
	}
	if ev.decision == "" {
		ev.decision = "audit"
	}
	if sc != nil {
		ev.requestID = sc.RequestID
		ev.actorID = sc.ActorID
		ev.actorUsername = sc.ActorUsername
		ev.sessionID = sc.SessionID
		ev.ipHash = sc.IPHash
		ev.userAgentHash = sc.UserAgentHash
		if ev.riskScore == 0 {
			ev.riskScore = sc.RiskScore
		}
		meta["path"] = sc.Path
		meta["method"] = sc.Method
		meta["routeGroup"] = sc.RouteGroup
		sigKeys := make([]string, 0, len(sc.Signals))
		for _, s := range sc.Signals {
			sigKeys = append(sigKeys, s.Key)
		}
		meta["signals"] = sigKeys
	}
	safeMeta := ToSafeMetadata(meta)
	metaJSON, _ := json.Marshal(safeMeta)
	ev.metadata = metaJSON

	a.mu.Lock()
	if len(a.queue) >= maxAuditQueue {
		a.queue = a.queue[1:]
	}
	a.queue = append(a.queue, ev)
	shouldFlush := len(a.queue) >= auditFlushBatch
	if !shouldFlush && a.timer == nil {
		a.timer = time.AfterFunc(auditFlushInterval, func() {
			a.mu.Lock()
			a.timer = nil
			a.mu.Unlock()
			a.Flush(context.Background())
		})
	}
	a.mu.Unlock()

	if shouldFlush {
		go a.Flush(context.Background())
	}
	if ev.severity == "high" || ev.severity == "critical" {
		a.enqueueOpsIncident(sc, ev)
	}
}

func (a *Auditor) enqueueOpsIncident(sc *RequestContext, ev queuedEvent) {
	if a.policy.Cfg.OpsIngestURL == "" || a.policy.Cfg.OpsIngestSecret == "" {
		return
	}
	path := "/"
	if sc != nil && sc.Path != "" {
		path = sc.Path
		if len(path) > 120 {
			path = path[:120]
		}
	}
	incident := map[string]any{
		"timestamp":  time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		"source":     "morneven-backend",
		"category":   ev.action,
		"severity":   ev.severity,
		"action":     ev.decision,
		"sourceIp":   "masked",
		"targetPath": path,
		"riskScore":  ev.riskScore,
		"hitCount":   1,
		"detail":     ev.action,
	}
	a.opsMu.Lock()
	if len(a.opsQueue) < 80 {
		a.opsQueue = append(a.opsQueue, incident)
	}
	a.opsMu.Unlock()
}

func (a *Auditor) Flush(ctx context.Context) {
	if a == nil {
		return
	}
	a.flushOps(ctx)
	if a.pool == nil {
		return
	}
	a.mu.Lock()
	if a.flushing || len(a.queue) == 0 {
		a.mu.Unlock()
		return
	}
	a.flushing = true
	n := len(a.queue)
	if n > 100 {
		n = 100
	}
	batch := make([]queuedEvent, n)
	copy(batch, a.queue[:n])
	a.queue = a.queue[n:]
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		a.flushing = false
		a.mu.Unlock()
	}()

	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := a.pool.Begin(qCtx)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback(qCtx) }()
	for _, ev := range batch {
		_, err := tx.Exec(qCtx, `
			INSERT INTO "SecurityEvent" ("id","requestId","actorId","actorUsername","sessionId","ipHash","userAgentHash","action","resource","resourceId","severity","riskScore","decision","metadata","createdAt")
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,now())`,
			uuid.NewString(),
			nullStr(ev.requestID),
			nullStr(ev.actorID),
			nullStr(ev.actorUsername),
			nullStr(ev.sessionID),
			nullStr(ev.ipHash),
			nullStr(ev.userAgentHash),
			ev.action,
			nullStr(ev.resource),
			nullStr(ev.resourceID),
			ev.severity,
			ev.riskScore,
			ev.decision,
			ev.metadata,
		)
		if err != nil {
			return
		}
	}
	_ = tx.Commit(qCtx)
}

func (a *Auditor) flushOps(ctx context.Context) {
	if a.policy.Cfg.OpsIngestURL == "" || a.policy.Cfg.OpsIngestSecret == "" {
		return
	}
	a.opsMu.Lock()
	if len(a.opsQueue) == 0 {
		a.opsMu.Unlock()
		return
	}
	batch := a.opsQueue
	a.opsQueue = nil
	a.opsMu.Unlock()

	payload, err := json.Marshal(map[string]any{"incidents": batch})
	if err != nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, a.policy.Cfg.OpsIngestURL, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ops-Ingest-Secret", a.policy.Cfg.OpsIngestSecret)
	resp, err := ProxyHTTPClient(3 * time.Second).Do(req)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// WriteAudit writes an entry into "AuditLog" using either a pool or an active transaction.
func WriteAudit(ctx context.Context, exec interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, actor, action, entity, entityID string, metadata any) error {
	var metaJSON []byte
	if metadata != nil {
		metaJSON, _ = json.Marshal(metadata)
	} else {
		metaJSON = []byte("null")
	}
	_, err := exec.Exec(ctx, `
		INSERT INTO "AuditLog" ("id","actor","action","entity","entityId","metadata","createdAt")
		VALUES ($1,$2,$3,$4,$5,$6,now())`,
		uuid.NewString(),
		nullStr(actor),
		action,
		entity,
		nullStr(entityID),
		metaJSON,
	)
	return err
}
