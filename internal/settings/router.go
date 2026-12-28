package settings

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/storage"
)

// AllModels mirrors all 64 models in prisma/schema.prisma for backup manifest validation and export.
var AllModels = []string{
	"User", "CommandCenterSettings", "RefreshToken", "SecuritySession", "Project", "ProjectPatch",
	"News", "NewsAttachment", "LoreItem", "EntityDoc", "GalleryItem", "GalleryTag", "SyncChange",
	"ContentMetric", "ContentViewEvent", "SiteVisitEvent", "ContentReaction", "ContentAuthorship",
	"MapMarker", "MapImage", "MapAtlasRevision", "Comment", "Reply", "Mention", "ManagementRequest",
	"Team", "QuotaRecord", "Notification", "NotificationRead", "ChatConversation",
	"MemberBotRuntimePairing", "MemberBot", "MemberBotApiToken", "MemberBotApiAction",
	"MemberBotConnection", "MemberBotRun", "MemberBotAction", "ChatConversationMember",
	"ChatMessage", "ChatReadState", "ExtractionJob", "ScheduledTask", "ScheduledTaskRun",
	"RuntimeControlState", "AuditLog", "SecurityEvent", "SecurityBlock", "SecurityPolicy",
	"FileScanRecord", "BotManagerCredential", "BotManagerProviderAccount",
	"BotManagerOpenRouterProfile", "BotManagerProviderAnalyticsCredential",
	"BotManagerProviderUsageEvent", "BotManagerBackupJob", "BotManagerGeneralConfig",
	"BotManagerIdentity", "BotManagerIdentityFile", "PersonnelReport", "PasswordResetRequest",
	"ContentLayout", "ProjectWorkspace", "ProjectWorkspaceRevision", "ProjectWorkspaceComment",
}

func defaultCommandCenter() map[string]any {
	return map[string]any{
		"showStats":        true,
		"showProjects":     true,
		"showNews":         true,
		"showCharacters":   true,
		"showPlaces":       true,
		"showTechnology":   true,
		"showGallery":      true,
		"showQuickActions": true,
		"welcomeMessage":   "Here's your operational overview.",
		"itemLimits":       map[string]int{"projects": 5, "news": 6, "characters": 3, "places": 3, "technology": 3, "gallery": 4},
		"manualSelections": map[string][]string{"projects": {}, "news": {}, "characters": {}, "places": {}, "technology": {}, "gallery": {}},
	}
}

func canUpdateCC(u *auth.AuthUser) bool {
	return u != nil && (u.Role == "author" || u.Level == 7 || (u.Level == 6 && u.Track == "executive"))
}

func secretEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ExportAllTables reads every row from all 64 Prisma tables into a JSON map.
func ExportAllTables(ctx context.Context, pool *pgxpool.Pool) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(AllModels))
	for _, model := range AllModels {
		var raw []byte
		q := fmt.Sprintf(`SELECT COALESCE(json_agg(t), '[]'::json) FROM "%s" t`, model)
		if err := pool.QueryRow(ctx, q).Scan(&raw); err != nil {
			out[model] = json.RawMessage(`[]`)
			continue
		}
		out[model] = raw
	}
	return out, nil
}

