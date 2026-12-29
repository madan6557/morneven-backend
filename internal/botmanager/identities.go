package botmanager

import (
	"context"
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

func scanProviderAccounts(rows interface {
	Next() bool
	Scan(...any) error
}) []map[string]any {
	items := []map[string]any{}
	for rows.Next() {
		var a dbProviderAccount
		var tagsRaw, metaRaw []byte
		if rows.Scan(&a.ID, &a.Provider, &a.Name, &a.KeyPreview, &a.ModelID, &a.APIBase, &tagsRaw, &a.Notes, &metaRaw, &a.IsActive, &a.UpdatedBy, &a.CreatedAt, &a.UpdatedAt) == nil {
			_ = json.Unmarshal(tagsRaw, &a.Tags)
			if a.Tags == nil {
				a.Tags = []string{}
			}
			a.Metadata = map[string]any{}
			_ = json.Unmarshal(metaRaw, &a.Metadata)
			items = append(items, serializeDBProviderAccount(a))
		}
	}
	return items
}

func listAllProviderAccounts(ctx context.Context, pool *pgxpool.Pool) []map[string]any {
	rows, err := pool.Query(ctx, `
		SELECT "id","provider","name","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt"
		FROM "BotManagerProviderAccount" ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT 100`)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	return scanProviderAccounts(rows)
}

func filterByProvider(items []map[string]any, provider string) []map[string]any {
	out := []map[string]any{}
	for _, it := range items {
		if it["provider"] == provider {
			out = append(out, it)
		}
	}
	return out
}

func writeCredentialGateError(w http.ResponseWriter, err error) {
	if errors.Is(err, errNotConfigured) {
		httpapi.Fail(w, http.StatusServiceUnavailable, err.Error(), "BOT_MANAGER_UNAVAILABLE")
		return
	}
	httpapi.Fail(w, http.StatusForbidden, err.Error(), "FORBIDDEN")
}

func createProviderAccount(w http.ResponseWriter, r *http.Request, cfg *config.Config, pool *pgxpool.Pool, forcedProvider string) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		Provider      string   `json:"provider"`
		Name          string   `json:"name"`
		APIKey        string   `json:"apiKey"`
		APIBase       *string  `json:"apiBase"`
		ModelID       string   `json:"modelId"`
		Tags          []string `json:"tags"`
		Notes         string   `json:"notes"`
		Password      string   `json:"password"`
		BotManagerKey string   `json:"botManagerKey"`
		ConfirmText   string   `json:"confirmText"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	if forcedProvider != "" {
		body.Provider = forcedProvider
	}
	if !isValidProvider(body.Provider) || strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.ModelID) == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Provider, name, and modelId required", "VALIDATION_ERROR")
		return
	}
	if err := verifyCredentialGate(r.Context(), cfg, pool, u.ID, body.Password, body.BotManagerKey, body.ConfirmText); err != nil {
		writeCredentialGateError(w, err)
		return
	}
	effectiveAPIKey := strings.TrimSpace(body.APIKey)
	var effectiveAPIBase *string
	if body.APIBase != nil && strings.TrimSpace(*body.APIBase) != "" {
		trimmed := strings.TrimSpace(*body.APIBase)
		effectiveAPIBase = &trimmed
	}
	if body.Provider == "custom" && (effectiveAPIKey == "" || effectiveAPIBase == nil) {
		var prevEnc string
		var prevBase *string
		if pool.QueryRow(r.Context(), `SELECT "encryptedValue","apiBase" FROM "BotManagerProviderAccount" WHERE "provider"='custom' ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT 1`).Scan(&prevEnc, &prevBase) == nil {
			prev := decryptRecordOrEmpty(cfg.BotManagerEncKey, prevEnc)
			if effectiveAPIKey == "" {
				effectiveAPIKey = textVal(prev["apiKey"], "")
			}
			if effectiveAPIBase == nil {
				if prevBase != nil && *prevBase != "" {
					effectiveAPIBase = prevBase
				} else if pb := textVal(prev["apiBase"], ""); pb != "" {
					effectiveAPIBase = &pb
				}
			}
		}
	}
	if effectiveAPIKey == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Provider API key is required", "VALIDATION_ERROR")
		return
	}
	payload := map[string]any{"apiKey": effectiveAPIKey, "apiBase": effectiveAPIBase, "modelId": body.ModelID}
	enc, err := EncryptJSON(cfg.BotManagerEncKey, payload)
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "BOT_MANAGER_ENCRYPTION_KEY is not configured", "BOT_MANAGER_UNAVAILABLE")
		return
	}
	tagsJSON, _ := json.Marshal(body.Tags)
	if string(tagsJSON) == "null" {
		tagsJSON = []byte("[]")
	}
	metaJSON, _ := json.Marshal(map[string]any{"apiBaseConfigured": effectiveAPIBase != nil, "modelId": body.ModelID})
	var activeCount int
	_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount" WHERE "provider"=$1 AND "isActive"=true`, body.Provider).Scan(&activeCount)
	isActive := activeCount == 0
	id := uuid.NewString()
	now := time.Now().UTC()
	kp := keyPreview(effectiveAPIKey)
	_, err = pool.Exec(r.Context(), `
		INSERT INTO "BotManagerProviderAccount" ("id","provider","name","encryptedValue","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13)`,
		id, body.Provider, strings.TrimSpace(body.Name), enc, kp, strings.TrimSpace(body.ModelID), effectiveAPIBase, tagsJSON, body.Notes, metaJSON, isActive, u.Username, now)
	if err != nil {
		httpapi.Fail(w, http.StatusConflict, "Provider account already exists", "ACCOUNT_EXISTS")
		return
	}
	markRuntimeDirty(r.Context(), pool, u.Username, "Provider account created: "+body.Provider+"/"+body.Name)
	writeBotAudit(r.Context(), pool, u.Username, "bot-manager.provider-account.create", "BotManagerProviderAccount", id, map[string]any{"provider": body.Provider, "name": body.Name})
	tags := body.Tags
	if tags == nil {
		tags = []string{}
	}
	httpapi.OKStatus(w, http.StatusCreated, serializeDBProviderAccount(dbProviderAccount{
		ID: id, Provider: body.Provider, Name: strings.TrimSpace(body.Name),
		KeyPreview: &kp, ModelID: strings.TrimSpace(body.ModelID), APIBase: effectiveAPIBase,
		Tags: tags, Notes: body.Notes, Metadata: map[string]any{"apiBaseConfigured": effectiveAPIBase != nil, "modelId": body.ModelID},
		IsActive: isActive, UpdatedBy: &u.Username, CreatedAt: now, UpdatedAt: now,
	}))
}

