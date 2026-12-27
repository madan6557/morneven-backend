package memberbots

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

const (
	pairingLifetime = 10 * time.Minute
	botLeaseDur     = 2 * time.Minute
	botJobLifetime  = 15 * time.Minute
)

func SecretDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func IssueSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func ownedBotLimit(level int) int {
	if level >= 7 {
		return -1
	}
	if level == 6 {
		return 3
	}
	if level >= 4 {
		return 2
	}
	if level == 3 {
		return 1
	}
	return 0
}

func listOwnedBots(r *http.Request, pool *pgxpool.Pool, ownerID string) []map[string]any {
	rows, err := pool.Query(r.Context(), `
		SELECT b."id",b."name",b."runtime"::text,b."description",b."loreCharacterId",b."active",b."allowMemberChat",b."allowContent",
		       b."telegramOwnerUserId",b."config",u."username",c."tokenDigest",c."lastSeenAt",b."createdAt"
		FROM "MemberBot" b
		LEFT JOIN "User" u ON u."id"=b."accountId"
		LEFT JOIN "MemberBotConnection" c ON c."botId"=b."id"
		WHERE b."ownerId"=$1 ORDER BY b."createdAt" ASC`, ownerID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, desc string
		var runtime, loreID, tgOwner, uname, tokDig *string
		var active, memberChat, content bool
		var cfgRaw []byte
		var lastSeen *time.Time
		var cr time.Time
		if rows.Scan(&id, &name, &runtime, &desc, &loreID, &active, &memberChat, &content, &tgOwner, &cfgRaw, &uname, &tokDig, &lastSeen, &cr) == nil {
			var cfgObj any = map[string]any{"files": []any{}, "schedules": []any{}}
			if len(cfgRaw) > 0 {
				_ = json.Unmarshal(cfgRaw, &cfgObj)
			}
			conn := lastSeen != nil && time.Since(*lastSeen) < 45*time.Second
			out = append(out, map[string]any{
				"id": id, "name": name, "runtime": runtime, "description": desc,
				"loreCharacterId": loreID, "active": active, "allowMemberChat": memberChat,
				"allowContent": content, "telegramOwnerUserId": tgOwner, "config": cfgObj,
				"username": uname, "paired": tokDig != nil && *tokDig != "",
				"connected": conn, "online": conn,
				"lastSeenAt": httpapi.FormatISOPtr(lastSeen), "createdAt": httpapi.FormatISO(cr),
			})
		}
	}
	return out
}

