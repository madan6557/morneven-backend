package settings

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
)

// AllModels mirrors all 64 models in prisma/schema.prisma for backup manifest validation.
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

func Router(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/command-center/presets", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `
			SELECT "id","presetKey","presetName","isActive","showStats","showProjects","showNews","showCharacters","showPlaces","showTechnology","showGallery","showQuickActions","welcomeMessage","itemLimits","manualSelections","updatedAt"
			FROM "CommandCenterSettings" ORDER BY "isActive" DESC, "updatedAt" DESC`)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, pk, pn, welcome string
			var ia, ss, sp, sn, sc, spl, st, sg, sq bool
			var limRaw, manRaw []byte
			var upd time.Time
			if rows.Scan(&id, &pk, &pn, &ia, &ss, &sp, &sn, &sc, &spl, &st, &sg, &sq, &welcome, &limRaw, &manRaw, &upd) == nil {
				var lim, man any
				_ = json.Unmarshal(limRaw, &lim)
				_ = json.Unmarshal(manRaw, &man)
				out = append(out, map[string]any{
					"id": id, "presetKey": pk, "presetName": pn, "isActive": ia,
					"showStats": ss, "showProjects": sp, "showNews": sn, "showCharacters": sc,
					"showPlaces": spl, "showTechnology": st, "showGallery": sg, "showQuickActions": sq,
					"welcomeMessage": welcome, "itemLimits": lim, "manualSelections": man,
					"updatedAt": httpapi.FormatISO(upd),
				})
			}
		}
		httpapi.OK(w, out)
	})

	r.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Post("/command-center/presets", func(w http.ResponseWriter, r *http.Request) {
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
		u := auth.UserFromContext(r.Context())
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "CommandCenterSettings" ("id","presetKey","presetName","isActive","itemLimits","manualSelections","updatedBy","createdAt","updatedAt")
			VALUES ($1,$2,$3,false,$4,$5,$6,now(),now())`, id, body.PresetKey, body.PresetName, limJSON, manJSON, u.Username)
		if err != nil {
			httpapi.Fail(w, http.StatusConflict, "Preset key already exists", "CONFLICT")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "presetKey": body.PresetKey, "presetName": body.PresetName})
	})

	r.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Post("/command-center/presets/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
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

	r.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Get("/backup/manifest", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{
			"version":   2,
			"runtime":   "go",
			"models":    AllModels,
			"generated": httpapi.FormatISO(time.Now()),
		})
	})

	r.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Get("/backup/export", func(w http.ResponseWriter, r *http.Request) {
		manifest, _ := json.Marshal(map[string]any{"version": 2, "runtime": "go", "exportedAt": httpapi.FormatISO(time.Now()), "models": AllModels})
		zipBytes, err := WriteZip([]ZipEntry{{Name: "manifest.json", Content: manifest}})
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to build backup", "INTERNAL_SERVER_ERROR")
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="morneven-backup.zip"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(zipBytes)
	})

	r.With(auth.Allow(auth.IsPL7Author)).Get("/migration/status", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{
			"configured": cfg.MigrationKey != "",
			"runtime":    "go",
		})
	})

	return r
}