func updateProviderAccount(w http.ResponseWriter, r *http.Request, cfg *config.Config, pool *pgxpool.Pool, id, forcedProvider string) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		Provider      string   `json:"provider"`
		Name          string   `json:"name"`
		APIKey        string   `json:"apiKey"`
		APIBase       *string  `json:"apiBase"`
		ModelID       string   `json:"modelId"`
		Tags          []string `json:"tags"`
		Notes         string   `json:"notes"`
		Password      string   `json:"password"`
		BotManagerKey string   `json:"botManagerKey"`
		ConfirmText   string   `json:"confirmText"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	if forcedProvider != "" {
		body.Provider = forcedProvider
	}
	if err := verifyCredentialGate(r.Context(), cfg, pool, u.ID, body.Password, body.BotManagerKey, body.ConfirmText); err != nil {
		writeCredentialGateError(w, err)
		return
	}
	var existing dbProviderAccount
	var tagsRaw, metaRaw []byte
	if pool.QueryRow(r.Context(), `
		SELECT "id","provider","name","encryptedValue","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt"
		FROM "BotManagerProviderAccount" WHERE "id"=$1`, id).Scan(
		&existing.ID, &existing.Provider, &existing.Name, &existing.EncryptedValue, &existing.KeyPreview,
		&existing.ModelID, &existing.APIBase, &tagsRaw, &existing.Notes, &metaRaw,
		&existing.IsActive, &existing.UpdatedBy, &existing.CreatedAt, &existing.UpdatedAt,
	) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Provider account not found", "NOT_FOUND")
		return
	}
	_ = json.Unmarshal(tagsRaw, &existing.Tags)
	if existing.Tags == nil {
		existing.Tags = []string{}
	}
	existing.Metadata = map[string]any{}
	_ = json.Unmarshal(metaRaw, &existing.Metadata)

	prev := decryptRecordOrEmpty(cfg.BotManagerEncKey, existing.EncryptedValue)
	nextAPIKey := strings.TrimSpace(body.APIKey)
	if nextAPIKey == "" {
		nextAPIKey = textVal(prev["apiKey"], "")
	}
	if nextAPIKey == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Provider API key is required", "VALIDATION_ERROR")
		return
	}
	nextName := existing.Name
	if strings.TrimSpace(body.Name) != "" {
		nextName = strings.TrimSpace(body.Name)
	}
	nextModel := existing.ModelID
	if strings.TrimSpace(body.ModelID) != "" {
		nextModel = strings.TrimSpace(body.ModelID)
	}
	nextBase := existing.APIBase
	if body.APIBase != nil {
		t := strings.TrimSpace(*body.APIBase)
		if t == "" {
			nextBase = nil
		} else {
			nextBase = &t
		}
	}
	nextTags := existing.Tags
	if body.Tags != nil {
		nextTags = body.Tags
	}
	nextNotes := body.Notes
	payload := map[string]any{"apiKey": nextAPIKey, "apiBase": nextBase, "modelId": nextModel}
	enc, err := EncryptJSON(cfg.BotManagerEncKey, payload)
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "BOT_MANAGER_ENCRYPTION_KEY is not configured", "BOT_MANAGER_UNAVAILABLE")
		return
	}
	kp := keyPreview(nextAPIKey)
	if strings.TrimSpace(body.APIKey) == "" && existing.KeyPreview != nil && *existing.KeyPreview != "" {
		kp = *existing.KeyPreview
	}
	tagsJSON, _ := json.Marshal(nextTags)
	nextMeta := map[string]any{"apiBaseConfigured": nextBase != nil, "modelId": nextModel}
	metaJSON, _ := json.Marshal(nextMeta)
	var upd time.Time
	err = pool.QueryRow(r.Context(), `
		UPDATE "BotManagerProviderAccount"
		SET "name"=$2,"encryptedValue"=$3,"keyPreview"=$4,"modelId"=$5,"apiBase"=$6,"tags"=$7,"notes"=$8,"metadata"=$9,"updatedBy"=$10,"updatedAt"=now()
		WHERE "id"=$1 RETURNING "updatedAt"`,
		id, nextName, enc, kp, nextModel, nextBase, tagsJSON, nextNotes, metaJSON, u.Username).Scan(&upd)
	if err != nil {
		httpapi.Fail(w, http.StatusConflict, "Provider account update failed", "ACCOUNT_EXISTS")
		return
	}
	markRuntimeDirty(r.Context(), pool, u.Username, "Provider account updated: "+existing.Provider+"/"+nextName)
	existing.Name = nextName
	existing.KeyPreview = &kp
	existing.ModelID = nextModel
	existing.APIBase = nextBase
	existing.Tags = nextTags
	existing.Notes = nextNotes
	existing.Metadata = nextMeta
	existing.UpdatedBy = &u.Username
	existing.UpdatedAt = upd
	httpapi.OK(w, serializeDBProviderAccount(existing))
}

func activateProviderAccount(w http.ResponseWriter, r *http.Request, cfg *config.Config, pool *pgxpool.Pool, id string, asOpenRouterProfile bool) {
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
	var a dbProviderAccount
	var tagsRaw, metaRaw []byte
	if pool.QueryRow(r.Context(), `
		SELECT "id","provider","name","encryptedValue","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt"
		FROM "BotManagerProviderAccount" WHERE "id"=$1`, id).Scan(
		&a.ID, &a.Provider, &a.Name, &a.EncryptedValue, &a.KeyPreview,
		&a.ModelID, &a.APIBase, &tagsRaw, &a.Notes, &metaRaw,
		&a.IsActive, &a.UpdatedBy, &a.CreatedAt, &a.UpdatedAt,
	) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Provider account not found", "NOT_FOUND")
		return
	}
	_ = json.Unmarshal(tagsRaw, &a.Tags)
	if a.Tags == nil {
		a.Tags = []string{}
	}
	a.Metadata = map[string]any{}
	_ = json.Unmarshal(metaRaw, &a.Metadata)

	_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "isActive"=false,"updatedBy"=$2 WHERE "provider"=$1 AND "isActive"=true`, a.Provider, u.Username)
	_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
	a.IsActive = true
	a.UpdatedBy = &u.Username
	orID := ""
	if a.Provider == "openrouter" {
		orID = a.ID
	}
	pubCfg, syncState := setRuntimeProviderConfig(r.Context(), pool, u.Username, a.Provider, a.ID, orID)
	writeBotAudit(r.Context(), pool, u.Username, "bot-manager.provider-account.activate", "BotManagerProviderAccount", a.ID, map[string]any{"provider": a.Provider, "name": a.Name})
	serialized := serializeDBProviderAccount(a)
	resp := map[string]any{"config": pubCfg, "runtimeSync": syncState, "account": serialized}
	if asOpenRouterProfile {
		resp["profile"] = serialized
	}
	httpapi.OK(w, resp)
}

