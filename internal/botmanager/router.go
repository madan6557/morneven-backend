package botmanager

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/storage"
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
	if t == "" {
		return ""
	}
	if len(t) <= 8 {
		return "***"
	}
	return t[:4] + "..." + t[len(t)-4:]
}

func Router(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service, store *storage.Service) http.Handler {
	r := chi.NewRouter()
	rc := newRuntimeController(cfg, pool)

	// Sync-token authenticated runtime endpoints (no user JWT)
	r.Get("/runtime/bundle", func(w http.ResponseWriter, r *http.Request) {
		if !safeEq(r.Header.Get("X-Bot-Manager-Sync-Token"), cfg.BotManagerSyncToken) {
			httpapi.Fail(w, http.StatusForbidden, "Invalid bot manager sync token", "FORBIDDEN")
			return
		}
		bundle, err := buildRuntimeBundle(r.Context(), cfg, pool, store)
		if err != nil {
			httpapi.Fail(w, http.StatusServiceUnavailable, err.Error(), "BOT_MANAGER_UNAVAILABLE")
			return
		}
		httpapi.OK(w, bundle)
	})
	r.Post("/runtime/config-secrets", func(w http.ResponseWriter, r *http.Request) {
		if !safeEq(r.Header.Get("X-Bot-Manager-Sync-Token"), cfg.BotManagerSyncToken) {
			httpapi.Fail(w, http.StatusForbidden, "Invalid bot manager sync token", "FORBIDDEN")
			return
		}
		syncState := markRuntimeDirty(r.Context(), pool, "zeroclaw-runtime", "Runtime config secrets imported")
		httpapi.OK(w, map[string]any{"imported": true, "runtimeSync": syncState})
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
			generalCfg, _ := ensureGeneralConfig(r.Context(), pool)
			publicCfg := stripInternalGeneralConfig(generalCfg)
			runtimeMode := runtimeModeFromConfig(publicCfg)

			rawIdentities, _ := queryDBIdentities(r.Context(), pool, "")
			identities := make([]map[string]any, 0, len(rawIdentities))
			for _, id := range rawIdentities {
				identities = append(identities, serializeDBIdentity(id))
			}

			var mainIdent map[string]any
			for _, id := range rawIdentities {
				if id.IsActive && id.IsMain {
					mainIdent = serializeDBIdentity(id)
					break
				}
			}
			if mainIdent == nil {
				for _, id := range rawIdentities {
					if id.IsActive {
						mainIdent = serializeDBIdentity(id)
						break
					}
				}
			}
			if mainIdent == nil {
				for _, id := range rawIdentities {
					if id.IsMain {
						mainIdent = serializeDBIdentity(id)
						break
					}
				}
			}

			activeIDs := []string{}
			if runtimeMode == "multi-active-personality" {
				for _, id := range rawIdentities {
					if id.IsActive {
						activeIDs = append(activeIDs, id.ID)
					}
				}
			} else if mainIdent != nil {
				if mid, ok := mainIdent["id"].(string); ok {
					activeIDs = append(activeIDs, mid)
				}
			}

			var activeID, mainID any
			if mainIdent != nil {
				mainID = mainIdent["id"]
				activeID = mainIdent["id"]
			} else if len(activeIDs) > 0 {
				activeID = activeIDs[0]
			}

			providerAccounts := listAllProviderAccounts(r.Context(), pool)
			effectiveRuntime := resolveEffectiveRuntimeProvider(publicCfg, mainIdent, providerAccounts)

			httpapi.OK(w, map[string]any{
				"credentials":          listMaskedCredentials(r.Context(), pool),
				"analyticsCredentials": listMaskedAnalyticsCredentials(r.Context(), pool),
				"providerAccounts":     providerAccounts,
				"openRouterProfiles":   filterByProvider(providerAccounts, "openrouter"),
				"generalConfig":        publicCfg,
				"identities":           identities,
				"runtimeSync":          getRuntimeSyncState(generalCfg),
				"runtimeStatus": map[string]any{
					"runtimeConfigured":         rc.isConfigured(),
					"singleActivePersonality":   runtimeMode == "single-active-personality",
					"runtimeMode":               runtimeMode,
					"activeIdentityId":          activeID,
					"activeIdentityIds":         activeIDs,
					"mainIdentityId":            mainID,
					"activeProvider":            effectiveRuntime["activeProvider"],
					"activeProviderAccountId":   effectiveRuntime["activeProviderAccountId"],
					"activeOpenRouterProfileId": effectiveRuntime["activeOpenRouterProfileId"],
				},
			})
		})

		pr.Get("/runtime/status", func(w http.ResponseWriter, r *http.Request) {
			force := r.URL.Query().Get("fresh") == "true"
			payload, err := rc.getRuntimeStatus(r.Context(), force)
			if err != nil {
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_REQUEST_FAILED")
				return
			}
			httpapi.OK(w, payload)
		})

		pr.Get("/runtime-freeze", func(w http.ResponseWriter, r *http.Request) {
			frozen, reason := rc.ensureRuntimeControlState(r.Context())
			var upBy *string
			var fAt *time.Time
			var upd time.Time
			_ = pool.QueryRow(r.Context(), `SELECT "frozenAt","updatedBy","updatedAt" FROM "RuntimeControlState" WHERE "id"='global'`).Scan(&fAt, &upBy, &upd)
			var reasonPtr *string
			if reason != "" {
				reasonPtr = &reason
			}
			httpapi.OK(w, map[string]any{
				"schedule": nil,
				"state": map[string]any{
					"frozen": frozen, "frozenAt": httpapi.FormatISOPtr(fAt), "reason": reasonPtr, "updatedBy": upBy,
					"updatedAt": httpapi.FormatISO(upd),
				},
			})
		})
		pr.Put("/runtime-freeze", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Reason string `json:"reason"`
			}
			_ = httpapi.DecodeJSON(r, &body)
			_, _ = pool.Exec(r.Context(), `INSERT INTO "RuntimeControlState" ("id","frozen","frozenAt","reason","updatedBy","updatedAt") VALUES ('global',true,now(),$1,$2,now()) ON CONFLICT ("id") DO UPDATE SET "frozen"=true,"frozenAt"=now(),"reason"=$1,"updatedBy"=$2,"updatedAt"=now()`, body.Reason, u.Username)
			writeBotAudit(r.Context(), pool, u.Username, "bot-manager.runtime.freeze.activate", "RuntimeControlState", "global", map[string]any{"reason": body.Reason})
			httpapi.OK(w, map[string]any{"frozen": true, "reason": body.Reason})
		})
		pr.Delete("/runtime-freeze", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			_, _ = pool.Exec(r.Context(), `INSERT INTO "RuntimeControlState" ("id","frozen","updatedBy","updatedAt") VALUES ('global',false,$1,now()) ON CONFLICT ("id") DO UPDATE SET "frozen"=false,"frozenAt"=NULL,"reason"=NULL,"updatedBy"=$1,"updatedAt"=now()`, u.Username)
			httpapi.OK(w, map[string]any{"deletedSchedule": false, "frozen": false})
		})

		pr.Post("/runtime/{identityId}/{action}", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			action := chi.URLParam(r, "action")
			if !isValidRuntimeAction(action) {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid runtime action", "VALIDATION_ERROR")
				return
			}
			ident, err := queryDBIdentityByID(r.Context(), pool, chi.URLParam(r, "identityId"))
			if err != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
				return
			}
			if !ident.IsActive {
				httpapi.Fail(w, http.StatusConflict, "Runtime controls require an active personality", "INACTIVE_PERSONALITY")
				return
			}
			payload, err := rc.executeRuntimeAction(r.Context(), runtimeIdentityRef{ID: ident.ID, Name: ident.Name, IsActive: ident.IsActive}, action, u.Username, "manual")
			if err != nil {
				if errors.Is(err, errRuntimeFrozen) {
					httpapi.Fail(w, http.StatusLocked, err.Error(), "RUNTIME_FROZEN")
					return
				}
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_REQUEST_FAILED")
				return
			}
			httpapi.OK(w, payload)
		})

		pr.Post("/runtime/{action}", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			action := chi.URLParam(r, "action")
			if !isValidRuntimeAction(action) {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid runtime action", "VALIDATION_ERROR")
				return
			}
			mainIdent, err := ensureMainIdentity(r.Context(), pool, u.Username)
			if err != nil {
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_REQUEST_FAILED")
				return
			}
			if mainIdent == nil {
				httpapi.Fail(w, http.StatusConflict, "No main bot personality is configured", "NO_MAIN_PERSONALITY")
				return
			}
			payload, err := rc.executeRuntimeAction(r.Context(), runtimeIdentityRef{ID: mainIdent.ID, Name: mainIdent.Name, IsActive: mainIdent.IsActive}, action, u.Username, "manual")
			if err != nil {
				if errors.Is(err, errRuntimeFrozen) {
					httpapi.Fail(w, http.StatusLocked, err.Error(), "RUNTIME_FROZEN")
					return
				}
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_REQUEST_FAILED")
				return
			}
			httpapi.OK(w, payload)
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
			p := httpapi.ParsePagination(r, 12, 100)
			provider := strings.TrimSpace(r.URL.Query().Get("provider"))
			var total int
			if provider != "" && isValidProvider(provider) {
				_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount" WHERE "provider"=$1`, provider).Scan(&total)
				rows, err := pool.Query(r.Context(), `
					SELECT "id","provider","name","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt"
					FROM "BotManagerProviderAccount" WHERE "provider"=$1 ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT $2 OFFSET $3`, provider, p.Take, p.Skip)
				if err != nil {
					httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
					return
				}
				defer rows.Close()
				httpapi.OK(w, httpapi.Paginated(scanProviderAccounts(rows), p.Page, p.PageSize, total))
				return
			}
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount"`).Scan(&total)
			rows, err := pool.Query(r.Context(), `
				SELECT "id","provider","name","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt"
				FROM "BotManagerProviderAccount" ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
			if err != nil {
				httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
				return
			}
			defer rows.Close()
			httpapi.OK(w, httpapi.Paginated(scanProviderAccounts(rows), p.Page, p.PageSize, total))
		})

		pr.Post("/provider-accounts", func(w http.ResponseWriter, r *http.Request) {
			createProviderAccount(w, r, cfg, pool, "")
		})
		pr.Put("/provider-accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
			updateProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"), "")
		})
		pr.Patch("/provider-accounts/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
			activateProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"), false)
		})
		pr.Delete("/provider-accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
			deleteProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"))
		})

		pr.Post("/credentials/unlock", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Password      string `json:"password"`
				BotManagerKey string `json:"botManagerKey"`
				ConfirmText   string `json:"confirmText"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
				return
			}
			if err := verifyCredentialGate(r.Context(), cfg, pool, u.ID, body.Password, body.BotManagerKey, body.ConfirmText); err != nil {
				writeCredentialGateError(w, err)
				return
			}
			writeBotAudit(r.Context(), pool, u.Username, "bot-manager.credential.unlock", "BotManagerCredential", "", map[string]any{"unlocked": true})
			httpapi.OK(w, map[string]any{"unlocked": true, "unlockedAt": httpapi.FormatISO(time.Now().UTC())})
		})
		pr.Put("/credentials", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Provider      string  `json:"provider"`
				APIKey        string  `json:"apiKey"`
				APIBase       *string `json:"apiBase"`
				ModelID       string  `json:"modelId"`
				Password      string  `json:"password"`
				BotManagerKey string  `json:"botManagerKey"`
				ConfirmText   string  `json:"confirmText"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
				return
			}
			if !isValidProvider(body.Provider) || strings.TrimSpace(body.ModelID) == "" {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			if err := verifyCredentialGate(r.Context(), cfg, pool, u.ID, body.Password, body.BotManagerKey, body.ConfirmText); err != nil {
				writeCredentialGateError(w, err)
				return
			}
			var existingEnc string
			var existingKP *string
			_ = pool.QueryRow(r.Context(), `SELECT "encryptedValue","keyPreview" FROM "BotManagerProviderAccount" WHERE "provider"=$1 AND "name"='default'`, body.Provider).Scan(&existingEnc, &existingKP)
			existingVal := decryptRecordOrEmpty(cfg.BotManagerEncKey, existingEnc)
			nextAPIKey := strings.TrimSpace(body.APIKey)
			if nextAPIKey == "" {
				nextAPIKey = textVal(existingVal["apiKey"], "")
			}
			if nextAPIKey == "" {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "API key is required for provider credentials", "VALIDATION_ERROR")
				return
			}
			var apiBase *string
			if body.APIBase != nil && strings.TrimSpace(*body.APIBase) != "" {
				t := strings.TrimSpace(*body.APIBase)
				apiBase = &t
			}
			existingVal["apiKey"] = nextAPIKey
			existingVal["apiBase"] = apiBase
			existingVal["modelId"] = strings.TrimSpace(body.ModelID)
			enc, err := EncryptJSON(cfg.BotManagerEncKey, existingVal)
			if err != nil {
				httpapi.Fail(w, http.StatusServiceUnavailable, "BOT_MANAGER_ENCRYPTION_KEY is not configured", "BOT_MANAGER_UNAVAILABLE")
				return
			}
			kp := keyPreview(nextAPIKey)
			if strings.TrimSpace(body.APIKey) == "" && existingKP != nil && *existingKP != "" {
				kp = *existingKP
			}
			meta := map[string]any{"apiBaseConfigured": apiBase != nil, "modelId": strings.TrimSpace(body.ModelID)}
			metaJSON, _ := json.Marshal(meta)
			var savedID string
			var upd time.Time
			_ = pool.QueryRow(r.Context(), `
				INSERT INTO "BotManagerProviderAccount" ("id","provider","name","encryptedValue","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt")
				VALUES ($1,$2,'default',$3,$4,$5,$6,'[]','',$7,true,$8,now(),now())
				ON CONFLICT ("provider","name") DO UPDATE
				SET "encryptedValue"=$3,"keyPreview"=$4,"modelId"=$5,"apiBase"=$6,"metadata"=$7,"updatedBy"=$8,"updatedAt"=now()
				RETURNING "id","updatedAt"`,
				uuid.NewString(), body.Provider, enc, kp, strings.TrimSpace(body.ModelID), apiBase, metaJSON, u.Username).Scan(&savedID, &upd)
			writeBotAudit(r.Context(), pool, u.Username, "bot-manager.credential.update", "BotManagerProviderAccount", savedID, map[string]any{"provider": body.Provider})
			markRuntimeDirty(r.Context(), pool, u.Username, "Provider account updated: "+body.Provider+"/default")
			httpapi.OK(w, map[string]any{
				"provider": body.Provider, "configured": true, "keyPreview": kp,
				"metadata": meta, "updatedAt": httpapi.FormatISO(upd),
			})
		})
		pr.Patch("/credentials/{provider}/activate", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			provider := chi.URLParam(r, "provider")
			if !isValidProvider(provider) {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid provider activation target", "VALIDATION_ERROR")
				return
			}
			var body struct {
				Password      string `json:"password"`
				BotManagerKey string `json:"botManagerKey"`
				ConfirmText   string `json:"confirmText"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
				return
			}
			if err := verifyCredentialGate(r.Context(), cfg, pool, u.ID, body.Password, body.BotManagerKey, body.ConfirmText); err != nil {
				writeCredentialGateError(w, err)
				return
			}
			var id, name string
			if pool.QueryRow(r.Context(), `SELECT "id","name" FROM "BotManagerProviderAccount" WHERE "provider"=$1 AND "name"='default'`, provider).Scan(&id, &name) != nil {
				if pool.QueryRow(r.Context(), `SELECT "id","name" FROM "BotManagerProviderAccount" WHERE "provider"=$1 ORDER BY "updatedAt" DESC LIMIT 1`, provider).Scan(&id, &name) != nil {
					httpapi.Fail(w, http.StatusConflict, "Provider account is incomplete", "PROVIDER_INCOMPLETE")
					return
				}
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "isActive"=false,"updatedBy"=$2 WHERE "provider"=$1 AND "isActive"=true`, provider, u.Username)
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
			orID := ""
			if provider == "openrouter" {
				orID = id
			}
			pubCfg, syncState := setRuntimeProviderConfig(r.Context(), pool, u.Username, provider, id, orID)
			writeBotAudit(r.Context(), pool, u.Username, "bot-manager.provider.activate", "BotManagerProviderAccount", id, map[string]any{"provider": provider, "name": name})
			httpapi.OK(w, map[string]any{"config": pubCfg, "runtimeSync": syncState})
		})

		pr.Get("/openrouter-profiles", func(w http.ResponseWriter, r *http.Request) {
			p := httpapi.ParsePagination(r, 6, 50)
			var total int
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount" WHERE "provider"='openrouter'`).Scan(&total)
			rows, err := pool.Query(r.Context(), `
				SELECT "id","provider","name","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt"
				FROM "BotManagerProviderAccount" WHERE "provider"='openrouter' ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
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
			updateProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"), "openrouter")
		})
		pr.Patch("/openrouter-profiles/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
			activateProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"), true)
		})
		pr.Delete("/openrouter-profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
			deleteProviderAccount(w, r, cfg, pool, chi.URLParam(r, "id"))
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
			cur, _ := ensureGeneralConfig(r.Context(), pool)
			nextPub := stripInternalGeneralConfig(body.Config)
			nextPub["runtimeMode"] = runtimeModeFromConfig(nextPub)
			if nextPub["runtimeMode"] == "single-active-personality" {
				if mainIdent, _ := ensureMainIdentity(r.Context(), pool, u.Username); mainIdent != nil {
					_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=false,"updatedBy"=$2 WHERE "id"<>$1 AND "isActive"=true`, mainIdent.ID, u.Username)
					_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, mainIdent.ID, u.Username)
				}
			}
			syncState := createDirtyRuntimeSyncState(getRuntimeSyncState(cur), "General config updated")
			if err := saveGeneralConfig(r.Context(), pool, u.Username, attachRuntimeSyncState(nextPub, syncState)); err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to save general config", "INTERNAL_SERVER_ERROR")
				return
			}
			httpapi.OK(w, nextPub)
		})

		mountIdentityRoutes(pr, cfg, pool, store, rc)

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
			u := auth.UserFromContext(r.Context())
			bundle, err := buildRuntimeBundle(r.Context(), cfg, pool, store)
			if err != nil {
				markRuntimeSyncFailed(r.Context(), pool, u.Username, err.Error())
				httpapi.Fail(w, http.StatusConflict, err.Error(), "BOT_MANAGER_UNAVAILABLE")
				return
			}
			if !rc.isConfigured() {
				msg := "ZeroClaw reload endpoint is not configured"
				syncState := markRuntimeSyncFailed(r.Context(), pool, u.Username, msg)
				httpapi.Fail(w, http.StatusBadGateway, msg, "RUNTIME_RELOAD_FAILED", map[string]any{"runtimeSync": syncState})
				return
			}
			configBackfill, err := applyRuntimeConfigSecretPull(r.Context(), rc, u.Username)
			if err != nil {
				syncState := markRuntimeSyncFailed(r.Context(), pool, u.Username, err.Error())
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_PULL_FAILED", map[string]any{"runtimeSync": syncState})
				return
			}
			telegramTopics, err := applyRuntimeTelegramTopicPull(r.Context(), rc, u.Username, "")
			if err != nil {
				syncState := markRuntimeSyncFailed(r.Context(), pool, u.Username, err.Error())
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_PULL_FAILED", map[string]any{"runtimeSync": syncState, "configBackfill": configBackfill})
				return
			}
			writeback, err := applyRuntimeWorkspacePull(r.Context(), rc, store, u.Username)
			if err != nil {
				syncState := markRuntimeSyncFailed(r.Context(), pool, u.Username, err.Error())
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_PULL_FAILED", map[string]any{"runtimeSync": syncState, "configBackfill": configBackfill, "telegramTopics": telegramTopics})
				return
			}
			markRuntimePullResult(r.Context(), pool, u.Username, writeback)
			bundle, err = buildRuntimeBundle(r.Context(), cfg, pool, store)
			if err != nil {
				syncState := markRuntimeSyncFailed(r.Context(), pool, u.Username, err.Error())
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_PULL_FAILED", map[string]any{"runtimeSync": syncState, "configBackfill": configBackfill, "telegramTopics": telegramTopics, "writeback": writeback})
				return
			}

			gCfg := asMap(bundle["generalConfig"])
			settings := asMap(bundle["settings"])
			if !allowRuntimeReload(gCfg) {
				cur, _ := ensureGeneralConfig(r.Context(), pool)
				httpapi.OK(w, map[string]any{
					"synced":         false,
					"reloadSkipped":  true,
					"reason":         "Runtime reload is disabled by Bot Manager General Config",
					"runtimeSync":    getRuntimeSyncState(cur),
					"configBackfill": configBackfill,
					"telegramTopics": telegramTopics,
					"writeback":      writeback,
					"runtimeBundle":  summarizeRuntimeBundle(bundle),
					"runtime":        nil,
				})
				return
			}

			restart := restartAfterSync(gCfg, settings)
			rc.clearStatusCache()
			payload, _, err := rc.callRuntimeService(r.Context(), http.MethodPost, "/api/morneven/reload", map[string]any{
				"requestedBy":    u.Username,
				"restartGateway": restart,
			}, false)
			if err != nil {
				syncState := markRuntimeSyncFailed(r.Context(), pool, u.Username, err.Error())
				httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_RELOAD_FAILED", map[string]any{"runtimeSync": syncState})
				return
			}
			rc.setStatusCache(payload)
			syncState := markRuntimeSynced(r.Context(), pool, u.Username)
			httpapi.OK(w, map[string]any{
				"synced":         true,
				"restartGateway": restart,
				"runtimeSync":    syncState,
				"configBackfill": configBackfill,
				"telegramTopics": telegramTopics,
				"writeback":      writeback,
				"runtimeBundle":  summarizeRuntimeBundle(bundle),
				"runtime":        payload,
			})
		})
	})

	return r
}
