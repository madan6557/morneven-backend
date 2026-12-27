package mapmod

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/canonsync"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

type Marker struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	Description string  `json:"description"`
	LoreLink    *string `json:"loreLink"`
}

var validMapStatuses = map[string]bool{"safe": true, "caution": true, "danger": true, "restricted": true, "mission": true}

func ParseMarkersBody(raw []byte) ([]Marker, bool) {
	var arr []Marker
	if json.Unmarshal(raw, &arr) == nil {
		if validateMarkers(arr) {
			return arr, true
		}
		return nil, false
	}
	var wrapped struct {
		Markers []Marker `json:"markers"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && wrapped.Markers != nil && validateMarkers(wrapped.Markers) {
		return wrapped.Markers, true
	}
	return nil, false
}

func validateMarkers(ms []Marker) bool {
	for _, m := range ms {
		if strings.TrimSpace(m.Name) == "" || !validMapStatuses[m.Status] || m.X < -180 || m.X > 180 || m.Y < -90 || m.Y > 90 {
			return false
		}
	}
	return true
}

func Router(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service, syncSvc *SyncService, pulse *PulseHub) http.Handler {
	r := chi.NewRouter()
	isPL7 := func(u *auth.AuthUser) bool { return u != nil && u.Level == 7 }

	r.Mount("/atlas", atlasRouter(pool, authSvc))
	r.Get("/pulse", pulse.HandlePulse)
	r.Get("/pulse/stream", pulse.HandleStream)

	r.Get("/context", func(w http.ResponseWriter, r *http.Request) {
		ctx, err := syncSvc.BuildAtlasContext(r.Context())
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Atlas context unavailable", "INTERNAL_SERVER_ERROR")
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=10, stale-while-revalidate=30")
		httpapi.OK(w, ctx)
	})

	r.With(authSvc.Middleware, auth.Allow(isPL7)).Get("/pulse/admin/status", func(w http.ResponseWriter, r *http.Request) {
		configured := cfg.WorldPulseURL != "" && cfg.WorldPulseKey != ""
		adminWrite := cfg.WorldPulseURL != "" && cfg.WorldPulseAdminKey != ""
		reachable := false
		var tick any
		proposals := []any{}
		if configured {
			resp, err := security.ProxyHTTPClient(3 * 1e9).Get(strings.TrimRight(cfg.WorldPulseURL, "/") + "/healthz")
			if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
				reachable = true
				var h map[string]any
				_ = json.NewDecoder(resp.Body).Decode(&h)
				tick = h["tick"]
			}
			if resp != nil {
				_ = resp.Body.Close()
			}
		}
		if adminWrite && reachable {
			if code, out, err := syncSvc.AdminCall(r.Context(), http.MethodGet, "/v1/admin/proposals", nil); err == nil && code < 300 {
				if ps, ok := out["proposals"].([]any); ok {
					proposals = ps
				}
			}
		}
		httpapi.OK(w, map[string]any{
			"pulseConfigured":   configured,
			"pulseReachable":    reachable,
			"adminWriteEnabled": adminWrite,
			"tick":              tick,
			"proposals":         proposals,
			"sync":              syncSvc.GetState(),
		})
	})

	r.With(authSvc.Middleware, auth.Allow(isPL7)).Post("/pulse/admin/shocks", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		code, out, err := syncSvc.AdminCall(r.Context(), http.MethodPost, "/v1/admin/shocks", body)
		if err != nil || code >= 400 {
			if code == 0 {
				code = http.StatusBadGateway
			}
			msg := "World Pulse shock failed"
			if err != nil {
				msg = err.Error()
			}
			httpapi.Fail(w, code, msg, "PULSE_ADMIN_ERROR")
			return
		}
		pulse.Invalidate()
		go syncSvc.SyncEvents(context.Background())
		syncSvc.InvalidateContextCache()
		httpapi.OK(w, out)
	})

	r.With(authSvc.Middleware, auth.Allow(isPL7)).Post("/pulse/admin/proposals", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		code, out, err := syncSvc.AdminCall(r.Context(), http.MethodPost, "/v1/admin/proposals", body)
		if err != nil || code >= 400 {
			if code == 0 {
				code = http.StatusBadGateway
			}
			msg := "World Pulse proposal decision failed"
			if err != nil {
				msg = err.Error()
			}
			httpapi.Fail(w, code, msg, "PULSE_ADMIN_ERROR")
			return
		}
		pulse.Invalidate()
		go syncSvc.SyncEvents(context.Background())
		syncSvc.InvalidateContextCache()
		httpapi.OK(w, out)
	})

	r.With(authSvc.Middleware, auth.Allow(isPL7)).Post("/pulse/promote-event", func(w http.ResponseWriter, r *http.Request) {
		var ev PulseEvent
		if err := httpapi.DecodeJSON(r, &ev); err != nil || ev.ID == "" || ev.Message == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		u := auth.UserFromContext(r.Context())
		id, err := syncSvc.PromoteEvent(r.Context(), ev, u.ID)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Could not promote event", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"id": id, "title": ev.Message})
	})

	r.With(authSvc.Middleware, auth.Allow(isPL7)).Post("/canon-sync", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		res, err := canonsync.Sync(r.Context(), pool, "src/seeds", u.Username)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Canon sync failed: "+err.Error(), "CANON_SYNC_FAILED")
			return
		}
		syncSvc.InvalidateContextCache()
		httpapi.OK(w, res)
	})

	r.With(authSvc.Middleware).Get("/markers", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `SELECT "id","name","status"::text,"x","y","description","loreLink" FROM "MapMarker" ORDER BY "name" ASC`)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load markers", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		out := []Marker{}
		for rows.Next() {
			var m Marker
			if rows.Scan(&m.ID, &m.Name, &m.Status, &m.X, &m.Y, &m.Description, &m.LoreLink) == nil {
				out = append(out, m)
			}
		}
		httpapi.OK(w, out)
	})

	r.With(authSvc.Middleware, auth.Allow(auth.CanWriteMap)).Put("/markers", func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		if err := httpapi.DecodeJSON(r, &raw); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		markers, ok := ParseMarkersBody(raw)
		if !ok {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		tx, err := pool.Begin(r.Context())
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
			return
		}
		defer func() { _ = tx.Rollback(r.Context()) }()
		_, _ = tx.Exec(r.Context(), `DELETE FROM "MapMarker"`)
		for _, m := range markers {
			id := m.ID
			if id == "" {
				id = uuid.NewString()
			}
			_, err = tx.Exec(r.Context(), `INSERT INTO "MapMarker" ("id","name","status","x","y","description","loreLink") VALUES ($1,$2,$3::"MapStatus",$4,$5,$6,$7)`,
				id, m.Name, m.Status, m.X, m.Y, m.Description, m.LoreLink)
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to save markers", "INTERNAL_SERVER_ERROR")
				return
			}
		}
		_ = tx.Commit(r.Context())
		syncSvc.InvalidateContextCache()
		httpapi.OK(w, markers)
	})

	r.With(authSvc.Middleware).Get("/image", func(w http.ResponseWriter, r *http.Request) {
		var imgURL string
		_ = pool.QueryRow(r.Context(), `SELECT "imageUrl" FROM "MapImage" WHERE "id"='main'`).Scan(&imgURL)
		if strings.Contains(imgURL, "placeholder.local") {
			imgURL = ""
		}
		httpapi.OK(w, map[string]any{"url": imgURL})
	})

	r.With(authSvc.Middleware, auth.Allow(auth.CanWriteMap)).Put("/image", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		imgURL, _ := body["imageUrl"].(string)
		if imgURL == "" {
			imgURL, _ = body["url"].(string)
		}
		if len(imgURL) > 2000 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "MapImage" ("id","imageUrl","updatedAt") VALUES ('main',$1,now())
			ON CONFLICT ("id") DO UPDATE SET "imageUrl"=EXCLUDED."imageUrl","updatedAt"=now()`, imgURL)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to save map image", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]any{"id": "main", "imageUrl": imgURL})
	})

	return r
}
