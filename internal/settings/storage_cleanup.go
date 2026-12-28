package settings

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/storage"
)

type FolderSummary struct {
	Folder            string `json:"folder"`
	TotalObjects      int    `json:"totalObjects"`
	ReferencedObjects int    `json:"referencedObjects"`
	OrphanedObjects   int    `json:"orphanedObjects"`
	OrphanedBytes     int64  `json:"orphanedBytes"`
}

type OrphanSample struct {
	ObjectPath   string `json:"objectPath"`
	Size         int64  `json:"size,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
}

type AutomaticCleanupInfo struct {
	Enabled bool     `json:"enabled"`
	Scopes  []string `json:"scopes"`
}

type StorageCleanupReport struct {
	ScannedAt         string               `json:"scannedAt"`
	TotalObjects      int                  `json:"totalObjects"`
	TotalBytes        int64                `json:"totalBytes"`
	ReferencedObjects int                  `json:"referencedObjects"`
	ReferencedBytes   int64                `json:"referencedBytes"`
	OrphanedObjects   int                  `json:"orphanedObjects"`
	OrphanedBytes     int64                `json:"orphanedBytes"`
	DeletedObjects    int                  `json:"deletedObjects"`
	DeletedBytes      int64                `json:"deletedBytes"`
	Folders           []FolderSummary      `json:"folders"`
	SampleOrphans     []OrphanSample       `json:"sampleOrphans"`
	AutomaticCleanup  AutomaticCleanupInfo `json:"automaticCleanup"`
}

var (
	storageAPIURLRe = regexp.MustCompile(`(?i)https?://(?:[^/]+\.)?storageapi\.dev/[^/]+/(.+)`)
	s3URLRe         = regexp.MustCompile(`(?i)https?://[^/]+\.s3\.(?:amazonaws\.com|[^/]+)/(.+)`)
	s3ProtocolRe    = regexp.MustCompile(`(?i)s3://[^/]+/(.+)`)
	appRouteRe      = regexp.MustCompile(`(?i)^(?:lore/(?:characters/char-|creatures/creature-|places/place-|technology/tech-|events/(?:evt-|event-)|other/other-)|projects/proj-|gallery/gal-|news/news-|maps?|chat)(?:[a-z0-9_-]+)?$`)
	cleanupScopes   = []string{"projects", "lore", "news", "gallery", "map", "chat", "bot-manager", "extraction-history"}
)

const (
	botWorkspacePrefix = "bot-manager/workspace/"
	botBackupPrefix    = "bot-manager/backups/"
	backupPrefix       = "backups/"
)

func isBackupArtifactObjectPath(objectPath string) bool {
	norm := strings.ToLower(storage.NormalizeObjectPath(objectPath))
	return strings.HasPrefix(norm, botBackupPrefix) || strings.HasPrefix(norm, backupPrefix)
}

// ExtractStorageObjectPath extracts a normalized, readable object storage path from a DB field value.
func ExtractStorageObjectPath(raw any, localStorageBase string) string {
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	value := strings.TrimSpace(s)
	if value == "" || strings.HasPrefix(value, "data:") {
		return ""
	}
	base := strings.TrimRight(localStorageBase, "/")
	if base == "" {
		base = "/storage"
	}

	if strings.HasPrefix(value, "/api/files/object") || strings.HasPrefix(value, "/v1/files/object") {
		parts := strings.SplitN(value, "?", 2)
		if len(parts) < 2 {
			return ""
		}
		q, err := url.ParseQuery(parts[1])
		if err != nil {
			return ""
		}
		p := storage.NormalizeObjectPath(q.Get("path"))
		if storage.IsReadableObjectPath(p) {
			return p
		}
		return ""
	}

	if strings.HasPrefix(value, base) {
		trimmed := storage.NormalizeObjectPath(strings.TrimPrefix(value, base))
		if storage.IsReadableObjectPath(trimmed) {
			return trimmed
		}
		return ""
	}

	if strings.HasPrefix(strings.ToLower(value), "http://") || strings.HasPrefix(strings.ToLower(value), "https://") {
		if u, err := url.Parse(value); err == nil {
			if strings.HasPrefix(u.Path, base+"/") {
				lp := storage.NormalizeObjectPath(strings.TrimPrefix(u.Path, base))
				if storage.IsReadableObjectPath(lp) {
					return lp
				}
				return ""
			}
			if strings.HasSuffix(u.Path, "/api/files/object") || strings.HasSuffix(u.Path, "/v1/files/object") {
				p := storage.NormalizeObjectPath(u.Query().Get("path"))
				if storage.IsReadableObjectPath(p) {
					return p
				}
				return ""
			}
		}
	}

	for _, re := range []*regexp.Regexp{storageAPIURLRe, s3URLRe, s3ProtocolRe} {
		if m := re.FindStringSubmatch(value); len(m) > 1 {
			p := storage.NormalizeObjectPath(m[1])
			if storage.IsReadableObjectPath(p) {
				return p
			}
			return ""
		}
	}

	norm := storage.NormalizeObjectPath(value)
	if appRouteRe.MatchString(norm) {
		return ""
	}
	if storage.IsReadableObjectPath(norm) {
		return norm
	}
	return ""
}

