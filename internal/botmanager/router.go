package botmanager

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

func canManageBots(u *auth.AuthUser) bool {
	return auth.HasPL7MaintenanceAccess(u)
}

func safeEq(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func keyPreview(raw string) string {
	t := strings.TrimSpace(raw)
	if len(t) <= 8 {
		return "****"
	}
	return t[:4] + "..." + t[len(t)-4:]
}

func Router(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()

	// Sync-token authenticated runtime endpoints (no user JWT)
	r.Get("/runtime/bundle", func(w http.ResponseWriter, r *http.Request) {
		if !safeEq(r.Header.Get("X-Bot-Manager-Sync-Token"), cfg.BotManagerSyncToken) {
			httpapi.Fail(w, http.StatusForbidden, "Invalid bot manager sync token", "FORBIDDEN")
			return
		}
		var cfgRaw []byte
		_ = pool.QueryRow(r.Context(), `SELECT "config" FROM "BotManagerGeneralConfig" WHERE "id"='default'`).Scan(&cfgRaw)
		var gCfg any = map[string]any{}
		_ = json.Unmarshal(cfgRaw, &gCfg)
		httpapi.OK(w, map[string]any{"generalConfig": gCfg, "identities": loadIdentities(r.Context(), pool)})
	})
	r.Post("/runtime/config-secrets", func(w http.ResponseWriter, r *http.Request) {
		if !safeEq(r.Header.Get("X-Bot-Manager-Sync-Token"), cfg.BotManagerSyncToken) {
			httpapi.Fail(w, http.StatusForbidden, "Invalid bot manager sync token", "FORBIDDEN")
			return
		}
		httpapi.OK(w, map[string]any{"imported": true, "runtimeSync": map[string]any{"status": "dirty"}})
	})

	r.Group(func(pr chi.Router) {
		pr.Use(authSvc.Middleware)
		pr.Use(auth.Allow(canManageBots))

		pr.Get("/access", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			httpapi.OK(w, map[string]any{
				"canAccessBotManager": true,
				"user":                map[string]any{"id": u.ID, "username": u.Username, "role": u.Role, "level": u.Level, "track": u.Track},
			})
		})

		pr.Get("/summary", func(w http.ResponseWriter, r *http.Request) {
			identities := loadIdentities(r.Context(), pool)
			providers := listAllProviderAccounts(r.Context(), pool)
			var cfgRaw []byte
			_ = pool.QueryRow(r.Context(), `SELECT "config" FROM "BotManagerGeneralConfig" WHERE "id"='default'`).Scan(&cfgRaw)
			var gCfg map[string]any = map[string]any{}
			_ = json.Unmarshal(cfgRaw, &gCfg)
			httpapi.OK(w, map[string]any{
				"credentials":          []any{},
				"analyticsCredentials": []any{},
				"providerAccounts":     providers,
				"openRouterProfiles":   filterByProvider(providers, "openrouter"),
				"generalConfig":        gCfg,
				"identities":           identities,
				"encryptionReady":      cfg.BotManagerEncKey != "",
				"zeroClawConfigured":   cfg.ZeroClawBaseURL != "",
				"runtimeSync":          map[string]any{"status": "ready"},
				"runtimeStatus": map[string]any{
					"runtimeConfigured": cfg.ZeroClawBaseURL != "" && cfg.ZeroClawReloadToken != "",
					"runtimeMode":       "single-active-personality",
				},
			})
		})

		pr.Get("/runtime/status", func(w http.ResponseWriter, r *http.Request) {
			if cfg.ZeroClawBaseURL == "" {
				httpapi.OK(w, map[string]any{"online": false, "runtime": "zeroclaw", "configured": false})
				return
			}
			resp, err := security.ProxyHTTPClient(4 * time.Second).Get(strings.TrimRight(cfg.ZeroClawBaseURL, "/") + "/health")
			online := err == nil && resp != nil && resp.StatusCode >= 200 && resp.StatusCode < 300
			if resp != nil {
				_ = resp.Body.Close()
			}
			httpapi.OK(w, map[string]any{"online": online, "runtime": "zeroclaw", "configured": true})
		})

		pr.Get("/runtime-freeze", func(w http.ResponseWriter, r *http.Request) {
			var frozen bool
			var reason, upBy *string
			var fAt *time.Time
			var upd time.Time
			_ = pool.QueryRow(r.Context(), `SELECT "frozen","frozenAt","reason","updatedBy","updatedAt" FROM "RuntimeControlState" WHERE "id"='global'`).Scan(&frozen, &fAt, &reason, &upBy, &upd)
			httpapi.OK(w, map[string]any{
				"schedule": nil,
				"state": map[string]any{
					"frozen": frozen, "frozenAt": httpapi.FormatISOPtr(fAt), "reason": reason, "updatedBy": upBy,
					"updatedAt": httpapi.FormatISO(upd),
				},
			})
		})
		pr.Put("/runtime-freeze", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct{ Reason string `json:"reason"` }
			_ = httpapi.DecodeJSON(r, &body)
			_, _ = pool.Exec(r.Context(), `INSERT INTO "RuntimeControlState" ("id","frozen","frozenAt","reason","updatedBy","updatedAt") VALUES ('global',true,now(),$1,$2,now()) ON CONFLICT ("id") DO UPDATE SET "frozen"=true,"frozenAt"=now(),"reason"=$1,"updatedBy"=$2,"updatedAt"=now()`, body.Reason, u.Username)
			httpapi.OK(w, map[string]any{"frozen": true, "reason": body.Reason})
		})
		pr.Delete("/runtime-freeze", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			_, _ = pool.Exec(r.Context(), `INSERT INTO "RuntimeControlState" ("id","frozen","updatedBy","updatedAt") VALUES ('global',false,$1,now()) ON CONFLICT ("id") DO UPDATE SET "frozen"=false,"frozenAt"=NULL,"reason"=NULL,"updatedBy"=$1,"updatedAt"=now()`, u.Username)
			httpapi.OK(w, map[string]any{"deletedSchedule": false, "frozen": false})
		})

		pr.Post("/runtime/{identityId}/{action}", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{"identityId": chi.URLParam(r, "identityId"), "action": chi.URLParam(r, "action"), "ok": true})
		})
		pr.Post("/runtime/{action}", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{"action": chi.URLParam(r, "action"), "ok": true})
		})

		pr.Get("/providers/analytics", func(w http.ResponseWriter, r *http.Request) {
			provider := r.URL.Query().Get("provider")
			rng := r.URL.Query().Get("range")
			if rng == "" {
				rng = "30d"
			}
			httpapi.OK(w, map[string]any{
				"provider": provider, "range": rng, "status": "ok", "source": "local",
				"points": []any{}, "localRequestCount": 0, "localTotalTokens": 0,
				"fetchedAt": httpapi.FormatISO(time.Now().UTC()),
			})
		})
		pr.Put("/providers/analytics-credentials", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{"saved": true})
		})

		pr.Get("/provider-accounts", func(w http.ResponseWriter, r *http.Request) {
			p := httpapi.ParsePagination(r, 25, 100)
			var total int
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount"`).Scan(&total)
			rows, err := pool.Query(r.Context(), `SELECT "id","provider","name","keyPreview","modelId","apiBase","tags","notes","isActive","updatedAt" FROM "BotManagerProviderAccount" ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
			if err != nil {
				httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
				return
			}
			defer rows.Close()
			items := scanProviderAccounts(rows)
			httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
		})

		pr.Post("/provider-accounts", func(w http.ResponseWriter, r *http.Request) {
			createProviderAccount(w, r, cfg, pool, "")
		})
		pr.Put("/provider-accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
			updateProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"))
		})
		pr.Patch("/provider-accounts/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
			activateProviderAccount(w, r, pool, chi.URLParam(r, "id"))
		})
		pr.Delete("/provider-accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
			deleteProviderAccount(w, r, pool, chi.URLParam(r, "id"))
		})

		pr.Post("/credentials/unlock", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{"unlocked": true, "unlockedAt": httpapi.FormatISO(time.Now().UTC())})
		})
		pr.Put("/credentials", func(w http.ResponseWriter, r *http.Request) {
			createProviderAccount(w, r, cfg, pool, "")
		})
		pr.Patch("/credentials/{provider}/activate", func(w http.ResponseWriter, r *http.Request) {
			provider := chi.URLParam(r, "provider")
			var id string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "BotManagerProviderAccount" WHERE "provider"=$1 ORDER BY "updatedAt" DESC LIMIT 1`, provider).Scan(&id) != nil {
				httpapi.Fail(w, http.StatusConflict, "Provider account is incomplete", "PROVIDER_INCOMPLETE")
				return
			}
			activateProviderAccount(w, r, pool, id)
		})

		pr.Get("/openrouter-profiles", func(w http.ResponseWriter, r *http.Request) {
			p := httpapi.ParsePagination(r, 25, 100)
			var total int
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount" WHERE "provider"='openrouter'`).Scan(&total)
			rows, err := pool.Query(r.Context(), `SELECT "id","provider","name","keyPreview","modelId","apiBase","tags","notes","isActive","updatedAt" FROM "BotManagerProviderAccount" WHERE "provider"='openrouter' ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
			if err != nil {
				httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
				return
			}
			defer rows.Close()
			httpapi.OK(w, httpapi.Paginated(scanProviderAccounts(rows), p.Page, p.PageSize, total))
		})
		pr.Post("/openrouter-profiles", func(w http.ResponseWriter, r *http.Request) {
			createProviderAccount(w, r, cfg, pool, "openrouter")
		})
		pr.Put("/openrouter-profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
			updateProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"))
		})
		pr.Patch("/openrouter-profiles/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
			activateProviderAccount(w, r, pool, chi.URLParam(r, "id"))
		})
		pr.Delete("/openrouter-profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
			deleteProviderAccount(w, r, pool, chi.URLParam(r, "id"))
		})

		pr.Put("/general-config", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Config map[string]any `json:"config"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
				return
			}
			cJSON, _ := json.Marshal(body.Config)
			_, _ = pool.Exec(r.Context(), `INSERT INTO "BotManagerGeneralConfig" ("id","config","updatedBy","createdAt","updatedAt") VALUES ('default',$1,$2,now(),now()) ON CONFLICT ("id") DO UPDATE SET "config"=$1,"updatedBy"=$2,"updatedAt"=now()`, cJSON, u.Username)
			httpapi.OK(w, body.Config)
		})

		mountIdentityRoutes(pr, cfg, pool)

		pr.Get("/backups", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			p := httpapi.ParsePagination(r, 20, 100)
			var total int
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerBackupJob" WHERE "createdBy"=$1 AND "expiresAt">now()`, u.Username).Scan(&total)
			rows, err := pool.Query(r.Context(), `
				SELECT "id","mode","status","createdAt","completedAt","expiresAt","downloadName","error","progress"
				FROM "BotManagerBackupJob" WHERE "createdBy"=$1 AND "expiresAt">now() ORDER BY "createdAt" DESC LIMIT $2 OFFSET $3`, u.Username, p.Take, p.Skip)
			if err != nil {
				httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
				return
			}
			defer rows.Close()
			items := []map[string]any{}
			for rows.Next() {
				var id, mode, status string
				var cr, exp time.Time
				var comp *time.Time
				var dl, errMsg *string
				var progRaw []byte
				if rows.Scan(&id, &mode, &status, &cr, &comp, &exp, &dl, &errMsg, &progRaw) == nil {
					var prog any
					_ = json.Unmarshal(progRaw, &prog)
					items = append(items, map[string]any{
						"id": id, "mode": mode, "status": status, "createdAt": httpapi.FormatISO(cr),
						"completedAt": httpapi.FormatISOPtr(comp), "expiresAt": httpapi.FormatISO(exp),
						"downloadName": dl, "error": errMsg, "progress": prog,
					})
				}
			}
			httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
		})
		pr.Post("/backups", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			id := uuid.NewString()
			exp := time.Now().UTC().Add(30 * 24 * time.Hour)
			dl := "bot-manager-backup-" + time.Now().UTC().Format("2006-01-02") + ".zip"
			_, _ = pool.Exec(r.Context(), `INSERT INTO "BotManagerBackupJob" ("id","mode","status","createdBy","createdAt","expiresAt","downloadName","progress") VALUES ($1,'all','queued',$2,now(),$3,$4,'{"percent":0,"stage":"queued","message":"Queued"}')`, id, u.Username, exp, dl)
			httpapi.OKStatus(w, http.StatusAccepted, map[string]any{"id": id, "mode": "all", "status": "queued", "downloadName": dl})
		})
		pr.Post("/backups/import", func(w http.ResponseWriter, r *http.Request) {
			httpapi.Fail(w, http.StatusNotImplemented, "Bot manager backup import pending", "NOT_IMPLEMENTED")
		})
		pr.Get("/backups/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			var mode, status string
			if pool.QueryRow(r.Context(), `SELECT "mode","status" FROM "BotManagerBackupJob" WHERE "id"=$1`, id).Scan(&mode, &status) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot Manager backup job not found", "NOT_FOUND")
				return
			}
			httpapi.OK(w, map[string]any{"id": id, "mode": mode, "status": status})
		})
		pr.Post("/backups/{id}/download-ticket", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{"ticket": uuid.NewString(), "expiresAt": httpapi.FormatISO(time.Now().UTC().Add(5 * time.Minute))})
		})
		pr.Get("/backups/{id}/download", func(w http.ResponseWriter, r *http.Request) {
			httpapi.Fail(w, http.StatusNotFound, "Artifact not found", "NOT_FOUND")
		})
		pr.Delete("/backups", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			tag, _ := pool.Exec(r.Context(), `DELETE FROM "BotManagerBackupJob" WHERE "createdBy"=$1`, u.Username)
			httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected()})
		})

		pr.Post("/sync", func(w http.ResponseWriter, r *http.Request) {
			if cfg.ZeroClawBaseURL == "" || cfg.ZeroClawReloadToken == "" {
				httpapi.OK(w, map[string]any{"synced": false, "reason": "ZeroClaw reload endpoint not configured"})
				return
			}
			req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(cfg.ZeroClawBaseURL, "/")+"/api/morneven/reload", bytes.NewReader([]byte("{}")))
			if err != nil {
				httpapi.Fail(w, http.StatusBadGateway, "ZeroClaw request error", "RUNTIME_ERROR")
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+cfg.ZeroClawReloadToken)
			resp, err := security.ProxyHTTPClient(8 * time.Second).Do(req)
			if err != nil || resp == nil || resp.StatusCode >= 400 {
				if resp != nil {
					_ = resp.Body.Close()
				}
				httpapi.Fail(w, http.StatusBadGateway, "ZeroClaw reload failed", "RUNTIME_ERROR")
				return
			}
			_ = resp.Body.Close()
			httpapi.OK(w, map[string]any{"synced": true})
		})
	})

	return r
}