func deleteProviderAccount(w http.ResponseWriter, r *http.Request, cfg *config.Config, pool *pgxpool.Pool, id string) {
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
	var provider, name string
	var isActive bool
	if pool.QueryRow(r.Context(), `SELECT "provider","name","isActive" FROM "BotManagerProviderAccount" WHERE "id"=$1`, id).Scan(&provider, &name, &isActive) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Provider account not found", "NOT_FOUND")
		return
	}
	curCfg, _ := ensureGeneralConfig(r.Context(), pool)
	pub := stripInternalGeneralConfig(curCfg)
	if isActive || pub["activeProviderAccountId"] == id || pub["activeOpenRouterProfileId"] == id {
		httpapi.Fail(w, http.StatusConflict, "Activate another provider account before deleting this account", "ACCOUNT_ACTIVE")
		return
	}
	var assigned int
	_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerIdentity" WHERE "runtimeProviderAccountId"=$1 OR "runtimeOpenRouterProfileId"=$1`, id).Scan(&assigned)
	if assigned > 0 {
		httpapi.Fail(w, http.StatusConflict, "Provider account is assigned to a personality", "ACCOUNT_ASSIGNED")
		return
	}
	_, _ = pool.Exec(r.Context(), `DELETE FROM "BotManagerProviderAccount" WHERE "id"=$1`, id)
	markRuntimeDirty(r.Context(), pool, u.Username, "Provider account deleted: "+provider+"/"+name)
	writeBotAudit(r.Context(), pool, u.Username, "bot-manager.provider-account.delete", "BotManagerProviderAccount", id, map[string]any{"provider": provider, "name": name})
	httpapi.OK(w, map[string]bool{"deleted": true})
}