func addObjectPath(set map[string]bool, raw any, localBase string) {
	if p := ExtractStorageObjectPath(raw, localBase); p != "" {
		set[p] = true
	}
}

func addWorkspaceAssets(set map[string]bool, raw any, localBase string) {
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			addWorkspaceAssets(set, item, localBase)
		}
	case map[string]any:
		for k, child := range v {
			if k == "url" {
				addObjectPath(set, child, localBase)
			} else {
				addWorkspaceAssets(set, child, localBase)
			}
		}
	}
}

func collectReferencedStoragePaths(ctx context.Context, pool *pgxpool.Pool, entries []storage.ObjectEntry, localBase string) map[string]bool {
	paths := make(map[string]bool)

	// Projects
	if rows, err := pool.Query(ctx, `SELECT "thumbnail", "docs", "meta" FROM "Project"`); err == nil {
		for rows.Next() {
			var thumb *string
			var docsRaw, metaRaw []byte
			if rows.Scan(&thumb, &docsRaw, &metaRaw) == nil {
				if thumb != nil {
					addObjectPath(paths, *thumb, localBase)
				}
				var docs []map[string]any
				if json.Unmarshal(docsRaw, &docs) == nil {
					for _, doc := range docs {
						addObjectPath(paths, doc["url"], localBase)
						addObjectPath(paths, doc["thumbnail"], localBase)
					}
				}
				var meta map[string]any
				if json.Unmarshal(metaRaw, &meta) == nil {
					addObjectPath(paths, meta["headerImage"], localBase)
					if feats, ok := meta["features"].([]any); ok {
						for _, f := range feats {
							if fm, ok := f.(map[string]any); ok {
								addObjectPath(paths, fm["icon"], localBase)
							}
						}
					}
				}
			}
		}
		rows.Close()
	}

	// LoreItem
	if rows, err := pool.Query(ctx, `SELECT "thumbnail", "metadata" FROM "LoreItem"`); err == nil {
		for rows.Next() {
			var thumb *string
			var metaRaw []byte
			if rows.Scan(&thumb, &metaRaw) == nil {
				if thumb != nil {
					addObjectPath(paths, *thumb, localBase)
				}
				var meta map[string]any
				if json.Unmarshal(metaRaw, &meta) == nil {
					addObjectPath(paths, meta["headerImage"], localBase)
					addObjectPath(paths, meta["profileImage"], localBase)
					for _, key := range []string{"skills", "features"} {
						if list, ok := meta[key].([]any); ok {
							for _, item := range list {
								if m, ok := item.(map[string]any); ok {
									addObjectPath(paths, m["icon"], localBase)
								}
							}
						}
					}
				}
			}
		}
		rows.Close()
	}

	// EntityDoc
	if rows, err := pool.Query(ctx, `SELECT "url", "thumbnail" FROM "EntityDoc"`); err == nil {
		for rows.Next() {
			var u string
			var thumb *string
			if rows.Scan(&u, &thumb) == nil {
				addObjectPath(paths, u, localBase)
				if thumb != nil {
					addObjectPath(paths, *thumb, localBase)
				}
			}
		}
		rows.Close()
	}

	// News & NewsAttachment
	if rows, err := pool.Query(ctx, `SELECT "thumbnail" FROM "News"`); err == nil {
		for rows.Next() {
			var thumb *string
			if rows.Scan(&thumb) == nil && thumb != nil {
				addObjectPath(paths, *thumb, localBase)
			}
		}
		rows.Close()
	}
	if rows, err := pool.Query(ctx, `SELECT "url" FROM "NewsAttachment"`); err == nil {
		for rows.Next() {
			var u string
			if rows.Scan(&u) == nil {
				addObjectPath(paths, u, localBase)
			}
		}
		rows.Close()
	}

	// GalleryItem
	if rows, err := pool.Query(ctx, `SELECT "thumbnail", "mediaUrl", "videoUrl" FROM "GalleryItem"`); err == nil {
		for rows.Next() {
			var thumb, media, video *string
			if rows.Scan(&thumb, &media, &video) == nil {
				if thumb != nil {
					addObjectPath(paths, *thumb, localBase)
				}
				if media != nil {
					addObjectPath(paths, *media, localBase)
				}
				if video != nil {
					addObjectPath(paths, *video, localBase)
				}
			}
		}
		rows.Close()
	}

	// MapImage
	var mapURL *string
	if pool.QueryRow(ctx, `SELECT "imageUrl" FROM "MapImage" WHERE "id"='main'`).Scan(&mapURL) == nil && mapURL != nil {
		addObjectPath(paths, *mapURL, localBase)
	}

	// ChatMessage
	if rows, err := pool.Query(ctx, `SELECT "attachments" FROM "ChatMessage"`); err == nil {
		for rows.Next() {
			var raw []byte
			if rows.Scan(&raw) == nil && len(raw) > 0 {
				var list []map[string]any
				if json.Unmarshal(raw, &list) == nil {
					for _, att := range list {
						addObjectPath(paths, att["objectPath"], localBase)
						addObjectPath(paths, att["dataUrl"], localBase)
						addObjectPath(paths, att["thumbnailUrl"], localBase)
						addObjectPath(paths, att["url"], localBase)
					}
				}
			}
		}
		rows.Close()
	}

	// ExtractionJob (unexpired)
	if rows, err := pool.Query(ctx, `SELECT "artifactPath", "artifactUrl" FROM "ExtractionJob" WHERE "expiresAt" > now()`); err == nil {
		for rows.Next() {
			var p, u *string
			if rows.Scan(&p, &u) == nil {
				if p != nil {
					addObjectPath(paths, *p, localBase)
				}
				if u != nil {
					addObjectPath(paths, *u, localBase)
				}
			}
		}
		rows.Close()
	}

	// BotManagerIdentity
	if rows, err := pool.Query(ctx, `SELECT "profileImageObjectPath", "profileImageUrl" FROM "BotManagerIdentity"`); err == nil {
		for rows.Next() {
			var p, u *string
			if rows.Scan(&p, &u) == nil {
				if p != nil {
					addObjectPath(paths, *p, localBase)
				}
				if u != nil {
					addObjectPath(paths, *u, localBase)
				}
			}
		}
		rows.Close()
	}

	// BotManagerIdentityFile
	if rows, err := pool.Query(ctx, `SELECT "objectPath" FROM "BotManagerIdentityFile"`); err == nil {
		for rows.Next() {
			var p string
			if rows.Scan(&p) == nil {
				addObjectPath(paths, p, localBase)
			}
		}
		rows.Close()
	}

	// BotManagerBackupJob (unexpired)
	if rows, err := pool.Query(ctx, `SELECT "artifactPath", "artifactUrl" FROM "BotManagerBackupJob" WHERE "expiresAt" > now()`); err == nil {
		for rows.Next() {
			var p, u *string
			if rows.Scan(&p, &u) == nil {
				if p != nil {
					addObjectPath(paths, *p, localBase)
				}
				if u != nil {
					addObjectPath(paths, *u, localBase)
				}
			}
		}
		rows.Close()
	}

	// ContentLayout
	if rows, err := pool.Query(ctx, `SELECT "draft", "published" FROM "ContentLayout"`); err == nil {
		for rows.Next() {
			var dRaw, pRaw []byte
			if rows.Scan(&dRaw, &pRaw) == nil {
				var d, p any
				if len(dRaw) > 0 && json.Unmarshal(dRaw, &d) == nil {
					addWorkspaceAssets(paths, d, localBase)
				}
				if len(pRaw) > 0 && json.Unmarshal(pRaw, &p) == nil {
					addWorkspaceAssets(paths, p, localBase)
				}
			}
		}
		rows.Close()
	}

	// ProjectWorkspace
	if rows, err := pool.Query(ctx, `SELECT "data", "published" FROM "ProjectWorkspace"`); err == nil {
		for rows.Next() {
			var dRaw, pRaw []byte
			if rows.Scan(&dRaw, &pRaw) == nil {
				var d, p any
				if len(dRaw) > 0 && json.Unmarshal(dRaw, &d) == nil {
					addWorkspaceAssets(paths, d, localBase)
				}
				if len(pRaw) > 0 && json.Unmarshal(pRaw, &p) == nil {
					addWorkspaceAssets(paths, p, localBase)
				}
			}
		}
		rows.Close()
	}

	// ProjectWorkspaceRevision
	if rows, err := pool.Query(ctx, `SELECT "data" FROM "ProjectWorkspaceRevision"`); err == nil {
		for rows.Next() {
			var dRaw []byte
			if rows.Scan(&dRaw) == nil && len(dRaw) > 0 {
				var d any
				if json.Unmarshal(dRaw, &d) == nil {
					addWorkspaceAssets(paths, d, localBase)
				}
			}
		}
		rows.Close()
	}

	// Protect non-backup bot-manager workspace objects from cleanup.
	for _, entry := range entries {
		if strings.HasPrefix(entry.ObjectPath, botWorkspacePrefix) && !isBackupArtifactObjectPath(entry.ObjectPath) {
			paths[entry.ObjectPath] = true
		}
	}

	return paths
}