func OwnedRouter(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			if u == nil || u.Role == "guest" {
				httpapi.Fail(w, http.StatusForbidden, "A Morneven member account is required", "FORBIDDEN")
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	})

	r.Get("/directory", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		rows, err := pool.Query(r.Context(), `
			SELECT b."id",b."name",b."description",u."username"
			FROM "MemberBot" b LEFT JOIN "User" u ON u."id"=b."accountId"
			WHERE b."active"=true AND (b."ownerId"=$1 OR b."allowMemberChat"=true)
			ORDER BY b."name" ASC LIMIT 200`, u.ID)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, desc string
			var uname *string
			if rows.Scan(&id, &name, &desc, &uname) == nil {
				out = append(out, map[string]any{"id": id, "name": name, "description": desc, "username": uname})
			}
		}
		httpapi.OK(w, out)
	})

	r.Group(func(pr chi.Router) {
		pr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if ownedBotLimit(auth.UserFromContext(r.Context()).Level) == 0 {
					httpapi.Fail(w, http.StatusForbidden, "Bot Manager requires PL3 or higher", "FORBIDDEN")
					return
				}
				next.ServeHTTP(w, r)
			})
		})

		pr.Get("/", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, listOwnedBots(r, pool, auth.UserFromContext(r.Context()).ID))
		})

		pr.Get("/overview", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var lim any
			if l := ownedBotLimit(u.Level); l >= 0 {
				lim = l
			}
			httpapi.OK(w, map[string]any{"bots": listOwnedBots(r, pool, u.ID), "limit": lim})
		})

		pr.Get("/lore-characters", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			rows, err := pool.Query(r.Context(), `SELECT "id","name" FROM "LoreItem" WHERE "category"='character' AND "creatorId"=$1 ORDER BY "name" ASC`, u.ID)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			defer rows.Close()
			out := []map[string]any{}
			for rows.Next() {
				var id, name string
				if rows.Scan(&id, &name) == nil {
					out = append(out, map[string]any{"id": id, "name": name})
				}
			}
			httpapi.OK(w, out)
		})

		pr.Post("/runtime-pairing", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Runtime string `json:"runtime"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || (body.Runtime != "openclaw" && body.Runtime != "zeroclaw" && body.Runtime != "nanobot") {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Choose a runtime", "VALIDATION_ERROR")
				return
			}
			lim := ownedBotLimit(u.Level)
			if lim > 0 {
				var cnt int
				_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "MemberBot" WHERE "ownerId"=$1`, u.ID).Scan(&cnt)
				if cnt >= lim {
					httpapi.Fail(w, http.StatusConflict, fmt.Sprintf("Kuota %d bot sudah penuh.", lim), "BOT_QUOTA_REACHED")
					return
				}
			}
			code := IssueSecret()
			exp := time.Now().UTC().Add(pairingLifetime)
			_, err := pool.Exec(r.Context(), `
				INSERT INTO "MemberBotRuntimePairing" ("ownerId","runtime","digest","expiresAt")
				VALUES ($1,$2::"MemberBotRuntimeKind",$3,$4)
				ON CONFLICT ("ownerId") DO UPDATE SET "runtime"=$2::"MemberBotRuntimeKind","digest"=$3,"expiresAt"=$4`,
				u.ID, body.Runtime, SecretDigest(code), exp)
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to issue pairing code", "INTERNAL_SERVER_ERROR")
				return
			}
			httpapi.OK(w, map[string]any{"code": code, "expiresAt": httpapi.FormatISO(exp)})
		})

		pr.Post("/", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Name                string         `json:"name"`
				Description         string         `json:"description"`
				LoreCharacterID     *string        `json:"loreCharacterId"`
				AllowMemberChat     bool           `json:"allowMemberChat"`
				AllowContent        bool           `json:"allowContent"`
				TelegramOwnerUserID *string        `json:"telegramOwnerUserId"`
				Config              map[string]any `json:"config"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || len(strings.TrimSpace(body.Name)) < 2 {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid bot settings", "VALIDATION_ERROR")
				return
			}
			lim := ownedBotLimit(u.Level)
			if lim > 0 {
				var cnt int
				_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "MemberBot" WHERE "ownerId"=$1`, u.ID).Scan(&cnt)
				if cnt >= lim {
					httpapi.Fail(w, http.StatusConflict, fmt.Sprintf("Kuota %d bot sudah penuh.", lim), "BOT_QUOTA_REACHED")
					return
				}
			}
			if body.Config == nil {
				body.Config = map[string]any{"files": []any{}, "schedules": []any{}}
			}
			cfgJSON, _ := json.Marshal(body.Config)
			id := uuid.NewString()
			_, err := pool.Exec(r.Context(), `
				INSERT INTO "MemberBot" ("id","ownerId","name","description","loreCharacterId","active","allowMemberChat","allowContent","telegramOwnerUserId","config","createdAt","updatedAt")
				VALUES ($1,$2,$3,$4,$5,false,$6,$7,$8,$9,now(),now())`,
				id, u.ID, strings.TrimSpace(body.Name), body.Description, body.LoreCharacterID, body.AllowMemberChat, body.AllowContent, body.TelegramOwnerUserID, cfgJSON)
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to create bot", "INTERNAL_SERVER_ERROR")
				return
			}
			httpapi.OKStatus(w, http.StatusCreated, map[string]any{
				"id": id, "name": strings.TrimSpace(body.Name), "description": body.Description,
				"active": false, "allowMemberChat": body.AllowMemberChat, "allowContent": body.AllowContent,
				"config": body.Config, "paired": false, "online": false,
			})
		})

		pr.Patch("/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var exists string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).Scan(&exists) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			var body map[string]any
			if err := httpapi.DecodeJSON(r, &body); err != nil {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid bot settings", "VALIDATION_ERROR")
				return
			}
			if v, ok := body["name"].(string); ok && len(strings.TrimSpace(v)) >= 2 {
				_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "name"=$2,"updatedAt"=now() WHERE "id"=$1`, id, strings.TrimSpace(v))
			}
			if v, ok := body["description"].(string); ok {
				_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "description"=$2,"updatedAt"=now() WHERE "id"=$1`, id, v)
			}
			if v, ok := body["allowMemberChat"].(bool); ok {
				_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "allowMemberChat"=$2,"updatedAt"=now() WHERE "id"=$1`, id, v)
			}
			if v, ok := body["allowContent"].(bool); ok {
				_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "allowContent"=$2,"updatedAt"=now() WHERE "id"=$1`, id, v)
			}
			if _, ok := body["loreCharacterId"]; ok {
				_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "loreCharacterId"=$2,"updatedAt"=now() WHERE "id"=$1`, id, body["loreCharacterId"])
			}
			if _, ok := body["telegramOwnerUserId"]; ok {
				_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "telegramOwnerUserId"=$2,"updatedAt"=now() WHERE "id"=$1`, id, body["telegramOwnerUserId"])
			}
			if v, ok := body["config"]; ok {
				cfgJSON, _ := json.Marshal(v)
				_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "config"=$2,"updatedAt"=now() WHERE "id"=$1`, id, cfgJSON)
			}
			for _, b := range listOwnedBots(r, pool, u.ID) {
				if b["id"] == id {
					httpapi.OK(w, b)
					return
				}
			}
			httpapi.OK(w, map[string]any{"id": id})
		})

		pr.Get("/{id}/backup", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var name, desc string
			var loreID, tgOwner *string
			var cfgRaw []byte
			if pool.QueryRow(r.Context(), `SELECT "name","description","config","loreCharacterId","telegramOwnerUserId" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).
				Scan(&name, &desc, &cfgRaw, &loreID, &tgOwner) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			var cfgObj any
			_ = json.Unmarshal(cfgRaw, &cfgObj)
			httpapi.OK(w, map[string]any{
				"version": 1, "name": name, "description": desc, "config": cfgObj,
				"loreCharacterId": loreID, "telegramOwnerUserId": tgOwner,
			})
		})

		pr.Get("/{id}/activity", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var exists string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).Scan(&exists) != nil && !auth.HasPL7MaintenanceAccess(u) {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			rows, err := pool.Query(r.Context(), `SELECT "id","actor","action","entity","entityId","metadata","createdAt" FROM "AuditLog" WHERE "entity"='MemberBot' AND "entityId"=$1 ORDER BY "createdAt" DESC LIMIT 100`, id)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			defer rows.Close()
			out := []map[string]any{}
			for rows.Next() {
				var aid, actor, action, entity string
				var eid *string
				var metaRaw []byte
				var cr time.Time
				if rows.Scan(&aid, &actor, &action, &entity, &eid, &metaRaw, &cr) == nil {
					var meta any
					_ = json.Unmarshal(metaRaw, &meta)
					out = append(out, map[string]any{"id": aid, "actor": actor, "action": action, "entity": entity, "entityId": eid, "metadata": meta, "createdAt": httpapi.FormatISO(cr)})
				}
			}
			httpapi.OK(w, out)
		})

		pr.Put("/{id}/active", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var body struct {
				Active bool `json:"active"`
			}
			_ = httpapi.DecodeJSON(r, &body)
			var bName string
			var accID *string
			if pool.QueryRow(r.Context(), `SELECT "name","accountId" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).Scan(&bName, &accID) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			if body.Active && (accID == nil || *accID == "") {
				uid := uuid.NewString()
				uname := "bot-" + strings.ReplaceAll(uuid.NewString(), "-", "")
				_, _ = pool.Exec(r.Context(), `INSERT INTO "User" ("id","username","email","passwordHash","isBot","role","accountStatus","level","track","note","createdAt","updatedAt") VALUES ($1,$2,$3,'bot-account',true,'personel','active',1,'executive',$4,now(),now())`, uid, uname, id+"@bots.morneven.invalid", bName)
				accID = &uid
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "MemberBot" SET "active"=$2,"accountId"=$3,"updatedAt"=now() WHERE "id"=$1`, id, body.Active, accID)
			for _, b := range listOwnedBots(r, pool, u.ID) {
				if b["id"] == id {
					httpapi.OK(w, b)
					return
				}
			}
			httpapi.OK(w, map[string]any{"id": id, "active": body.Active})
		})

		pr.Post("/{id}/pairing", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var exists string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).Scan(&exists) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			code := IssueSecret()
			exp := time.Now().UTC().Add(pairingLifetime)
			_, _ = pool.Exec(r.Context(), `
				INSERT INTO "MemberBotConnection" ("botId","pairingDigest","pairingExpires")
				VALUES ($1,$2,$3)
				ON CONFLICT ("botId") DO UPDATE SET "pairingDigest"=$2,"pairingExpires"=$3`, id, SecretDigest(code), exp)
			httpapi.OK(w, map[string]any{"code": code, "expiresAt": httpapi.FormatISO(exp)})
		})

		pr.Delete("/{id}/connection", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var exists string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).Scan(&exists) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			_, _ = pool.Exec(r.Context(), `DELETE FROM "MemberBotConnection" WHERE "botId"=$1`, id)
			httpapi.OK(w, map[string]bool{"revoked": true})
		})

		pr.Get("/{id}/api-tokens", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var exists string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).Scan(&exists) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			rows, err := pool.Query(r.Context(), `
				SELECT "id","name","scope"::text,"createdAt","expiresAt","lastUsedAt"
				FROM "MemberBotApiToken" WHERE "botId"=$1 AND "revokedAt" IS NULL ORDER BY "createdAt" DESC`, id)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			defer rows.Close()
			out := []map[string]any{}
			for rows.Next() {
				var tid, name, scope string
				var cr, exp time.Time
				var lu *time.Time
				if rows.Scan(&tid, &name, &scope, &cr, &exp, &lu) == nil {
					out = append(out, map[string]any{
						"id": tid, "name": name, "scope": scope,
						"createdAt": httpapi.FormatISO(cr), "expiresAt": httpapi.FormatISO(exp),
						"lastUsedAt": httpapi.FormatISOPtr(lu),
					})
				}
			}
			httpapi.OK(w, out)
		})

		pr.Post("/{id}/api-tokens", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var allowContent bool
			if pool.QueryRow(r.Context(), `SELECT "allowContent" FROM "MemberBot" WHERE "id"=$1 AND "ownerId"=$2`, id, u.ID).Scan(&allowContent) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not found", "NOT_FOUND")
				return
			}
			if !allowContent {
				httpapi.Fail(w, http.StatusForbidden, "Enable content access for this bot first", "BOT_CONTENT_FORBIDDEN")
				return
			}
			var body struct {
				Name          string `json:"name"`
				Scope         string `json:"scope"`
				ExpiresInDays int    `json:"expiresInDays"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" || (body.Scope != "read" && body.Scope != "manage") {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid API token settings", "VALIDATION_ERROR")
				return
			}
			if body.ExpiresInDays < 1 || body.ExpiresInDays > 90 {
				body.ExpiresInDays = 30
			}
			tok := "mnbt_" + IssueSecret()
			exp := time.Now().UTC().Add(time.Duration(body.ExpiresInDays) * 24 * time.Hour)
			tid := uuid.NewString()
			_, err := pool.Exec(r.Context(), `
				INSERT INTO "MemberBotApiToken" ("id","botId","name","digest","scope","createdAt","expiresAt")
				VALUES ($1,$2,$3,$4,$5::"MemberBotApiScope",now(),$6)`, tid, id, strings.TrimSpace(body.Name), SecretDigest(tok), body.Scope, exp)
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to create API token", "INTERNAL_SERVER_ERROR")
				return
			}
			_ = security.WriteAudit(r.Context(), pool, u.Username, "bot.api.token.created", "MemberBot", id, map[string]any{"tokenId": tid, "scope": body.Scope})
			httpapi.OKStatus(w, http.StatusCreated, map[string]any{
				"id": tid, "name": strings.TrimSpace(body.Name), "scope": body.Scope,
				"createdAt": httpapi.FormatISO(time.Now().UTC()), "expiresAt": httpapi.FormatISO(exp), "token": tok,
			})
		})

		pr.Delete("/{id}/api-tokens/{tokenId}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			tid := chi.URLParam(r, "tokenId")
			u := auth.UserFromContext(r.Context())
			tag, _ := pool.Exec(r.Context(), `
				UPDATE "MemberBotApiToken" SET "revokedAt"=now()
				WHERE "id"=$1 AND "botId"=$2 AND "revokedAt" IS NULL
				AND EXISTS (SELECT 1 FROM "MemberBot" b WHERE b."id"=$2 AND b."ownerId"=$3)`, tid, id, u.ID)
			if tag.RowsAffected() == 0 {
				httpapi.Fail(w, http.StatusNotFound, "API token not found", "NOT_FOUND")
				return
			}
			_ = security.WriteAudit(r.Context(), pool, u.Username, "bot.api.token.revoked", "MemberBot", id, map[string]any{"tokenId": tid})
			httpapi.OK(w, map[string]bool{"revoked": true})
		})
	})

	return r
}

func RuntimeRouter(pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	})

	r.Post("/pair", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Code string `json:"code"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.Code) != 43 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid pairing code", "VALIDATION_ERROR")
			return
		}
		digest := SecretDigest(body.Code)
		var ownerID, runtimeKind string
		if pool.QueryRow(r.Context(), `DELETE FROM "MemberBotRuntimePairing" WHERE "digest"=$1 AND "expiresAt">now() RETURNING "ownerId","runtime"::text`, digest).Scan(&ownerID, &runtimeKind) == nil {
			tok := IssueSecret()
			botID := uuid.NewString()
			name := map[string]string{"openclaw": "OpenClaw", "zeroclaw": "ZeroClaw", "nanobot": "Nanobot"}[runtimeKind]
			if name == "" {
				name = runtimeKind
			}
			_, err := pool.Exec(r.Context(), `
				INSERT INTO "MemberBot" ("id","ownerId","runtime","name","description","active","allowMemberChat","allowContent","config","createdAt","updatedAt")
				VALUES ($1,$2,$3::"MemberBotRuntimeKind",$4,'',false,false,false,'{"files":[],"schedules":[]}',now(),now())`, botID, ownerID, runtimeKind, name)
			if err == nil {
				_, _ = pool.Exec(r.Context(), `INSERT INTO "MemberBotConnection" ("botId","tokenDigest","lastSeenAt") VALUES ($1,$2,now())`, botID, SecretDigest(tok))
				httpapi.OK(w, map[string]any{"botId": botID, "token": tok})
				return
			}
		}
		tok := IssueSecret()
		var botID string
		if pool.QueryRow(r.Context(), `
			UPDATE "MemberBotConnection" SET "tokenDigest"=$2,"pairingDigest"=NULL,"pairingExpires"=NULL,"lastSeenAt"=now()
			WHERE "pairingDigest"=$1 AND "pairingExpires">now() RETURNING "botId"`, digest, SecretDigest(tok)).Scan(&botID) != nil {
			httpapi.Fail(w, http.StatusUnauthorized, "Pairing code invalid or expired", "INVALID_PAIRING")
			return
		}
		httpapi.OK(w, map[string]any{"botId": botID, "token": tok})
	})

	r.Post("/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		var active bool
		if pool.QueryRow(r.Context(), `
			UPDATE "MemberBotConnection" c SET "lastSeenAt"=now()
			FROM "MemberBot" b WHERE c."botId"=b."id" AND c."tokenDigest"=$1 RETURNING b."active"`, SecretDigest(tok)).Scan(&active) != nil {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		httpapi.OK(w, map[string]any{"active": active, "serverTime": httpapi.FormatISO(time.Now().UTC())})
	})

	r.Get("/config", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		var id, name, desc string
		var runtime, tgOwner, uname *string
		var active, allowChat bool
		var cfgRaw []byte
		if pool.QueryRow(r.Context(), `
			SELECT b."id",b."name",b."description",b."runtime"::text,b."active",b."allowMemberChat",b."telegramOwnerUserId",b."config",u."username"
			FROM "MemberBotConnection" c
			JOIN "MemberBot" b ON b."id"=c."botId"
			LEFT JOIN "User" u ON u."id"=b."accountId"
			WHERE c."tokenDigest"=$1`, SecretDigest(tok)).
			Scan(&id, &name, &desc, &runtime, &active, &allowChat, &tgOwner, &cfgRaw, &uname) != nil {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		var cfgObj any = map[string]any{}
		_ = json.Unmarshal(cfgRaw, &cfgObj)
		httpapi.OK(w, map[string]any{
			"id": id, "name": name, "description": desc, "username": uname, "runtime": runtime,
			"active": active, "allowMemberChat": allowChat, "ownerTelegramUserId": tgOwner,
			"config": cfgObj, "leaseMs": int(botLeaseDur.Milliseconds()),
		})
	})

	r.Post("/jobs/claim", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		var botID string
		var active bool
		if pool.QueryRow(r.Context(), `
			UPDATE "MemberBotConnection" c SET "lastSeenAt"=now()
			FROM "MemberBot" b WHERE c."botId"=b."id" AND c."tokenDigest"=$1 RETURNING b."id",b."active"`, SecretDigest(tok)).Scan(&botID, &active) != nil {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		if !active {
			httpapi.OK(w, nil)
			return
		}
		cutoff := time.Now().UTC().Add(-botJobLifetime)
		_, _ = pool.Exec(r.Context(), `UPDATE "MemberBotRun" SET "status"='failed',"updatedAt"=now() WHERE "botId"=$1 AND "status" IN ('queued','running') AND "createdAt"<$2`, botID, cutoff)
		lease := IssueSecret()
		leaseUntil := time.Now().UTC().Add(botLeaseDur)
		var jobID, convID, trigID, mode string
		err := pool.QueryRow(r.Context(), `
			UPDATE "MemberBotRun" SET "status"='running',"leaseDigest"=$2,"leaseUntil"=$3,"updatedAt"=now()
			WHERE "id" = (
				SELECT "id" FROM "MemberBotRun"
				WHERE "botId"=$1 AND ("status"='queued' OR ("status"='running' AND "leaseUntil"<=now()))
				ORDER BY "createdAt" ASC LIMIT 1
			) RETURNING "id","conversationId","triggerMessageId","mode"`, botID, SecretDigest(lease), leaseUntil).
			Scan(&jobID, &convID, &trigID, &mode)
		if err != nil {
			httpapi.OK(w, nil)
			return
		}
		var text string
		_ = pool.QueryRow(r.Context(), `SELECT "text" FROM "ChatMessage" WHERE "id"=$1`, trigID).Scan(&text)
		httpapi.OK(w, map[string]any{
			"id": jobID, "lease": lease, "mode": mode, "conversationId": convID,
			"triggerMessageId": trigID, "text": text, "history": []any{},
		})
	})

	r.Post("/jobs/{id}/result", func(w http.ResponseWriter, r *http.Request) {
		jobID := chi.URLParam(r, "id")
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		var botID, botUser, botName string
		if pool.QueryRow(r.Context(), `
			SELECT b."id",COALESCE(u."username",'bot'),b."name" FROM "MemberBotConnection" c
			JOIN "MemberBot" b ON b."id"=c."botId"
			LEFT JOIN "User" u ON u."id"=b."accountId"
			WHERE c."tokenDigest"=$1`, SecretDigest(tok)).Scan(&botID, &botUser, &botName) != nil {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid or revoked runtime credential", "UNAUTHORIZED")
			return
		}
		var body struct {
			Status string `json:"status"`
			Lease  string `json:"lease"`
			Text   string `json:"text"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Lease == "" || (body.Status != "completed" && body.Status != "failed") {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid bot result", "VALIDATION_ERROR")
			return
		}
		var convID string
		if pool.QueryRow(r.Context(), `
			SELECT "conversationId" FROM "MemberBotRun"
			WHERE "id"=$1 AND "botId"=$2 AND "leaseDigest"=$3 AND "status"='running' AND "leaseUntil">now()`,
			jobID, botID, SecretDigest(body.Lease)).Scan(&convID) != nil {
			httpapi.Fail(w, http.StatusConflict, "Run is no longer available", "STALE_BOT_RUN")
			return
		}
		var msgID *string
		if body.Status == "completed" && strings.TrimSpace(body.Text) != "" {
			var seq int
			_ = pool.QueryRow(r.Context(), `UPDATE "ChatConversation" SET "lastServerSequence"="lastServerSequence"+1,"updatedAt"=now() WHERE "id"=$1 RETURNING "lastServerSequence"`, convID).Scan(&seq)
			id := uuid.NewString()
			metaJSON, _ := json.Marshal(map[string]any{"botName": botName})
			if _, err := pool.Exec(r.Context(), `
				INSERT INTO "ChatMessage" ("id","conversationId","clientId","author","senderType","botIdentityId","text","attachments","deliveryStatus","serverSequence","metadata","createdAt")
				VALUES ($1,$2,$3,$4,'bot',$5,$6,'[]'::jsonb,'sent',$7,$8,now())`, id, convID, "bot-run:"+jobID, botUser, botID, body.Text, seq, metaJSON); err == nil {
				msgID = &id
			}
		}
		_, _ = pool.Exec(r.Context(), `UPDATE "MemberBotRun" SET "status"=$2,"resultMessageId"=$3,"updatedAt"=now() WHERE "id"=$1`, jobID, body.Status, msgID)
		httpapi.OK(w, map[string]any{"messageId": msgID})
	})

	return r
}

// BotContentRouter validates a running content-mode MemberBotRun lease and returns clear status for delegated content calls.
func BotContentRouter(pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()
	r.HandleFunc("/*", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		lease := r.Header.Get("X-Bot-Lease")
		jobID := chi.URLParam(r, "id")
		if tok == "" || lease == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid bot credential or lease", "UNAUTHORIZED")
			return
		}
		var valid int
		_ = pool.QueryRow(r.Context(), `
			SELECT COUNT(*) FROM "MemberBotRun" r
			JOIN "MemberBotConnection" c ON c."botId"=r."botId"
			WHERE r."id"=$1 AND c."tokenDigest"=$2 AND r."leaseDigest"=$3 AND r."status"='running' AND r."leaseUntil">now() AND r."mode"='content'`,
			jobID, SecretDigest(tok), SecretDigest(lease)).Scan(&valid)
		if valid == 0 {
			httpapi.Fail(w, http.StatusForbidden, "Content access requires an active owner DM task", "BOT_CONTENT_FORBIDDEN")
			return
		}
		httpapi.Fail(w, http.StatusNotImplemented, "Use /v1/bot-api/content with scoped API token", "BOT_CONTENT_DELEGATED")
	})
	return r
}

// BotAPIContentRouter validates mnbt_* content API tokens and gates read/manage scopes.
func BotAPIContentRouter(pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()
	r.HandleFunc("/*", func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !strings.HasPrefix(raw, "mnbt_") || len(raw) != 48 {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid, expired or revoked content API token", "UNAUTHORIZED")
			return
		}
		var scope string
		var active, allowContent bool
		if pool.QueryRow(r.Context(), `
			SELECT t."scope"::text, b."active", b."allowContent"
			FROM "MemberBotApiToken" t JOIN "MemberBot" b ON b."id"=t."botId"
			WHERE t."digest"=$1 AND t."revokedAt" IS NULL AND t."expiresAt">now()`, SecretDigest(raw)).
			Scan(&scope, &active, &allowContent) != nil {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid, expired or revoked content API token", "UNAUTHORIZED")
			return
		}
		if !active || !allowContent {
			httpapi.Fail(w, http.StatusForbidden, "Content access requires an active bot and owner permission", "BOT_CONTENT_FORBIDDEN")
			return
		}
		if r.Method != http.MethodGet && scope != "manage" {
			httpapi.Fail(w, http.StatusForbidden, "This token is read-only", "BOT_API_SCOPE_REQUIRED")
			return
		}
		_, _ = pool.Exec(r.Context(), `UPDATE "MemberBotApiToken" SET "lastUsedAt"=now() WHERE "digest"=$1`, SecretDigest(raw))
		httpapi.OK(w, map[string]any{"authorized": true, "scope": scope, "path": r.URL.Path})
	})
	return r
}