func loadIdentities(ctx context.Context, pool *pgxpool.Pool) []map[string]any {
	items, err := queryDBIdentities(ctx, pool, "")
	if err != nil {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, id := range items {
		out = append(out, serializeDBIdentity(id))
	}
	return out
}

func mountIdentityRoutes(pr chi.Router, cfg *config.Config, pool *pgxpool.Pool, store *storage.Service, rc *runtimeController) {
	pr.Get("/identities", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, loadIdentities(r.Context(), pool))
	})

	pr.Post("/identities", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var body struct {
			Name                       string         `json:"name"`
			RoleTitle                  string         `json:"roleTitle"`
			Description                string         `json:"description"`
			ProfileImageURL            *string        `json:"profileImageUrl"`
			Channels                   map[string]any `json:"channels"`
			Settings                   map[string]any `json:"settings"`
			ChatAccess                 map[string]any `json:"chatAccess"`
			RuntimeProvider            *string        `json:"runtimeProvider"`
			RuntimeProviderAccountID   *string        `json:"runtimeProviderAccountId"`
			RuntimeOpenRouterProfileID *string        `json:"runtimeOpenRouterProfileId"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		slug := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(body.Name), " ", "-")) + "-" + uuid.NewString()[:6]
		normCh := normalizeChannelConfigAliases(body.Channels)
		if normCh == nil {
			normCh = map[string]any{}
		}
		encCh := encryptSensitiveConfig(cfg.BotManagerEncKey, normCh, map[string]any{}, "")
		if missing := collectEnabledChannelMissingSecrets(encCh); len(missing) > 0 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Enabled channel is missing required secrets", "CHANNEL_SECRET_REQUIRED")
			return
		}
		rawSet := body.Settings
		if rawSet == nil {
			rawSet = map[string]any{}
		}
		encSet := encryptSensitiveConfig(cfg.BotManagerEncKey, rawSet, map[string]any{}, "")
		chJSON, _ := json.Marshal(encCh)
		setJSON, _ := json.Marshal(encSet)
		caJSON, _ := json.Marshal(normalizeChatAccess(body.ChatAccess))
		id := uuid.NewString()
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "BotManagerIdentity" ("id","slug","name","roleTitle","description","isActive","isMain","runtimeProvider","runtimeProviderAccountId","runtimeOpenRouterProfileId","profileImageUrl","channels","settings","chatAccess","createdBy","updatedBy","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,$5,false,false,$6,$7,$8,$9,$10,$11,$12,$13,$13,now(),now())`,
			id, slug, strings.TrimSpace(body.Name), strings.TrimSpace(body.RoleTitle), body.Description,
			body.RuntimeProvider, body.RuntimeProviderAccountID, body.RuntimeOpenRouterProfileID, body.ProfileImageURL,
			chJSON, setJSON, caJSON, u.Username)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to create identity", "INTERNAL_SERVER_ERROR")
			return
		}
		markRuntimeDirty(r.Context(), pool, u.Username, "Personality created: "+body.Name)
		if created, err := queryDBIdentityByID(r.Context(), pool, id); err == nil {
			httpapi.OKStatus(w, http.StatusCreated, serializeDBIdentity(*created))
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "slug": slug, "name": body.Name, "roleTitle": body.RoleTitle})
	})

	pr.Get("/identities/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		ident, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		detail := serializeDBIdentity(*ident)
		detail["files"] = loadIdentityFiles(r.Context(), pool, store, ident.ID)
		httpapi.OK(w, detail)
	})

	pr.Put("/identities/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		existing, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		var body map[string]any
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		nextName := existing.Name
		if v, ok := body["name"].(string); ok && strings.TrimSpace(v) != "" {
			nextName = strings.TrimSpace(v)
		}
		nextRole := existing.RoleTitle
		if v, ok := body["roleTitle"].(string); ok {
			nextRole = strings.TrimSpace(v)
		}
		nextDesc := existing.Description
		if v, ok := body["description"].(string); ok {
			nextDesc = v
		}
		nextImg := existing.ProfileImageURL
		if rawImg, exists := body["profileImageUrl"]; exists {
			if s, ok := rawImg.(string); ok && strings.TrimSpace(s) != "" {
				trimmed := strings.TrimSpace(s)
				nextImg = &trimmed
			} else {
				nextImg = nil
			}
		}
		nextChannels := existing.Channels
		if rawCh, exists := body["channels"]; exists {
			submittedCh := normalizeChannelConfigAliases(rawCh)
			nextChannels = asMap(mergeSubmittedSecretsForStorage(cfg.BotManagerEncKey, existing.Channels, submittedCh, ""))
			if missing := collectEnabledChannelMissingSecrets(nextChannels); len(missing) > 0 {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Enabled channel is missing required secrets", "CHANNEL_SECRET_REQUIRED")
				return
			}
		}
		nextSettings := existing.Settings
		if rawSet, exists := body["settings"]; exists {
			nextSettings = asMap(mergeSubmittedSecretsForStorage(cfg.BotManagerEncKey, existing.Settings, rawSet, ""))
		}
		nextChat := existing.ChatAccess
		if rawCA, exists := body["chatAccess"]; exists {
			nextChat = normalizeChatAccess(rawCA)
		}
		nextRP := existing.RuntimeProvider
		rpChanged := false
		if rawRP, exists := body["runtimeProvider"]; exists {
			if s, ok := rawRP.(string); ok && strings.TrimSpace(s) != "" {
				trimmed := strings.TrimSpace(s)
				rpChanged = nextRP == nil || *nextRP != trimmed
				nextRP = &trimmed
			} else {
				rpChanged = nextRP != nil
				nextRP = nil
			}
		}
		nextRPA := existing.RuntimeProviderAccountID
		accChanged := false
		if rawRPA, exists := body["runtimeProviderAccountId"]; exists {
			accChanged = true
			if s, ok := rawRPA.(string); ok && strings.TrimSpace(s) != "" {
				trimmed := strings.TrimSpace(s)
				nextRPA = &trimmed
			} else {
				nextRPA = nil
			}
		} else if rpChanged {
			nextRPA = nil
		}
		nextRORP := existing.RuntimeOpenRouterProfileID
		if rawOR, exists := body["runtimeOpenRouterProfileId"]; exists {
			accChanged = true
			if s, ok := rawOR.(string); ok && strings.TrimSpace(s) != "" && nextRP != nil && *nextRP == "openrouter" {
				trimmed := strings.TrimSpace(s)
				nextRORP = &trimmed
				if nextRPA == nil {
					nextRPA = &trimmed
				}
			} else {
				nextRORP = nil
			}
		} else if rpChanged {
			nextRORP = nil
		}
		if nextRP != nil && nextRPA == nil && (rpChanged || accChanged) {
			var fbID string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "BotManagerProviderAccount" WHERE "provider"=$1 ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT 1`, *nextRP).Scan(&fbID) == nil {
				nextRPA = &fbID
				if *nextRP == "openrouter" {
					nextRORP = &fbID
				}
			}
		}
		chJSON, _ := json.Marshal(nextChannels)
		setJSON, _ := json.Marshal(nextSettings)
		caJSON, _ := json.Marshal(nextChat)
		_, _ = pool.Exec(r.Context(), `
			UPDATE "BotManagerIdentity"
			SET "name"=$2,"roleTitle"=$3,"description"=$4,"profileImageUrl"=$5,
				"runtimeProvider"=$6,"runtimeProviderAccountId"=$7,"runtimeOpenRouterProfileId"=$8,
				"channels"=$9,"settings"=$10,"chatAccess"=$11,"updatedBy"=$12,"updatedAt"=now()
			WHERE "id"=$1`,
			id, nextName, nextRole, nextDesc, nextImg,
			nextRP, nextRPA, nextRORP,
			chJSON, setJSON, caJSON, u.Username)
		markRuntimeDirty(r.Context(), pool, u.Username, "Personality updated: "+nextName)
		if latest, err := queryDBIdentityByID(r.Context(), pool, id); err == nil {
			httpapi.OK(w, serializeDBIdentity(*latest))
			return
		}
		httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
	})

	pr.Patch("/identities/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		existing, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		generalCfg, _ := ensureGeneralConfig(r.Context(), pool)
		mode := runtimeModeFromConfig(generalCfg)
		if mode == "multi-active-personality" {
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
			markRuntimeDirty(r.Context(), pool, u.Username, "Active personality enabled: "+existing.Name)
		} else {
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=false,"updatedBy"=$2 WHERE "id"<>$1 AND "isActive"=true`, id, u.Username)
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isMain"=false,"updatedBy"=$2 WHERE "id"<>$1 AND "isMain"=true`, id, u.Username)
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=true,"isMain"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
			markRuntimeDirty(r.Context(), pool, u.Username, "Main personality changed: "+existing.Name)
		}
		if latest, err := queryDBIdentityByID(r.Context(), pool, id); err == nil {
			httpapi.OK(w, serializeDBIdentity(*latest))
			return
		}
		httpapi.OK(w, map[string]any{"id": id, "isActive": true})
	})

	pr.Patch("/identities/{id}/deactivate", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		existing, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		if existing.IsMain {
			httpapi.Fail(w, http.StatusConflict, "Main personality cannot be deactivated", "MAIN_PERSONALITY_REQUIRED")
			return
		}
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=false,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
		markRuntimeDirty(r.Context(), pool, u.Username, "Active personality disabled: "+existing.Name)
		if latest, err := queryDBIdentityByID(r.Context(), pool, id); err == nil {
			httpapi.OK(w, serializeDBIdentity(*latest))
			return
		}
		httpapi.OK(w, map[string]any{"id": id, "isActive": false})
	})

	pr.Patch("/identities/{id}/main", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		existing, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		generalCfg, _ := ensureGeneralConfig(r.Context(), pool)
		mode := runtimeModeFromConfig(generalCfg)
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isMain"=false,"updatedBy"=$2 WHERE "id"<>$1 AND "isMain"=true`, id, u.Username)
		if mode == "single-active-personality" {
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=false,"updatedBy"=$2 WHERE "id"<>$1 AND "isActive"=true`, id, u.Username)
		}
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isMain"=true,"isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
		markRuntimeDirty(r.Context(), pool, u.Username, "Main personality changed: "+existing.Name)
		if latest, err := queryDBIdentityByID(r.Context(), pool, id); err == nil {
			httpapi.OK(w, serializeDBIdentity(*latest))
			return
		}
		httpapi.OK(w, map[string]any{"id": id, "isMain": true, "isActive": true})
	})

	pr.Delete("/identities/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		existing, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		if existing.IsActive {
			httpapi.Fail(w, http.StatusConflict, "Active personality cannot be deleted", "ACTIVE_PERSONALITY")
			return
		}
		if existing.IsMain {
			httpapi.Fail(w, http.StatusConflict, "Main personality cannot be deleted", "MAIN_PERSONALITY_REQUIRED")
			return
		}
		files := loadIdentityFiles(r.Context(), pool, nil, existing.ID)
		_, _ = pool.Exec(r.Context(), `DELETE FROM "BotManagerIdentity" WHERE "id"=$1`, id)
		if store != nil {
			for _, f := range files {
				_ = store.Delete(r.Context(), f.ObjectPath)
			}
			if existing.ProfileImageObjectPath != nil && *existing.ProfileImageObjectPath != "" {
				_ = store.Delete(r.Context(), *existing.ProfileImageObjectPath)
			}
		}
		markRuntimeDirty(r.Context(), pool, u.Username, "Personality deleted: "+existing.Name)
		writeBotAudit(r.Context(), pool, u.Username, "bot-manager.identity.delete", "BotManagerIdentity", id, map[string]any{"name": existing.Name})
		httpapi.OK(w, map[string]bool{"deleted": true})
	})

	pr.Get("/identities/{id}/runtime-schedule", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"identityId": chi.URLParam(r, "id"), "start": nil, "stop": nil})
	})
	pr.Put("/identities/{id}/runtime-schedule", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"identityId": chi.URLParam(r, "id"), "start": nil, "stop": nil})
	})
	pr.Delete("/identities/{id}/runtime-schedule", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"deletedStart": false, "deletedStop": false})
	})

	pr.Get("/identities/{id}/telegram/topics", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		ident, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		httpapi.OK(w, serializeTelegramTopics(ident.ID, ident.Channels))
	})
	pr.Put("/identities/{id}/telegram/topic-lock", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		ident, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		var body map[string]any
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		rawLock := body
		if nested, ok := body["topicLock"]; ok && nested != nil {
			rawLock = asMap(nested)
		}
		nextChannels := asMap(ident.Channels)
		tg := asMap(asMap(normalizeChannelConfigAliases(ident.Channels))["telegram"])
		tg["topicLock"] = normalizeTelegramTopicLock(rawLock)
		tg["topicRegistry"] = normalizeTelegramTopicRegistry(tg["topicRegistry"])
		nextChannels["telegram"] = tg
		chJSON, _ := json.Marshal(nextChannels)
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "channels"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, chJSON, u.Username)
		syncState := markRuntimeDirty(r.Context(), pool, u.Username, "Telegram topic lock updated: "+ident.Name)
		resp := serializeTelegramTopics(ident.ID, nextChannels)
		resp["runtimeSync"] = syncState
		httpapi.OK(w, resp)
	})
	pr.Post("/identities/{id}/telegram/topics/manual", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		ident, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		var body struct {
			ChatID          string `json:"chatId"`
			Title           string `json:"title"`
			IsForum         *bool  `json:"isForum"`
			MessageThreadID any    `json:"messageThreadId"`
			TopicTitle      string `json:"topicTitle"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.ChatID) == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		isForum := true
		if body.IsForum != nil {
			isForum = *body.IsForum
		}
		now := httpapi.FormatISO(time.Now().UTC())
		tid := normalizeTelegramTopicID(body.MessageThreadID)
		topicTitle := strings.TrimSpace(body.TopicTitle)
		if topicTitle == "" && tid == telegramMainTopicID {
			topicTitle = "Main topic"
		}
		incoming := map[string]any{
			"groups": []any{
				map[string]any{
					"chatId":     strings.TrimSpace(body.ChatID),
					"title":      strings.TrimSpace(body.Title),
					"isForum":    isForum,
					"lastSeenAt": now,
					"source":     "manual",
					"topics": []any{
						map[string]any{
							"messageThreadId": tid,
							"title":           topicTitle,
							"lastSeenAt":      now,
							"source":          "manual",
						},
					},
				},
			},
		}
		tg := asMap(asMap(normalizeChannelConfigAliases(ident.Channels))["telegram"])
		tg["topicRegistry"] = mergeTelegramTopicRegistry(tg["topicRegistry"], incoming)
		tg["topicLock"] = normalizeTelegramTopicLock(tg["topicLock"])
		nextChannels := asMap(ident.Channels)
		nextChannels["telegram"] = tg
		chJSON, _ := json.Marshal(nextChannels)
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "channels"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, chJSON, u.Username)
		httpapi.OK(w, serializeTelegramTopics(ident.ID, nextChannels))
	})
	pr.Post("/identities/{id}/telegram/topics/refresh", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		if _, err := queryDBIdentityByID(r.Context(), pool, id); err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		pull, err := applyRuntimeTelegramTopicPull(r.Context(), rc, u.Username, id)
		if err != nil {
			httpapi.Fail(w, http.StatusBadGateway, err.Error(), "RUNTIME_REQUEST_FAILED")
			return
		}
		latest, _ := queryDBIdentityByID(r.Context(), pool, id)
		resp := serializeTelegramTopics(latest.ID, latest.Channels)
		resp["pull"] = pull
		httpapi.OK(w, resp)
	})

	pr.Post("/identities/{id}/default-files/regenerate", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"regenerated": true, "updatedPaths": []string{}, "skippedPaths": []string{}})
	})
	pr.Get("/identities/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := queryDBIdentityByID(r.Context(), pool, id); err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		httpapi.OK(w, loadIdentityFiles(r.Context(), pool, store, id))
	})
	pr.Get("/identities/{id}/files/proxy", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		objPath := r.URL.Query().Get("path")
		ident, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		allowed := false
		if ident.ProfileImageObjectPath != nil && *ident.ProfileImageObjectPath == objPath {
			allowed = true
		}
		if !allowed {
			for _, f := range loadIdentityFiles(r.Context(), pool, nil, id) {
				if f.ObjectPath == objPath {
					allowed = true
					break
				}
			}
		}
		if !allowed || store == nil {
			httpapi.Fail(w, http.StatusForbidden, "File path is not part of this personality", "FORBIDDEN")
			return
		}
		obj, err := store.Read(r.Context(), objPath)
		if err != nil || obj == nil {
			httpapi.Fail(w, http.StatusNotFound, "File not found", "NOT_FOUND")
			return
		}
		ct := obj.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(obj.Data)
	})
	pr.Put("/identities/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Path        string `json:"path"`
			Kind        string `json:"kind"`
			Content     string `json:"content"`
			ContentType string `json:"contentType"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		wp := normalizeWorkspacePath(body.Path)
		if wp == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid workspace file path", "VALIDATION_ERROR")
			return
		}
		if isReadOnlyWorkspacePath(wp) {
			httpapi.Fail(w, http.StatusForbidden, "This workspace file is read-only and managed by runtime history", "FORBIDDEN")
			return
		}
		ident, err := queryDBIdentityByID(r.Context(), pool, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		saved, err := saveIdentityFile(r.Context(), pool, store, *ident, wp, body.Kind, body.Content, body.ContentType, u.Username)
		if err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, err.Error(), "VALIDATION_ERROR")
			return
		}
		markRuntimeDirty(r.Context(), pool, u.Username, "Workspace file saved: "+saved.Path)
		httpapi.OK(w, saved)
	})
	pr.Delete("/identities/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Path string `json:"path"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		wp := normalizeWorkspacePath(body.Path)
		if wp == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid workspace file path", "VALIDATION_ERROR")
			return
		}
		if isProtectedWorkspacePath(wp) {
			httpapi.Fail(w, http.StatusForbidden, "Default workspace files are protected from delete", "FORBIDDEN")
			return
		}
		var fid, objPath string
		if pool.QueryRow(r.Context(), `SELECT "id","objectPath" FROM "BotManagerIdentityFile" WHERE "identityId"=$1 AND "path"=$2`, id, wp).Scan(&fid, &objPath) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Workspace file not found", "NOT_FOUND")
			return
		}
		_, _ = pool.Exec(r.Context(), `DELETE FROM "BotManagerIdentityFile" WHERE "id"=$1`, fid)
		if store != nil {
			_ = store.Delete(r.Context(), objPath)
		}
		markRuntimeDirty(r.Context(), pool, u.Username, "Workspace file deleted: "+wp)
		httpapi.OK(w, map[string]bool{"deleted": true})
	})
	pr.Post("/identities/{id}/profile-image", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"updated": true})
	})
}