func summarizeFolders(entries []storage.ObjectEntry, referenced map[string]bool) []FolderSummary {
	byFolder := make(map[string]*FolderSummary)
	for _, entry := range entries {
		folder := strings.SplitN(entry.ObjectPath, "/", 2)[0]
		if folder == "" {
			folder = "unknown"
		}
		sum, ok := byFolder[folder]
		if !ok {
			sum = &FolderSummary{Folder: folder}
			byFolder[folder] = sum
		}
		sum.TotalObjects++
		if referenced[entry.ObjectPath] {
			sum.ReferencedObjects++
		} else {
			sum.OrphanedObjects++
			sum.OrphanedBytes += entry.Size
		}
	}
	out := make([]FolderSummary, 0, len(byFolder))
	for _, sum := range byFolder {
		out = append(out, *sum)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Folder < out[j].Folder
	})
	return out
}

func buildCleanupReport(entries []storage.ObjectEntry, referenced map[string]bool, deletedCount int, deletedBytes int64) StorageCleanupReport {
	var totalBytes, orphanedBytes int64
	orphans := []storage.ObjectEntry{}
	for _, entry := range entries {
		totalBytes += entry.Size
		if !referenced[entry.ObjectPath] {
			orphans = append(orphans, entry)
			orphanedBytes += entry.Size
		}
	}
	sampleLimit := len(orphans)
	if sampleLimit > 25 {
		sampleLimit = 25
	}
	sample := make([]OrphanSample, 0, sampleLimit)
	for _, entry := range orphans[:sampleLimit] {
		s := OrphanSample{
			ObjectPath: entry.ObjectPath,
			Size:       entry.Size,
		}
		if entry.LastModified != nil {
			s.LastModified = httpapi.FormatISO(*entry.LastModified)
		}
		sample = append(sample, s)
	}

	return StorageCleanupReport{
		ScannedAt:         httpapi.FormatISO(time.Now().UTC()),
		TotalObjects:      len(entries),
		TotalBytes:        totalBytes,
		ReferencedObjects: len(entries) - len(orphans),
		ReferencedBytes:   totalBytes - orphanedBytes,
		OrphanedObjects:   len(orphans),
		OrphanedBytes:     orphanedBytes,
		DeletedObjects:    deletedCount,
		DeletedBytes:      deletedBytes,
		Folders:           summarizeFolders(entries, referenced),
		SampleOrphans:     sample,
		AutomaticCleanup: AutomaticCleanupInfo{
			Enabled: true,
			Scopes:  append([]string(nil), cleanupScopes...),
		},
	}
}

