package botmanager

import (
	"context"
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
)

func scanProviderAccounts(rows interface {
	Next() bool
	Scan(...any) error
}) []map[string]any {
	items := []map[string]any{}
	for rows.Next() {
		var id, provider, name, modelID, notes string
		var kp, apiBase *string
		var tagsRaw []byte
		var active bool
		var upd time.Time
		if rows.Scan(&id, &provider, &name, &kp, &modelID, &apiBase, &tagsRaw, &notes, &active, &upd) == nil {
			var tags any = []any{}
			_ = json.Unmarshal(tagsRaw, &tags)
			items = append(items, map[string]any{
				"id": id, "provider": provider, "name": name, "keyPreview": kp,
				"modelId": modelID, "apiBase": apiBase, "tags": tags, "notes": notes,
				"isActive": active, "updatedAt": httpapi.FormatISO(upd),
			})
		}
	}
	return items
}

func listAllProviderAccounts(ctx context.Context, pool *pgxpool.Pool) []map[string]any {
	rows, err := pool.Query(ctx, `SELECT "id","provider","name","keyPreview","modelId","apiBase","tags","notes","isActive","updatedAt" FROM "BotManagerProviderAccount" ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT 100`)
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

func createProviderAccount(w http.ResponseWriter, r *http.Request, cfg *config.Config, pool *pgxpool.Pool, forcedProvider string) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		Provider string   `json:"provider"`
		Name     string   `json:"name"`
		APIKey   string   `json:"apiKey"`
		APIBase  *string  `json:"apiBase"`
		ModelID  string   `json:"modelId"`
		Tags     []string `json:"tags"`
		Notes    string   `json:"notes"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	if forcedProvider != "" {
		body.Provider = forcedProvider
	}
	if body.Provider == "" || body.Name == "" || body.APIKey == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Provider, name, and apiKey required", "VALIDATION_ERROR")
		return
	}
	payload := map[string]any{"apiKey": body.APIKey, "apiBase": body.APIBase, "modelId": body.ModelID}
	rawBytes, _ := json.Marshal(payload)
	enc := string(rawBytes)
	if cfg.BotManagerEncKey != "" {
		if e, err := EncryptJSON(cfg.BotManagerEncKey, payload); err == nil {
			enc = e
		}
	}
	tagsJSON, _ := json.Marshal(body.Tags)
	if string(tagsJSON) == "null" {
		tagsJSON = []byte("[]")
	}
	id := uuid.NewString()
	_, err := pool.Exec(r.Context(), `
		INSERT INTO "BotManagerProviderAccount" ("id","provider","name","encryptedValue","keyPreview","modelId","apiBase","tags","notes","metadata","isActive","updatedBy","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'{}',false,$10,now(),now())`,
		id, body.Provider, body.Name, enc, keyPreview(body.APIKey), body.ModelID, body.APIBase, tagsJSON, body.Notes, u.Username)
	if err != nil {
		httpapi.Fail(w, http.StatusConflict, "Provider account already exists", "ACCOUNT_EXISTS")
		return
	}
	httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "provider": body.Provider, "name": body.Name, "keyPreview": keyPreview(body.APIKey), "modelId": body.ModelID, "isActive": false})
}

func updateProviderAccount(w http.ResponseWriter, r *http.Request, cfg *config.Config, pool *pgxpool.Pool, id string) {
	u := auth.UserFromContext(r.Context())
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
		return
	}
	if name, ok := body["name"].(string); ok && name != "" {
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "name"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, name, u.Username)
	}
	if modelID, ok := body["modelId"].(string); ok {
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "modelId"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, modelID, u.Username)
	}
	if notes, ok := body["notes"].(string); ok {
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "notes"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, notes, u.Username)
	}
	if apiKey, ok := body["apiKey"].(string); ok && strings.TrimSpace(apiKey) != "" {
		payload := map[string]any{"apiKey": apiKey, "modelId": body["modelId"]}
		rawBytes, _ := json.Marshal(payload)
		enc := string(rawBytes)
		if cfg.BotManagerEncKey != "" {
			if e, err := EncryptJSON(cfg.BotManagerEncKey, payload); err == nil {
				enc = e
			}
		}
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "encryptedValue"=$2,"keyPreview"=$3,"updatedBy"=$4,"updatedAt"=now() WHERE "id"=$1`, id, enc, keyPreview(apiKey), u.Username)
	}
	httpapi.OK(w, map[string]any{"id": id, "updated": true})
}

func activateProviderAccount(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, id string) {
	u := auth.UserFromContext(r.Context())
	var provider string
	if pool.QueryRow(r.Context(), `SELECT "provider" FROM "BotManagerProviderAccount" WHERE "id"=$1`, id).Scan(&provider) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Provider account not found", "NOT_FOUND")
		return
	}
	_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "isActive"=false,"updatedBy"=$2 WHERE "provider"=$1`, provider, u.Username)
	_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerProviderAccount" SET "isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
	httpapi.OK(w, map[string]any{"id": id, "provider": provider, "isActive": true})
}

