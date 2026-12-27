package canonsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/lorecontract"
)

type Result struct {
	AuthorUsername      string `json:"authorUsername"`
	Projects            int    `json:"projects"`
	Lore                int    `json:"lore"`
	News                int    `json:"news"`
	Gallery             int    `json:"gallery"`
	Markers             int    `json:"markers"`
	AuthorshipVerified  int    `json:"authorshipVerified"`
	SyncChangesAppended int    `json:"syncChangesAppended"`
}

func loadSeed(dir, name string, dst any) error {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func Sync(ctx context.Context, pool *pgxpool.Pool, seedDir, actor string) (*Result, error) {
	if seedDir == "" {
		seedDir = filepath.Join("src", "seeds")
	}
	res := &Result{AuthorUsername: actor}
	var authorID string
	_ = pool.QueryRow(ctx, `SELECT "id" FROM "User" WHERE lower("username")=lower($1) LIMIT 1`, actor).Scan(&authorID)
	if authorID == "" {
		_ = pool.QueryRow(ctx, `SELECT "id","username" FROM "User" WHERE "role"='author' ORDER BY "createdAt" ASC LIMIT 1`).Scan(&authorID, &res.AuthorUsername)
	}

	var projects []map[string]any
	if loadSeed(seedDir, "projects.json", &projects) == nil {
		for _, p := range projects {
			id, _ := p["id"].(string)
			title, _ := p["title"].(string)
			if id == "" || title == "" {
				continue
			}
			status := "OnProgress"
			switch p["status"] {
			case "Planning":
				status = "Planning"
			case "On Hold", "OnHold":
				status = "OnHold"
			case "Completed":
				status = "Completed"
			case "Canceled":
				status = "Canceled"
			}
			thumb, _ := p["thumbnail"].(string)
			shortD, _ := p["shortDesc"].(string)
			fullD, _ := p["fullDesc"].(string)
			docsJSON, _ := json.Marshal(lorecontract.AsSlice(p["docs"]))
			metaJSON, _ := json.Marshal(lorecontract.NormalizeProjectMeta(p["meta"], p["features"], p["headerImage"], nil))
			var cr any
			if authorID != "" {
				cr = authorID
			}
			_, err := pool.Exec(ctx, `
				INSERT INTO "Project" ("id","creatorId","title","status","thumbnail","shortDesc","fullDesc","docs","archived","meta","createdAt","updatedAt")
				VALUES ($1,$2,$3,$4::"ProjectStatus",$5,$6,$7,$8,false,$9,now(),now())
				ON CONFLICT ("id") DO UPDATE SET "title"=EXCLUDED."title","status"=EXCLUDED."status","thumbnail"=EXCLUDED."thumbnail","shortDesc"=EXCLUDED."shortDesc","fullDesc"=EXCLUDED."fullDesc","docs"=EXCLUDED."docs","meta"=EXCLUDED."meta","updatedAt"=now()`,
				id, cr, title, status, thumb, shortD, fullD, docsJSON, metaJSON)
			if err == nil {
				res.Projects++
			}
		}
	}

	cats := map[string]string{
		"characters.json": "character",
		"places.json":     "place",
		"technology.json": "technology",
		"creatures.json":  "creature",
		"events.json":     "event",
		"other.json":      "other",
	}
	for file, cat := range cats {
		var rows []map[string]any
		if loadSeed(seedDir, file, &rows) != nil {
			continue
		}
		for _, row := range rows {
			id, _ := row["id"].(string)
			name, _ := row["name"].(string)
			if name == "" {
				name, _ = row["title"].(string)
			}
			if id == "" || name == "" {
				continue
			}
			typ, _ := row["type"].(string)
			if typ == "" {
				typ, _ = row["category"].(string)
			}
			if typ == "" {
				typ, _ = row["classification"].(string)
			}
			thumb, _ := row["thumbnail"].(string)
			shortD, _ := row["shortDesc"].(string)
			fullD, _ := row["fullDesc"].(string)
			metaJSON, _ := json.Marshal(lorecontract.NormalizeLoreMetadata(cat, row, nil))
			var cr any
			if authorID != "" {
				cr = authorID
			}
			_, err := pool.Exec(ctx, `
				INSERT INTO "LoreItem" ("id","category","creatorId","name","type","thumbnail","shortDesc","fullDesc","metadata","createdAt","updatedAt")
				VALUES ($1,$2::"EntityType",$3,$4,$5,$6,$7,$8,$9,now(),now())
				ON CONFLICT ("id") DO UPDATE SET "name"=EXCLUDED."name","type"=EXCLUDED."type","thumbnail"=EXCLUDED."thumbnail","shortDesc"=EXCLUDED."shortDesc","fullDesc"=EXCLUDED."fullDesc","metadata"=EXCLUDED."metadata","updatedAt"=now()`,
				id, cat, cr, name, typ, thumb, shortD, fullD, metaJSON)
			if err == nil {
				res.Lore++
			}
		}
	}

	var newsRows []map[string]any
	if authorID != "" && loadSeed(seedDir, "news.json", &newsRows) == nil {
		for _, n := range newsRows {
			id, _ := n["id"].(string)
			text, _ := n["text"].(string)
			if id == "" || text == "" {
				continue
			}
			pub := time.Now().UTC()
			if ds, ok := n["date"].(string); ok {
				if t, err := time.Parse("2006-01-02", ds); err == nil {
					pub = t
				}
			}
			hd, _ := n["hasDetail"].(bool)
			th := n["thumbnail"]
			body := n["body"]
			_, err := pool.Exec(ctx, `
				INSERT INTO "News" ("id","authorId","text","publishDate","createdAt","hasDetail","thumbnail","body")
				VALUES ($1,$2,$3,$4,now(),$5,$6,$7) ON CONFLICT ("id") DO NOTHING`, id, authorID, text, pub, hd, th, body)
			if err == nil {
				res.News++
			}
		}
	}

	var mapSeed struct {
		Markers []struct {
			ID          string  `json:"id"`
			Name        string  `json:"name"`
			Status      string  `json:"status"`
			X           float64 `json:"x"`
			Y           float64 `json:"y"`
			Description string  `json:"description"`
			LoreLink    *string `json:"loreLink"`
		} `json:"markers"`
	}
	if loadSeed(seedDir, "map.json", &mapSeed) == nil {
		for _, m := range mapSeed.Markers {
			id := strings.TrimSpace(m.ID)
			if id == "" {
				id = uuid.NewString()
			}
			st := strings.ToLower(strings.TrimSpace(m.Status))
			if st == "" {
				st = "safe"
			}
			_, err := pool.Exec(ctx, `
				INSERT INTO "MapMarker" ("id","name","status","x","y","description","loreLink")
				VALUES ($1,$2,$3::"MapStatus",$4,$5,$6,$7)
				ON CONFLICT ("id") DO UPDATE SET "name"=EXCLUDED."name","status"=EXCLUDED."status","x"=EXCLUDED."x","y"=EXCLUDED."y","description"=EXCLUDED."description","loreLink"=EXCLUDED."loreLink"`,
				id, m.Name, st, m.X, m.Y, m.Description, m.LoreLink)
			if err == nil {
				res.Markers++
			}
		}
	}

	return res, nil
}
