package botmanager

import (
	"bytes"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

func canManageBots(u *auth.AuthUser) bool {
	return auth.HasPL7MaintenanceAccess(u)
}

func Router(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)
	r.Use(auth.Allow(canManageBots))

	r.Get("/summary", func(w http.ResponseWriter, r *http.Request) {
		var identities, providers, profiles int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerIdentity"`).Scan(&identities)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount"`).Scan(&providers)
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerOpenRouterProfile"`).Scan(&profiles)
		httpapi.OK(w, map[string]any{
			"identities":         identities,
			"providerAccounts":   providers,
			"openRouterProfiles": profiles,
			"encryptionReady":    cfg.BotManagerEncKey != "",
			"zeroClawConfigured": cfg.ZeroClawBaseURL != "",
			"runtimeSync":        map[string]any{"status": "ready"},
		})
	})

	r.Get("/identities", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `SELECT "id","name","slug","isActive","isMain","updatedAt" FROM "BotManagerIdentity" ORDER BY "isMain" DESC, "name" ASC`)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, slug string
			var active, main bool
			var upd time.Time
			if rows.Scan(&id, &name, &slug, &active, &main, &upd) == nil {
				out = append(out, map[string]any{"id": id, "name": name, "slug": slug, "isActive": active, "isMain": main, "updatedAt": httpapi.FormatISO(upd)})
			}
		}
		httpapi.OK(w, out)
	})

	r.Get("/provider-accounts", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 25, 100)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerProviderAccount"`).Scan(&total)
		rows, err := pool.Query(r.Context(), `SELECT "id","provider","name","modelId","isActive","updatedAt" FROM "BotManagerProviderAccount" ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err != nil {
			httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, provider, name, modelID string
			var active bool
			var upd time.Time
			if rows.Scan(&id, &provider, &name, &modelID, &active, &upd) == nil {
				items = append(items, map[string]any{"id": id, "provider": provider, "name": name, "modelId": modelID, "isActive": active, "updatedAt": httpapi.FormatISO(upd)})
			}
		}
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.Get("/openrouter-profiles", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 25, 100)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "BotManagerOpenRouterProfile"`).Scan(&total)
		rows, err := pool.Query(r.Context(), `SELECT "id","name","modelId","isActive","updatedAt" FROM "BotManagerOpenRouterProfile" ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT $1 OFFSET $2`, p.Take, p.Skip)
		if err != nil {
			httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, name, modelID string
			var active bool
			var upd time.Time
			if rows.Scan(&id, &name, &modelID, &active, &upd) == nil {
				items = append(items, map[string]any{"id": id, "name": name, "modelId": modelID, "isActive": active, "updatedAt": httpapi.FormatISO(upd)})
			}
		}
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.Get("/runtime/status", func(w http.ResponseWriter, r *http.Request) {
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

	r.Post("/sync", func(w http.ResponseWriter, r *http.Request) {
		if cfg.ZeroClawBaseURL == "" || cfg.ZeroClawReloadToken == "" {
			httpapi.OK(w, map[string]any{"synced": false, "reason": "ZeroClaw reload endpoint not configured"})
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(cfg.ZeroClawBaseURL, "/")+"/internal/reload", bytes.NewReader([]byte("{}")))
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

	r.Get("/backups", func(w http.ResponseWriter, r *http.Request) {
		p := httpapi.ParsePagination(r, 20, 100)
		httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
	})

	return r
}