func deleteProviderAccount(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, id string) {
	var isActive bool
	if pool.QueryRow(r.Context(), `SELECT "isActive" FROM "BotManagerProviderAccount" WHERE "id"=$1`, id).Scan(&isActive) != nil {
		httpapi.Fail(w, http.StatusNotFound, "Provider account not found", "NOT_FOUND")
		return
	}
	if isActive {
		httpapi.Fail(w, http.StatusConflict, "Active provider account cannot be deleted", "ACCOUNT_ACTIVE")
		return
	}
	_, _ = pool.Exec(r.Context(), `DELETE FROM "BotManagerProviderAccount" WHERE "id"=$1`, id)
	httpapi.OK(w, map[string]bool{"deleted": true})
}

func loadIdentities(ctx context.Context, pool *pgxpool.Pool) []map[string]any {
	rows, err := pool.Query(ctx, `
		SELECT "id","slug","name","roleTitle","description","isActive","isMain","runtimeProvider","runtimeProviderAccountId","runtimeOpenRouterProfileId","profileImageUrl","channels","settings","chatAccess","updatedAt"
		FROM "BotManagerIdentity" ORDER BY "isActive" DESC, "isMain" DESC, "updatedAt" DESC`)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, slug, name, roleTitle, desc string
		var active, main bool
		var rp, rpa, rorp, img *string
		var chRaw, setRaw, caRaw []byte
		var upd time.Time
		if rows.Scan(&id, &slug, &name, &roleTitle, &desc, &active, &main, &rp, &rpa, &rorp, &img, &chRaw, &setRaw, &caRaw, &upd) == nil {
			var ch, set, ca any
			_ = json.Unmarshal(chRaw, &ch)
			_ = json.Unmarshal(setRaw, &set)
			_ = json.Unmarshal(caRaw, &ca)
			out = append(out, map[string]any{
				"id": id, "slug": slug, "name": name, "roleTitle": roleTitle, "description": desc,
				"isActive": active, "isMain": main, "runtimeProvider": rp,
				"runtimeProviderAccountId": rpa, "runtimeOpenRouterProfileId": rorp,
				"profileImageUrl": img, "channels": ch, "settings": set, "chatAccess": ca,
				"updatedAt": httpapi.FormatISO(upd),
			})
		}
	}
	return out
}