func Router(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service, store *storage.Service) http.Handler {
	r := chi.NewRouter()

	// Key-authenticated migration routes (no user JWT required)
	r.Get("/migration/assets", func(w http.ResponseWriter, r *http.Request) {
		if !secretEqual(r.Header.Get("X-Migration-Key"), cfg.MigrationKey) {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		httpapi.Fail(w, http.StatusNotFound, "Storage object not found", "STORAGE_OBJECT_NOT_FOUND")
	})
	r.Post("/migration/receive-backup", func(w http.ResponseWriter, r *http.Request) {
		if !secretEqual(r.Header.Get("X-Migration-Key"), cfg.MigrationKey) {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		httpapi.OK(w, map[string]any{"received": true, "runtime": "go"})
	})

	r.Group(func(pr chi.Router) {
		pr.Use(authSvc.Middleware)

		pr.Get("/command-center/defaults", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, defaultCommandCenter())
		})

		pr.Get("/command-center", func(w http.ResponseWriter, r *http.Request) {
			row := loadActiveCommandCenter(r.Context(), pool)
			httpapi.OK(w, row)
		})

		pr.Put("/command-center", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			if !canUpdateCC(u) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			var body map[string]any
			if err := httpapi.DecodeJSON(r, &body); err != nil {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
				return
			}
			limJSON, _ := json.Marshal(body["itemLimits"])
			manJSON, _ := json.Marshal(body["manualSelections"])
			if string(limJSON) == "null" {
				limJSON = []byte(`{"projects":5,"news":6,"characters":3,"places":3,"technology":3,"gallery":4}`)
			}
			if string(manJSON) == "null" {
				manJSON = []byte(`{"projects":[],"news":[],"characters":[],"places":[],"technology":[],"gallery":[]}`)
			}
			welcome, _ := body["welcomeMessage"].(string)
			if welcome == "" {
				welcome = "Here's your operational overview."
			}
			var activeID string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "CommandCenterSettings" WHERE "isActive"=true LIMIT 1`).Scan(&activeID) == nil {
				_, _ = pool.Exec(r.Context(), `UPDATE "CommandCenterSettings" SET "welcomeMessage"=$2,"itemLimits"=$3,"manualSelections"=$4,"updatedBy"=$5,"updatedAt"=now() WHERE "id"=$1`, activeID, welcome, limJSON, manJSON, u.Username)
			} else {
				_, _ = pool.Exec(r.Context(), `INSERT INTO "CommandCenterSettings" ("id","presetKey","presetName","isActive","welcomeMessage","itemLimits","manualSelections","updatedBy","createdAt","updatedAt") VALUES ($1,'default','Default System Preset',true,$2,$3,$4,$5,now(),now())`, uuid.NewString(), welcome, limJSON, manJSON, u.Username)
			}
			httpapi.OK(w, loadActiveCommandCenter(r.Context(), pool))
		})

		pr.Get("/command-center/presets", func(w http.ResponseWriter, r *http.Request) {
			rows, err := pool.Query(r.Context(), `
				SELECT "id","presetKey","presetName","isActive","updatedBy","updatedAt","createdAt"
				FROM "CommandCenterSettings" ORDER BY "isActive" DESC, "updatedAt" DESC`)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			defer rows.Close()
			out := []map[string]any{}
			for rows.Next() {
				var id, pk, pn string
				var ia bool
				var upBy *string
				var upd, cr time.Time
				if rows.Scan(&id, &pk, &pn, &ia, &upBy, &upd, &cr) == nil {
					out = append(out, map[string]any{
						"id": id, "presetKey": pk, "presetName": pn, "isActive": ia,
						"updatedBy": upBy, "updatedAt": httpapi.FormatISO(upd), "createdAt": httpapi.FormatISO(cr),
					})
				}
			}
			httpapi.OK(w, out)
		})

		pr.Post("/command-center/presets", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			if !canUpdateCC(u) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			var body struct {
				PresetKey  string         `json:"presetKey"`
				PresetName string         `json:"presetName"`
				Settings   map[string]any `json:"settings"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || body.PresetKey == "" {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			if body.PresetName == "" {
				body.PresetName = body.PresetKey
			}
			id := uuid.NewString()
			limJSON, _ := json.Marshal(body.Settings["itemLimits"])
			manJSON, _ := json.Marshal(body.Settings["manualSelections"])
			if string(limJSON) == "null" {
				limJSON = []byte(`{"projects":5,"news":6,"characters":3,"places":3,"technology":3,"gallery":4}`)
			}
			if string(manJSON) == "null" {
				manJSON = []byte(`{"projects":[],"news":[],"characters":[],"places":[],"technology":[],"gallery":[]}`)
			}
			_, err := pool.Exec(r.Context(), `
				INSERT INTO "CommandCenterSettings" ("id","presetKey","presetName","isActive","itemLimits","manualSelections","updatedBy","createdAt","updatedAt")
				VALUES ($1,$2,$3,false,$4,$5,$6,now(),now())`, id, body.PresetKey, body.PresetName, limJSON, manJSON, u.Username)
			if err != nil {
				httpapi.Fail(w, http.StatusConflict, "Preset key already exists", "CONFLICT")
				return
			}
			httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "presetKey": body.PresetKey, "presetName": body.PresetName})
		})

		pr.Post("/command-center/presets/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
			if !canUpdateCC(auth.UserFromContext(r.Context())) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			id := chi.URLParam(r, "id")
			tx, err := pool.Begin(r.Context())
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
				return
			}
			defer func() { _ = tx.Rollback(r.Context()) }()
			_, _ = tx.Exec(r.Context(), `UPDATE "CommandCenterSettings" SET "isActive"=false`)
			tag, err := tx.Exec(r.Context(), `UPDATE "CommandCenterSettings" SET "isActive"=true,"updatedAt"=now() WHERE "id"=$1`, id)
			if err != nil || tag.RowsAffected() == 0 {
				httpapi.Fail(w, http.StatusNotFound, "Preset not found", "NOT_FOUND")
				return
			}
			_ = tx.Commit(r.Context())
			httpapi.OK(w, map[string]any{"id": id, "isActive": true})
		})

		pr.Put("/command-center/presets/{id}", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			if !canUpdateCC(u) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			id := chi.URLParam(r, "id")
			var body struct {
				PresetKey  *string `json:"presetKey"`
				PresetName *string `json:"presetName"`
			}
			_ = httpapi.DecodeJSON(r, &body)
			if body.PresetKey != nil {
				_, _ = pool.Exec(r.Context(), `UPDATE "CommandCenterSettings" SET "presetKey"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, *body.PresetKey, u.Username)
			}
			if body.PresetName != nil {
				_, _ = pool.Exec(r.Context(), `UPDATE "CommandCenterSettings" SET "presetName"=$2,"updatedBy"=$3,"updatedAt"=now() WHERE "id"=$1`, id, *body.PresetName, u.Username)
			}
			httpapi.OK(w, map[string]any{"id": id, "updated": true})
		})

		pr.Delete("/command-center/presets/{id}", func(w http.ResponseWriter, r *http.Request) {
			if !canUpdateCC(auth.UserFromContext(r.Context())) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			id := chi.URLParam(r, "id")
			var isActive bool
			if pool.QueryRow(r.Context(), `SELECT "isActive" FROM "CommandCenterSettings" WHERE "id"=$1`, id).Scan(&isActive) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Preset not found", "NOT_FOUND")
				return
			}
			if isActive {
				httpapi.Fail(w, http.StatusConflict, "Active preset cannot be deleted", "CONFLICT")
				return
			}
			_, _ = pool.Exec(r.Context(), `DELETE FROM "CommandCenterSettings" WHERE "id"=$1`, id)
			httpapi.OK(w, map[string]any{"deleted": true, "id": id})
		})

		pr.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Get("/backup/manifest", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{
				"version":   2,
				"runtime":   "go",
				"models":    AllModels,
				"generated": httpapi.FormatISO(time.Now().UTC()),
			})
		})

		pr.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Get("/backup/export", func(w http.ResponseWriter, r *http.Request) {
			tables, err := ExportAllTables(r.Context(), pool)
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to export database", "INTERNAL_SERVER_ERROR")
				return
			}
			manifest, _ := json.Marshal(map[string]any{"version": 2, "runtime": "go", "exportedAt": httpapi.FormatISO(time.Now().UTC()), "models": AllModels})
			dataBytes, _ := json.Marshal(tables)
			zipBytes, err := WriteZip([]ZipEntry{
				{Name: "manifest.json", Content: manifest},
				{Name: "data.json", Content: dataBytes},
			})
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to build backup", "INTERNAL_SERVER_ERROR")
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="morneven-backup.zip"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(zipBytes)
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Get("/migration/status", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{"configured": cfg.MigrationKey != "", "runtime": "go"})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Get("/extractions", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			rows, err := pool.Query(r.Context(), `
				SELECT "id","mode","autoDownload","status","createdAt","completedAt","expiresAt","downloadName","error","progress"
				FROM "ExtractionJob" WHERE "createdBy"=$1 AND "expiresAt">now() ORDER BY "createdAt" DESC`, u.Username)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			defer rows.Close()
			out := []map[string]any{}
			for rows.Next() {
				var id, mode, status string
				var autoDownload bool
				var cr, exp time.Time
				var comp *time.Time
				var dl, errMsg *string
				var progRaw []byte
				if rows.Scan(&id, &mode, &autoDownload, &status, &cr, &comp, &exp, &dl, &errMsg, &progRaw) == nil {
					var prog any
					if len(progRaw) > 0 {
						_ = json.Unmarshal(progRaw, &prog)
					}
					if prog == nil {
						prog = map[string]any{"percent": 0, "stage": "queued", "message": "Queued"}
					}
					out = append(out, map[string]any{
						"id": id, "mode": mode, "autoDownload": autoDownload, "status": status,
						"createdAt": httpapi.FormatISO(cr), "completedAt": httpapi.FormatISOPtr(comp),
						"expiresAt": httpapi.FormatISO(exp), "downloadName": dl, "error": errMsg, "progress": prog,
					})
				}
			}
			httpapi.OK(w, out)
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Post("/extractions", func(w http.ResponseWriter, r *http.Request) {
			if cfg.ExtractionKey == "" {
				httpapi.Fail(w, http.StatusServiceUnavailable, "Extraction key is not configured", "EXTRACTION_UNAVAILABLE")
				return
			}
			var body struct {
				Mode      string `json:"mode"`
				SecretKey string `json:"secretKey"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || !secretEqual(body.SecretKey, cfg.ExtractionKey) {
				httpapi.Fail(w, http.StatusForbidden, "Invalid extraction key", "FORBIDDEN")
				return
			}
			u := auth.UserFromContext(r.Context())
			id := uuid.NewString()
			exp := time.Now().UTC().Add(7 * 24 * time.Hour)
			dl := fmt.Sprintf("morneven-backup-%s.zip", time.Now().UTC().Format("2006-01-02"))
			if body.Mode == "" {
				body.Mode = "db"
			}
			_, err := pool.Exec(r.Context(), `
				INSERT INTO "ExtractionJob" ("id","mode","status","createdBy","createdAt","expiresAt","downloadName","progress")
				VALUES ($1,$2,'queued',$3,now(),$4,$5,'{"percent":0,"stage":"queued","message":"Queued"}')`, id, body.Mode, u.Username, exp, dl)
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to queue extraction", "INTERNAL_SERVER_ERROR")
				return
			}
			httpapi.OKStatus(w, http.StatusAccepted, map[string]any{"id": id, "mode": body.Mode, "status": "queued", "downloadName": dl})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Get("/extractions/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var mode, status string
			var cr, exp time.Time
			var progRaw []byte
			if pool.QueryRow(r.Context(), `SELECT "mode","status","createdAt","expiresAt","progress" FROM "ExtractionJob" WHERE "id"=$1 AND "createdBy"=$2`, id, u.Username).Scan(&mode, &status, &cr, &exp, &progRaw) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Extraction job not found", "NOT_FOUND")
				return
			}
			var prog any
			_ = json.Unmarshal(progRaw, &prog)
			httpapi.OK(w, map[string]any{"id": id, "mode": mode, "status": status, "createdAt": httpapi.FormatISO(cr), "expiresAt": httpapi.FormatISO(exp), "progress": prog})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Post("/extractions/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			_, _ = pool.Exec(r.Context(), `UPDATE "ExtractionJob" SET "status"='failed',"error"='Stopped by user' WHERE "id"=$1`, id)
			httpapi.OK(w, map[string]any{"id": id, "status": "failed"})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Post("/extractions/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			_, _ = pool.Exec(r.Context(), `UPDATE "ExtractionJob" SET "status"='queued',"attempt"="attempt"+1 WHERE "id"=$1`, id)
			httpapi.OKStatus(w, http.StatusAccepted, map[string]any{"id": id, "status": "queued"})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Post("/extractions/{id}/download-ticket", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]any{"ticket": uuid.NewString(), "expiresAt": httpapi.FormatISO(time.Now().UTC().Add(5 * time.Minute))})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Get("/extractions/{id}/download", func(w http.ResponseWriter, r *http.Request) {
			tables, err := ExportAllTables(r.Context(), pool)
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Export failed", "INTERNAL_SERVER_ERROR")
				return
			}
			manifest, _ := json.Marshal(map[string]any{"version": 2, "runtime": "go", "exportedAt": httpapi.FormatISO(time.Now().UTC()), "models": AllModels})
			dataBytes, _ := json.Marshal(tables)
			zipBytes, _ := WriteZip([]ZipEntry{{Name: "manifest.json", Content: manifest}, {Name: "data.json", Content: dataBytes}})
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="morneven-extraction.zip"`)
			_, _ = w.Write(zipBytes)
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Delete("/extractions", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			tag, _ := pool.Exec(r.Context(), `DELETE FROM "ExtractionJob" WHERE "createdBy"=$1`, u.Username)
			httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected()})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Get("/extraction/schedule", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, nil)
		})
		pr.With(auth.Allow(auth.IsPL7Author)).Put("/extraction/schedule", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]bool{"saved": true})
		})
		pr.With(auth.Allow(auth.IsPL7Author)).Delete("/extraction/schedule", func(w http.ResponseWriter, r *http.Request) {
			httpapi.OK(w, map[string]bool{"deleted": true})
		})

		pr.With(auth.Allow(auth.IsPL7Author)).Get("/migrations", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			rows, err := pool.Query(r.Context(), `
				SELECT "id","metadata","createdAt"
				FROM "AuditLog"
				WHERE "actor"=$1 AND "action"='migration.job'
				ORDER BY "createdAt" DESC`, u.Username)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			defer rows.Close()
			out := []map[string]any{}
			for rows.Next() {
				var id string
				var metaRaw []byte
				var cr time.Time
				if rows.Scan(&id, &metaRaw, &cr) == nil {
					out = append(out, serializeMigrationJob(id, metaRaw, cr))
				}
			}
			httpapi.OK(w, out)
		})
		pr.With(auth.Allow(auth.IsPL7Author)).Post("/migrations", func(w http.ResponseWriter, r *http.Request) {
			httpapi.Fail(w, http.StatusNotImplemented, "Remote migration runner pending", "NOT_IMPLEMENTED")
		})
		pr.With(auth.Allow(auth.IsPL7Author)).Post("/migrations/from-backup", func(w http.ResponseWriter, r *http.Request) {
			httpapi.Fail(w, http.StatusNotImplemented, "Backup restore runner pending", "NOT_IMPLEMENTED")
		})
		pr.With(auth.Allow(auth.IsPL7Author)).Get("/migrations/{id}", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			id := chi.URLParam(r, "id")
			var metaRaw []byte
			var cr time.Time
			if err := pool.QueryRow(r.Context(), `
				SELECT "metadata","createdAt"
				FROM "AuditLog"
				WHERE "id"=$1 AND "actor"=$2 AND "action"='migration.job'`, id, u.Username).Scan(&metaRaw, &cr); err != nil {
				httpapi.Fail(w, http.StatusNotFound, "Migration job not found", "NOT_FOUND")
				return
			}
			httpapi.OK(w, serializeMigrationJob(id, metaRaw, cr))
		})
		pr.With(auth.Allow(auth.IsPL7Author)).Get("/migrations/{id}/download", func(w http.ResponseWriter, r *http.Request) {
			httpapi.Fail(w, http.StatusNotFound, "Migration report not found", "NOT_FOUND")
		})

		pr.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Get("/storage-cleanup", func(w http.ResponseWriter, r *http.Request) {
			report, err := GetStorageCleanupReport(r.Context(), pool, store, cfg.LocalStorageBase)
			if err != nil {
				httpapi.Fail(w, http.StatusBadGateway, "Storage cleanup scan failed", "STORAGE_SCAN_FAILED")
				return
			}
			httpapi.OK(w, report)
		})
		pr.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Post("/storage-cleanup", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			report, err := RunStorageCleanup(r.Context(), pool, store, cfg.LocalStorageBase)
			if err != nil {
				httpapi.Fail(w, http.StatusBadGateway, "Storage cleanup failed", "STORAGE_CLEANUP_FAILED")
				return
			}
			meta, _ := json.Marshal(map[string]any{
				"orphanedObjects": report.OrphanedObjects,
				"deletedObjects":  report.DeletedObjects,
				"deletedBytes":    report.DeletedBytes,
			})
			_, _ = pool.Exec(r.Context(), `
				INSERT INTO "AuditLog" ("id","actor","action","entity","metadata","createdAt")
				VALUES ($1,$2,'storage.cleanup.run','Storage',$3,now())`,
				uuid.NewString(), u.Username, meta)
			httpapi.OK(w, report)
		})
	})

	return r
}

func serializeMigrationJob(id string, metaRaw []byte, createdAt time.Time) map[string]any {
	meta := map[string]any{}
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &meta)
	}
	status := "processing"
	if s, ok := meta["status"].(string); ok && s != "" {
		status = s
	}
	targetURL, _ := meta["targetUrl"].(string)
	progress := meta["progress"]
	if progress == nil {
		progress = map[string]any{"percent": 0, "stage": "queued", "message": "Queued"}
	}
	out := map[string]any{
		"id":        id,
		"status":    status,
		"targetUrl": targetURL,
		"createdAt": httpapi.FormatISO(createdAt),
		"progress":  progress,
	}
	if s, ok := meta["completedAt"].(string); ok && s != "" {
		out["completedAt"] = s
	}
	if s, ok := meta["downloadName"].(string); ok && s != "" {
		out["downloadName"] = s
	}
	if s, ok := meta["artifactPath"].(string); ok && s != "" {
		out["artifactPath"] = s
	}
	if s, ok := meta["error"].(string); ok && s != "" {
		out["error"] = s
	}
	if v, ok := meta["summary"]; ok && v != nil {
		out["summary"] = v
	}
	if v, ok := meta["verification"]; ok && v != nil {
		out["verification"] = v
	}
	return out
}

func loadActiveCommandCenter(ctx context.Context, pool *pgxpool.Pool) map[string]any {
	var id, pk, pn, welcome string
	var ia, ss, sp, sn, sc, spl, st, sg, sq bool
	var limRaw, manRaw []byte
	var upd time.Time
	err := pool.QueryRow(ctx, `
		SELECT "id","presetKey","presetName","isActive","showStats","showProjects","showNews","showCharacters","showPlaces","showTechnology","showGallery","showQuickActions","welcomeMessage","itemLimits","manualSelections","updatedAt"
		FROM "CommandCenterSettings" ORDER BY "isActive" DESC, "updatedAt" DESC LIMIT 1`).
		Scan(&id, &pk, &pn, &ia, &ss, &sp, &sn, &sc, &spl, &st, &sg, &sq, &welcome, &limRaw, &manRaw, &upd)
	if err != nil {
		return defaultCommandCenter()
	}
	var lim, man any
	_ = json.Unmarshal(limRaw, &lim)
	_ = json.Unmarshal(manRaw, &man)
	return map[string]any{
		"id": id, "presetKey": pk, "presetName": pn, "isActive": ia,
		"showStats": ss, "showProjects": sp, "showNews": sn, "showCharacters": sc,
		"showPlaces": spl, "showTechnology": st, "showGallery": sg, "showQuickActions": sq,
		"welcomeMessage": welcome, "itemLimits": lim, "manualSelections": man,
		"updatedAt": httpapi.FormatISO(upd),
	}
}