func GetStorageCleanupReport(ctx context.Context, pool *pgxpool.Pool, store *storage.Service, localBase string) (StorageCleanupReport, error) {
	entries, err := store.ListObjects(ctx)
	if err != nil {
		return StorageCleanupReport{}, err
	}
	referenced := collectReferencedStoragePaths(ctx, pool, entries, localBase)
	return buildCleanupReport(entries, referenced, 0, 0), nil
}

func RunStorageCleanup(ctx context.Context, pool *pgxpool.Pool, store *storage.Service, localBase string) (StorageCleanupReport, error) {
	entries, err := store.ListObjects(ctx)
	if err != nil {
		return StorageCleanupReport{}, err
	}
	referenced := collectReferencedStoragePaths(ctx, pool, entries, localBase)
	deletedCount := 0
	var deletedBytes int64
	for _, entry := range entries {
		if referenced[entry.ObjectPath] {
			continue
		}
		if strings.HasPrefix(entry.ObjectPath, botWorkspacePrefix) && !isBackupArtifactObjectPath(entry.ObjectPath) {
			continue
		}
		if err := store.Delete(ctx, entry.ObjectPath); err != nil {
			return StorageCleanupReport{}, err
		}
		deletedCount++
		deletedBytes += entry.Size
	}
	return buildCleanupReport(entries, referenced, deletedCount, deletedBytes), nil
}