func mountIdentityRoutes(pr chi.Router, cfg *config.Config, pool *pgxpool.Pool) {
	pr.Get("/identities", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, loadIdentities(r.Context(), pool))
	})

	pr.Post("/identities", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var body struct {
			Name        string         `json:"name"`
			RoleTitle   string         `json:"roleTitle"`
			Description string         `json:"description"`
			Channels    map[string]any `json:"channels"`
			Settings    map[string]any `json:"settings"`
			ChatAccess  map[string]any `json:"chatAccess"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		slug := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(body.Name), " ", "-")) + "-" + uuid.NewString()[:6]
		chJSON, _ := json.Marshal(body.Channels)
		if string(chJSON) == "null" {
			chJSON = []byte("{}")
		}
		setJSON, _ := json.Marshal(body.Settings)
		if string(setJSON) == "null" {
			setJSON = []byte("{}")
		}
		caJSON, _ := json.Marshal(body.ChatAccess)
		if string(caJSON) == "null" {
			caJSON = []byte(`{"mode":"disabled","allowBotToBot":false,"maxTurns":2,"maxTokensPerRun":1200}`)
		}
		id := uuid.NewString()
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "BotManagerIdentity" ("id","slug","name","roleTitle","description","isActive","isMain","channels","settings","chatAccess","createdBy","updatedBy","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,$5,false,false,$6,$7,$8,$9,$9,now(),now())`,
			id, slug, body.Name, body.RoleTitle, body.Description, chJSON, setJSON, caJSON, u.Username)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to create identity", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "slug": slug, "name": body.Name, "roleTitle": body.RoleTitle})
	})

	pr.Get("/identities/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		for _, item := range loadIdentities(r.Context(), pool) {
			if item["id"] == id {
				httpapi.OK(w, item)
				return
			}
		}
		httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
	})

	pr.Put("/identities/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var body map[string]any
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		if v, ok := body["name"].(string); ok && v != "" {
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "name"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, v, u.Username)
		}
		if v, ok := body["roleTitle"].(string); ok {
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "roleTitle"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, v, u.Username)
		}
		if v, ok := body["description"].(string); ok {
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "description"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, v, u.Username)
		}
		if v, ok := body["channels"]; ok {
			b, _ := json.Marshal(v)
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "channels"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, b, u.Username)
		}
		if v, ok := body["settings"]; ok {
			b, _ := json.Marshal(v)
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "settings"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, b, u.Username)
		}
		if v, ok := body["chatAccess"]; ok {
			b, _ := json.Marshal(v)
			_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "chatAccess"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, b, u.Username)
		}
		for _, item := range loadIdentities(r.Context(), pool) {
			if item["id"] == id {
				httpapi.OK(w, item)
				return
			}
		}
		httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
	})

	pr.Patch("/identities/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
		httpapi.OK(w, map[string]any{"id": id, "isActive": true})
	})
	pr.Patch("/identities/{id}/deactivate", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isActive"=false,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1 AND "isMain"=false`, id, u.Username)
		httpapi.OK(w, map[string]any{"id": id, "isActive": false})
	})
	pr.Patch("/identities/{id}/main", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isMain"=false,"updatedBy"=$1`, u.Username)
		_, _ = pool.Exec(r.Context(), `UPDATE "BotManagerIdentity" SET "isMain"=true,"isActive"=true,"updatedBy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, u.Username)
		httpapi.OK(w, map[string]any{"id": id, "isMain": true, "isActive": true})
	})
	pr.Delete("/identities/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		var isActive, isMain bool
		if pool.QueryRow(r.Context(), `SELECT "isActive","isMain" FROM "BotManagerIdentity" WHERE "id"=$1`, id).Scan(&isActive, &isMain) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Bot personality not found", "NOT_FOUND")
			return
		}
		if isActive || isMain {
			httpapi.Fail(w, http.StatusConflict, "Active or main personality cannot be deleted", "ACTIVE_PERSONALITY")
			return
		}
		_, _ = pool.Exec(r.Context(), `DELETE FROM "BotManagerIdentity" WHERE "id"=$1`, id)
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
		httpapi.OK(w, map[string]any{"groups": []any{}, "topicLock": map[string]any{"enabled": false, "groups": []any{}}})
	})
	pr.Put("/identities/{id}/telegram/topic-lock", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"saved": true})
	})
	pr.Post("/identities/{id}/telegram/topics/manual", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"saved": true})
	})
	pr.Post("/identities/{id}/telegram/topics/refresh", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"refreshed": true})
	})

	pr.Post("/identities/{id}/default-files/regenerate", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"regenerated": true})
	})
	pr.Get("/identities/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		rows, err := pool.Query(r.Context(), `SELECT "id","path","objectPath","contentType","updatedAt" FROM "BotManagerIdentityFile" WHERE "identityId"=$1 ORDER BY "path" ASC`, id)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var fid, path, objPath, ct string
			var upd time.Time
			if rows.Scan(&fid, &path, &objPath, &ct, &upd) == nil {
				out = append(out, map[string]any{"id": fid, "path": path, "objectPath": objPath, "contentType": ct, "updatedAt": httpapi.FormatISO(upd)})
			}
		}
		httpapi.OK(w, out)
	})
	pr.Get("/identities/{id}/files/proxy", func(w http.ResponseWriter, r *http.Request) {
		httpapi.Fail(w, http.StatusNotFound, "File not found", "NOT_FOUND")
	})
	pr.Put("/identities/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"saved": true})
	})
	pr.Delete("/identities/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]bool{"deleted": true})
	})
	pr.Post("/identities/{id}/profile-image", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"updated": true})
	})
}
