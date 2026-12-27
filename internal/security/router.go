package security

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/httpapi"
)

func Router(pool *pgxpool.Pool, policy *Policy, defense *ActiveDefense, authMW func(http.Handler) http.Handler, allowManage func(http.Handler) http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(authMW)
	r.Use(allowManage)

	r.Get("/status", func(w http.ResponseWriter, r *http.Request) {
		since := time.Now().UTC().Add(-24 * time.Hour)
		var events24h, highEvents24h, activeBlocks, sessionsActive, quarantinedFiles int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "SecurityEvent" WHERE "createdAt">=$1`, since).Scan(&events24h)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "SecurityEvent" WHERE "createdAt">=$1 AND "severity" IN ('high','critical')`, since).Scan(&highEvents24h)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "SecurityBlock" WHERE "revokedAt" IS NULL AND "expiresAt">now()`).Scan(&activeBlocks)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "SecuritySession" WHERE "revokedAt" IS NULL`).Scan(&sessionsActive)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "FileScanRecord" WHERE "verdict"='quarantined'`).Scan(&quarantinedFiles)
		st := policy.Status()
		st["stats"] = map[string]int{
			"events24h":        events24h,
			"highEvents24h":    highEvents24h,
			"activeBlocks":     activeBlocks,
			"sessionsActive":   sessionsActive,
			"quarantinedFiles": quarantinedFiles,
		}
		httpapi.OK(w, st)
	})

	r.Get("/events", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 50, 200)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "SecurityEvent"`).Scan(&total)
		rows, err := pool.Query(r.Context(), `
			SELECT "id","requestId","actorUsername","action","resource","severity","riskScore","decision","metadata","createdAt"
			FROM "SecurityEvent" ORDER BY "createdAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err != nil {
			httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, action, severity, decision string
			var reqID, actor, resource *string
			var risk int
			var metaRaw []byte
			var cr time.Time
			if rows.Scan(&id, &reqID, &actor, &action, &resource, &severity, &risk, &decision, &metaRaw, &cr) == nil {
				var meta any
				_ = json.Unmarshal(metaRaw, &meta)
				items = append(items, map[string]any{
					"id": id, "requestId": reqID, "actorUsername": actor, "action": action,
					"resource": resource, "severity": severity, "riskScore": risk, "decision": decision,
					"metadata": meta, "createdAt": httpapi.FormatISO(cr),
				})
			}
		}
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.Delete("/events/history", func(w http.ResponseWriter, r *http.Request) {
		tag, err := pool.Exec(r.Context(), `DELETE FROM "SecurityEvent"`)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to clear security events", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected()})
	})

	r.Get("/blocks", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `
			SELECT "id","subjectType","subjectHash","reason","severity","expiresAt","createdBy","createdAt","revokedAt","revokeReason"
			FROM "SecurityBlock" ORDER BY "createdAt" DESC LIMIT 100`)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, st, sh, reason, sev string
			var createdBy, revokeReason *string
			var exp, cr time.Time
			var revAt *time.Time
			if rows.Scan(&id, &st, &sh, &reason, &sev, &exp, &createdBy, &cr, &revAt, &revokeReason) == nil {
				out = append(out, map[string]any{
					"id": id, "subjectType": st, "subjectHash": sh, "reason": reason, "severity": sev,
					"createdBy": createdBy, "expiresAt": httpapi.FormatISO(exp), "createdAt": httpapi.FormatISO(cr),
					"revokedAt": httpapi.FormatISOPtr(revAt), "revokeReason": revokeReason,
				})
			}
		}
		httpapi.OK(w, out)
	})

	r.Delete("/blocks/history", func(w http.ResponseWriter, r *http.Request) {
		tag, err := pool.Exec(r.Context(), `DELETE FROM "SecurityBlock" WHERE "revokedAt" IS NOT NULL OR "expiresAt" <= now()`)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to clear block history", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected()})
	})

	r.Post("/blocks", func(w http.ResponseWriter, r *http.Request) {
		if !policy.Features.ActiveDefense {
			httpapi.Fail(w, http.StatusConflict, "Security active defense is disabled", "SECURITY_DISABLED")
			return
		}
		var body struct {
			SubjectType  string `json:"subjectType"`
			SubjectValue string `json:"subjectValue"`
			SubjectHash  string `json:"subjectHash"`
			Reason       string `json:"reason"`
			Severity     string `json:"severity"`
			TTLMinutes   int    `json:"ttlMinutes"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || len(strings.TrimSpace(body.Reason)) < 3 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		sh := strings.TrimSpace(body.SubjectHash)
		if sh == "" && strings.TrimSpace(body.SubjectValue) != "" {
			sh = HashValue(policy.Cfg.SecurityHashPepper, strings.TrimSpace(body.SubjectValue))
		}
		if sh == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "subjectValue or subjectHash is required", "VALIDATION_ERROR")
			return
		}
		if body.Severity == "" {
			body.Severity = "medium"
		}
		if body.TTLMinutes <= 0 {
			body.TTLMinutes = 60
		}
		if body.TTLMinutes > 10080 {
			body.TTLMinutes = 10080
		}
		ttl := time.Duration(body.TTLMinutes) * time.Minute
		exp := time.Now().UTC().Add(ttl)
		id := uuid.NewString()
		sc := FromContext(r.Context())
		createdBy := ""
		if sc != nil {
			createdBy = sc.ActorUsername
		}
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "SecurityBlock" ("id","subjectType","subjectHash","reason","severity","expiresAt","createdBy","createdAt")
			VALUES ($1,$2,$3,$4,$5,$6,$7,now())`, id, body.SubjectType, sh, body.Reason, body.Severity, exp, createdBy)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to create block", "INTERNAL_SERVER_ERROR")
			return
		}
		defense.BanInMemory(BlockSubjectType(body.SubjectType), sh, body.Reason, body.Severity, ttl)
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{
			"id": id, "subjectType": body.SubjectType, "subjectHash": sh, "reason": body.Reason,
			"severity": body.Severity, "expiresAt": httpapi.FormatISO(exp), "createdBy": createdBy,
		})
	})

	revokeBlock := func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		var body struct {
			Reason string `json:"reason"`
		}
		_ = httpapi.DecodeJSON(r, &body)
		if body.Reason == "" {
			body.Reason = "Manual unblock"
		}
		var st, sh string
		err := pool.QueryRow(r.Context(), `UPDATE "SecurityBlock" SET "revokedAt"=now(),"revokeReason"=$2 WHERE "id"=$1 RETURNING "subjectType","subjectHash"`, id, body.Reason).Scan(&st, &sh)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Block not found", "NOT_FOUND")
			return
		}
		defense.UnbanInMemory(BlockSubjectType(st), sh)
		httpapi.OK(w, map[string]any{"id": id, "revoked": true})
	}
	r.Delete("/blocks/{id}", revokeBlock)
	r.Post("/blocks/{id}/revoke", revokeBlock)

	r.Get("/sessions", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `
			SELECT s."id",s."userId",s."ipHash",s."userAgentHash",s."createdAt",s."lastSeenAt",s."revokedAt",s."revokeReason",
			       u."username",u."email",u."role"::text,u."level",u."track"::text,u."accountStatus"::text
			FROM "SecuritySession" s JOIN "User" u ON u."id"=s."userId"
			ORDER BY s."lastSeenAt" DESC LIMIT 100`)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, uid, ipHash, uaHash, uname, email, role, track, status string
			var revReason *string
			var level int
			var cr, lastSeen time.Time
			var revAt *time.Time
			if rows.Scan(&id, &uid, &ipHash, &uaHash, &cr, &lastSeen, &revAt, &revReason, &uname, &email, &role, &level, &track, &status) == nil {
				out = append(out, map[string]any{
					"id": id, "userId": uid, "ipHash": ipHash, "userAgentHash": uaHash,
					"createdAt": httpapi.FormatISO(cr), "lastSeenAt": httpapi.FormatISO(lastSeen),
					"revokedAt": httpapi.FormatISOPtr(revAt), "revokeReason": revReason,
					"user": map[string]any{
						"id": uid, "username": uname, "email": email, "role": role,
						"level": level, "track": track, "accountStatus": status,
					},
				})
			}
		}
		httpapi.OK(w, out)
	})

	r.Post("/sessions/{id}/revoke", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		var body struct {
			Reason string `json:"reason"`
		}
		_ = httpapi.DecodeJSON(r, &body)
		if body.Reason == "" {
			body.Reason = "Manual session revoke"
		}
		tag, _ := pool.Exec(r.Context(), `UPDATE "SecuritySession" SET "revokedAt"=now(),"revokeReason"=$2 WHERE "id"=$1 AND "revokedAt" IS NULL`, id, body.Reason)
		_, _ = pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "sessionId"=$1`, id)
		httpapi.OK(w, map[string]any{"count": tag.RowsAffected(), "revoked": true})
	})

	r.Delete("/sessions/history", func(w http.ResponseWriter, r *http.Request) {
		tag, err := pool.Exec(r.Context(), `DELETE FROM "SecuritySession" WHERE "revokedAt" IS NOT NULL`)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to clear session history", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected()})
	})

	r.Get("/file-scans", func(w http.ResponseWriter, r *http.Request) {
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
				limit = n
			}
		}
		rows, err := pool.Query(r.Context(), `
			SELECT "id","objectPath","sha256","mime","size","verdict","provider","metadata","createdAt"
			FROM "FileScanRecord" ORDER BY "createdAt" DESC LIMIT $1`, limit)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, objPath, sha, mime, verdict string
			var size int
			var provider *string
			var metaRaw []byte
			var cr time.Time
			if rows.Scan(&id, &objPath, &sha, &mime, &size, &verdict, &provider, &metaRaw, &cr) == nil {
				var meta any
				_ = json.Unmarshal(metaRaw, &meta)
				out = append(out, map[string]any{
					"id": id, "objectPath": objPath, "sha256": sha, "mime": mime,
					"size": size, "verdict": verdict, "provider": provider,
					"metadata": meta, "createdAt": httpapi.FormatISO(cr),
				})
			}
		}
		httpapi.OK(w, out)
	})

	r.Delete("/file-scans/history", func(w http.ResponseWriter, r *http.Request) {
		tag, err := pool.Exec(r.Context(), `DELETE FROM "FileScanRecord"`)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to clear file scan history", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected()})
	})

	r.Get("/hash", func(w http.ResponseWriter, r *http.Request) {
		val := strings.TrimSpace(r.URL.Query().Get("value"))
		if val == "" {
			httpapi.Fail(w, http.StatusBadRequest, "value query is required", "VALIDATION_ERROR")
			return
		}
		httpapi.OK(w, map[string]string{"hash": HashValue(policy.Cfg.SecurityHashPepper, val)})
	})

	return r
}
