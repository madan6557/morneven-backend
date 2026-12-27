package commandcenter

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/lorecontract"
)

func DefaultSettings() map[string]any {
	return map[string]any{
		"presetKey":        "default",
		"presetName":       "System Preset",
		"isActive":         true,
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

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		u := auth.UserFromContext(ctx)
		settings := DefaultSettings()
		var sID, pKey, pName, welcome string
		var isAct, showSt, showPr, showNw, showCh, showPl, showTe, showGa, showQA bool
		var limitsRaw, manualRaw []byte
		err := pool.QueryRow(ctx, `
			SELECT "id","presetKey","presetName","isActive","showStats","showProjects","showNews","showCharacters","showPlaces","showTechnology","showGallery","showQuickActions","welcomeMessage","itemLimits","manualSelections"
			FROM "CommandCenterSettings" WHERE "isActive"=true ORDER BY "updatedAt" DESC LIMIT 1`).Scan(
			&sID, &pKey, &pName, &isAct, &showSt, &showPr, &showNw, &showCh, &showPl, &showTe, &showGa, &showQA, &welcome, &limitsRaw, &manualRaw,
		)
		if err != nil {
			// Ensure default preset exists best-effort
			_, _ = pool.Exec(ctx, `INSERT INTO "CommandCenterSettings" ("id","presetKey","presetName","isActive","createdAt","updatedAt") VALUES ($1,'default','System Preset',true,now(),now()) ON CONFLICT ("presetKey") DO NOTHING`, uuid.NewString())
		} else {
			settings["id"] = sID
			settings["presetKey"] = pKey
			settings["presetName"] = pName
			settings["isActive"] = isAct
			settings["showStats"] = showSt
			settings["showProjects"] = showPr
			settings["showNews"] = showNw
			settings["showCharacters"] = showCh
			settings["showPlaces"] = showPl
			settings["showTechnology"] = showTe
			settings["showGallery"] = showGa
			settings["showQuickActions"] = showQA
			settings["welcomeMessage"] = welcome
			var lim map[string]int
			if json.Unmarshal(limitsRaw, &lim) == nil && len(lim) > 0 {
				settings["itemLimits"] = lim
			}
			var man map[string][]string
			if json.Unmarshal(manualRaw, &man) == nil && len(man) > 0 {
				settings["manualSelections"] = man
			}
		}

		var totalProjects, activeProjects, totalLore, totalGallery int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Project"`).Scan(&totalProjects)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Project" WHERE "status"='OnProgress'`).Scan(&activeProjects)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "LoreItem"`).Scan(&totalLore)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "GalleryItem"`).Scan(&totalGallery)

		limits := settings["itemLimits"].(map[string]int)
		limitFor := func(k string, def int) int {
			if v := limits[k]; v > 0 {
				return v
			}
			return def
		}

		projects := []map[string]any{}
		if settings["showProjects"].(bool) {
			rows, err := pool.Query(ctx, `SELECT "id","title","status"::text,"thumbnail","shortDesc","fullDesc","docs","meta","archived","contributor" FROM "Project" WHERE "archived"=false ORDER BY "updatedAt" DESC LIMIT $1`, limitFor("projects", 5))
			if err == nil {
				for rows.Next() {
					var id, title, status, thumb, shortD, fullD string
					var docsRaw, metaRaw []byte
					var archived bool
					var contrib *string
					if rows.Scan(&id, &title, &status, &thumb, &shortD, &fullD, &docsRaw, &metaRaw, &archived, &contrib) == nil {
						if status == "OnProgress" {
							status = "On Progress"
						} else if status == "OnHold" {
							status = "On Hold"
						}
						var docs []any
						_ = json.Unmarshal(docsRaw, &docs)
						if docs == nil {
							docs = []any{}
						}
						var meta map[string]any
						_ = json.Unmarshal(metaRaw, &meta)
						projects = append(projects, map[string]any{
							"id": id, "title": title, "status": status, "thumbnail": thumb,
							"shortDesc": shortD, "fullDesc": lorecontract.RedactRestricted(fullD, u.Level),
							"docs": docs, "meta": meta, "archived": archived, "patches": []any{}, "features": []any{},
						})
					}
				}
				rows.Close()
			}
		}

		newsList := []map[string]any{}
		if settings["showNews"].(bool) {
			rows, err := pool.Query(ctx, `SELECT "id","text","publishDate","createdAt","hasDetail","thumbnail","body" FROM "News" ORDER BY "publishDate" DESC LIMIT $1`, limitFor("news", 6))
			if err == nil {
				for rows.Next() {
					var id, text string
					var pub, cr time.Time
					var hd bool
					var thumb, body *string
					if rows.Scan(&id, &text, &pub, &cr, &hd, &thumb, &body) == nil {
						item := map[string]any{"id": id, "text": text, "date": httpapi.FormatDate(pub), "createdAt": httpapi.FormatISO(cr), "hasDetail": hd, "attachments": []any{}}
						if thumb != nil && *thumb != "" {
							item["thumbnail"] = *thumb
						}
						if body != nil && *body != "" {
							item["body"] = *body
						}
						newsList = append(newsList, item)
					}
				}
				rows.Close()
			}
		}

		loadLore := func(enabled bool, cat string, take int) []map[string]any {
			out := []map[string]any{}
			if !enabled {
				return out
			}
			rows, err := pool.Query(ctx, `SELECT "id","name","type","thumbnail","shortDesc","fullDesc","metadata" FROM "LoreItem" WHERE "category"=$1::"EntityType" ORDER BY "name" ASC LIMIT $2`, cat, take)
			if err != nil {
				return out
			}
			defer rows.Close()
			for rows.Next() {
				var id, name, shortD, fullD string
				var typ, thumb *string
				var metaRaw []byte
				if rows.Scan(&id, &name, &typ, &thumb, &shortD, &fullD, &metaRaw) == nil {
					var meta map[string]any
					_ = json.Unmarshal(metaRaw, &meta)
					if meta == nil {
						meta = map[string]any{}
					}
					meta["id"] = id
					meta["name"] = name
					meta["shortDesc"] = shortD
					meta["fullDesc"] = lorecontract.RedactRestricted(fullD, u.Level)
					meta["docs"] = []any{}
					if typ != nil {
						meta["type"] = *typ
					}
					if thumb != nil {
						meta["thumbnail"] = *thumb
					} else {
						meta["thumbnail"] = ""
					}
					out = append(out, meta)
				}
			}
			return out
		}

		galleryList := []map[string]any{}
		if settings["showGallery"].(bool) {
			rows, err := pool.Query(ctx, `SELECT g."id",g."type"::text,g."title",g."thumbnail",g."mediaUrl",g."videoUrl",g."caption",g."uploadDate",u."username" FROM "GalleryItem" g JOIN "User" u ON u."id"=g."uploadedBy" ORDER BY g."uploadDate" DESC LIMIT $1`, limitFor("gallery", 4))
			if err == nil {
				for rows.Next() {
					var id, typ, title, thumb, caption, uploader string
					var mediaURL, videoURL *string
					var upDate time.Time
					if rows.Scan(&id, &typ, &title, &thumb, &mediaURL, &videoURL, &caption, &upDate, &uploader) == nil {
						item := map[string]any{
							"id": id, "type": typ, "title": title, "thumbnail": thumb, "caption": caption,
							"tags": []string{}, "date": httpapi.FormatDate(upDate), "uploadedBy": uploader, "comments": []any{},
						}
						if mediaURL != nil {
							item["mediaUrl"] = *mediaURL
						}
						if videoURL != nil {
							item["videoUrl"] = *videoURL
						}
						galleryList = append(galleryList, item)
					}
				}
				rows.Close()
			}
		}

		httpapi.OK(w, map[string]any{
			"settings": settings,
			"stats": map[string]int{
				"totalProjects": totalProjects, "activeProjects": activeProjects, "totalLore": totalLore, "totalGallery": totalGallery,
			},
			"sections": map[string]any{
				"projects":   projects,
				"news":       newsList,
				"characters": loadLore(settings["showCharacters"].(bool), "character", limitFor("characters", 3)),
				"places":     loadLore(settings["showPlaces"].(bool), "place", limitFor("places", 3)),
				"technology": loadLore(settings["showTechnology"].(bool), "technology", limitFor("technology", 3)),
				"gallery":    galleryList,
			},
		})
	})
	return r
}
