package mapmod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

type PulseEvent struct {
	ID           string `json:"id"`
	Tick         int    `json:"tick"`
	Date         string `json:"date"`
	Kind         string `json:"kind"`
	Scope        string `json:"scope"`
	Target       string `json:"target"`
	CauseEventID string `json:"cause_event_id,omitempty"`
	Severity     string `json:"severity"`
	Message      string `json:"message"`
}

var (
	tier2ExactKinds = map[string]bool{
		"social_strike":    true,
		"social_looting":   true,
		"diplomacy_change": true,
		"drill":            true,
	}
	majorObservanceHints = []string{
		"Day of Light", "Day of First Cover", "Cataloguing Day",
		"Decennial Charter Review", "Returning Oars", "Institute Day", "Charter Reading",
	}
	nonIDRe      = regexp.MustCompile(`[^a-zA-Z0-9_-]`)
	siteQueryRe  = regexp.MustCompile(`(?i)[?&]site=([a-z0-9_-]+)`)
	placeLinkRe  = regexp.MustCompile(`(?i)/lore/places/(place-\d+)`)

	RegionToPlace = map[string]string{
		"iron": "place-001", "wastes": "place-002", "hollows": "place-003", "sector": "place-004",
		"lira": "place-008", "lumen": "place-009", "briar": "place-010", "nine": "place-011",
		"meratus": "place-012", "kaia": "place-013", "mara": "place-014", "quetzal": "place-015",
		"alto": "place-016", "sambas": "place-017", "isle": "place-018", "opal": "place-019",
		"reed": "place-020", "volga": "place-021", "kuro": "place-022", "bayan": "place-023",
		"weft": "place-024", "rime": "place-025", "sable": "place-026", "aurora": "place-027",
		"south": "place-028", "dune": "place-029", "rose": "place-030", "pampa": "place-031",
		"tideglass": "place-032", "nacre": "place-033", "serein": "place-034", "hush": "place-035",
		"lantern": "place-036", "rift": "place-037", "ice": "place-038",
	}
	PlaceToRegion = func() map[string]struct {
		RegionID   string
		IsFacility bool
	} {
		m := make(map[string]struct {
			RegionID   string
			IsFacility bool
		}, len(RegionToPlace)+3)
		for rid, pid := range RegionToPlace {
			m[pid] = struct {
				RegionID   string
				IsFacility bool
			}{RegionID: rid}
		}
		m["place-005"] = struct {
			RegionID   string
			IsFacility bool
		}{RegionID: "lira", IsFacility: true}
		m["place-006"] = struct {
			RegionID   string
			IsFacility bool
		}{RegionID: "lira", IsFacility: true}
		m["place-007"] = struct {
			RegionID   string
			IsFacility bool
		}{RegionID: "lira", IsFacility: true}
		return m
	}()
)

func ClassifyPulseEventTier(ev PulseEvent) int {
	if ev.Message == "" || strings.Contains(ev.Message, "[L") {
		return 1
	}
	sev := strings.ToLower(ev.Severity)
	if ev.Kind == "social_looting" || (sev == "critical" && (strings.HasPrefix(ev.Kind, "shock_") || ev.Kind == "diplomacy_change")) {
		return 3
	}
	if strings.HasPrefix(ev.Kind, "shock_") || tier2ExactKinds[ev.Kind] {
		return 2
	}
	if ev.Kind == "observance" {
		for _, hint := range majorObservanceHints {
			if strings.Contains(ev.Message, hint) {
				return 2
			}
		}
	}
	return 1
}

func DeterministicNewsID(eventID string) string {
	s := nonIDRe.ReplaceAllString(eventID, "_")
	if len(s) > 100 {
		s = s[:100]
	}
	return "pulse-news-" + s
}

func DeterministicEventID(eventID string) string {
	s := nonIDRe.ReplaceAllString(eventID, "_")
	if len(s) > 100 {
		s = s[:100]
	}
	return "pulse-evt-" + s
}

type SyncState struct {
	LastSyncAt        *string `json:"lastSyncAt"`
	LastTick          *int    `json:"lastTick"`
	LastError         *string `json:"lastError"`
	SyncedNewsCount   int     `json:"syncedNewsCount"`
	SyncedEventsCount int     `json:"syncedEventsCount"`
}

type ContextRef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Subtitle    string `json:"subtitle,omitempty"`
	Status      string `json:"status,omitempty"`
	DangerLevel *int   `json:"dangerLevel,omitempty"`
	URL         string `json:"url"`
}

type RegionDossier struct {
	Place      *ContextRef  `json:"place"`
	Facilities []ContextRef `json:"facilities"`
	Projects   []ContextRef `json:"projects"`
	Characters []ContextRef `json:"characters"`
	Creatures  []ContextRef `json:"creatures"`
	Technology []ContextRef `json:"technology"`
	Events     []ContextRef `json:"events"`
	News       []ContextRef `json:"news"`
}

func emptyDossier() *RegionDossier {
	return &RegionDossier{
		Facilities: []ContextRef{}, Projects: []ContextRef{}, Characters: []ContextRef{},
		Creatures: []ContextRef{}, Technology: []ContextRef{}, Events: []ContextRef{}, News: []ContextRef{},
	}
}

type SyncService struct {
	Cfg  *config.Config
	Pool *pgxpool.Pool

	mu        sync.Mutex
	state     SyncState
	ctxCache  map[string]any
	ctxUntil  time.Time
	syncing   bool
	stopChan  chan struct{}
}

func NewSyncService(cfg *config.Config, pool *pgxpool.Pool) *SyncService {
	return &SyncService{Cfg: cfg, Pool: pool, stopChan: make(chan struct{})}
}

func (s *SyncService) GetState() SyncState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *SyncService) InvalidateContextCache() {
	s.mu.Lock()
	s.ctxCache = nil
	s.ctxUntil = time.Time{}
	s.mu.Unlock()
}

func (s *SyncService) StartWorker() {
	if !s.Cfg.WorldPulseSync || s.Cfg.WorldPulseURL == "" || s.Cfg.WorldPulseKey == "" {
		return
	}
	go func() {
		s.SyncEvents(context.Background())
		t := time.NewTicker(60 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.stopChan:
				return
			case <-t.C:
				s.SyncEvents(context.Background())
			}
		}
	}()
}

func (s *SyncService) StopWorker() {
	select {
	case <-s.stopChan:
	default:
		close(s.stopChan)
	}
}

func (s *SyncService) SyncEvents(ctx context.Context) {
	if s.Cfg.WorldPulseURL == "" || s.Cfg.WorldPulseKey == "" || s.Pool == nil {
		return
	}
	s.mu.Lock()
	if s.syncing {
		s.mu.Unlock()
		return
	}
	s.syncing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.syncing = false
		s.mu.Unlock()
	}()

	u, err := url.Parse(s.Cfg.WorldPulseURL)
	if err != nil {
		return
	}
	u.Path = "/v1/events"
	u.RawQuery = "limit=50"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return
	}
	req.Header.Set("X-API-Key", s.Cfg.WorldPulseKey)
	resp, err := security.ProxyHTTPClient(5 * time.Second).Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		errMsg := "World Pulse events unavailable"
		s.mu.Lock()
		s.state.LastError = &errMsg
		s.mu.Unlock()
		return
	}
	defer resp.Body.Close()
	var payload struct {
		Events []PulseEvent `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return
	}
	var authorID string
	_ = s.Pool.QueryRow(ctx, `SELECT "id" FROM "User" WHERE "role"='author' ORDER BY "createdAt" ASC LIMIT 1`).Scan(&authorID)
	newsSynced, evSynced := 0, 0
	var maxTick int
	for _, ev := range payload.Events {
		if ev.Tick > maxTick {
			maxTick = ev.Tick
		}
		tier := ClassifyPulseEventTier(ev)
		if tier < 2 {
			continue
		}
		rid := ev.Target
		if _, ok := RegionToPlace[rid]; !ok {
			rid = "lira"
		}
		nid := DeterministicNewsID(ev.ID)
		if authorID != "" {
			_, err := s.Pool.Exec(ctx, `
				INSERT INTO "News" ("id","authorId","text","publishDate","createdAt","hasDetail","thumbnail","body")
				VALUES ($1,$2,$3,now(),now(),true,'/gemora/media/event-incident.svg',$4)
				ON CONFLICT ("id") DO NOTHING`, nid, authorID, ev.Message, ev.Date+" | "+ev.Message)
			if err == nil {
				_, _ = s.Pool.Exec(ctx, `
					INSERT INTO "NewsAttachment" ("id","newsId","type","url","caption")
					VALUES ($1,$2,'link',$3,$4) ON CONFLICT DO NOTHING`, uuid.NewString(), nid, "/map?site="+rid, "Open "+rid+" on Gemora Atlas")
				newsSynced++
			}
		}
		if tier >= 3 {
			if _, err := s.PromoteEvent(ctx, ev, authorID); err == nil {
				evSynced++
			}
		}
	}
	nowStr := httpapi.FormatISO(time.Now())
	s.mu.Lock()
	s.state.LastSyncAt = &nowStr
	s.state.LastError = nil
	if maxTick > 0 {
		s.state.LastTick = &maxTick
	}
	s.state.SyncedNewsCount += newsSynced
	s.state.SyncedEventsCount += evSynced
	s.ctxCache = nil
	s.ctxUntil = time.Time{}
	s.mu.Unlock()
}

func (s *SyncService) PromoteEvent(ctx context.Context, ev PulseEvent, reviewerID string) (string, error) {
	id := DeterministicEventID(ev.ID)
	rid := ev.Target
	if _, ok := RegionToPlace[rid]; !ok {
		rid = "lira"
	}
	meta, _ := json.Marshal(map[string]any{
		"era":          "64 YAR",
		"dateLabel":    ev.Date,
		"scope":        ev.Scope,
		"impactLevel":  strings.ToUpper(ev.Severity),
		"regionId":     rid,
		"regionIds":    []string{rid},
		"pulseEventId": ev.ID,
		"pulseKind":    ev.Kind,
		"pulseTick":    ev.Tick,
	})
	var creator any
	if reviewerID != "" {
		creator = reviewerID
	}
	title := ev.Message
	if len(title) > 120 {
		title = title[:120]
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO "LoreItem" ("id","category","creatorId","name","type","thumbnail","shortDesc","fullDesc","metadata","createdAt","updatedAt")
		VALUES ($1,'event',$2,$3,'Incident','/gemora/media/event-incident.svg',$4,$5,$6,now(),now())
		ON CONFLICT ("id") DO UPDATE SET "metadata"=EXCLUDED."metadata","updatedAt"=now()`,
		id, creator, title, ev.Message, ev.Date+"\n\n"+ev.Message, meta)
	s.InvalidateContextCache()
	return id, err
}

func (s *SyncService) BuildAtlasContext(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	if s.ctxCache != nil && time.Now().Before(s.ctxUntil) {
		c := s.ctxCache
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()

	regions := map[string]*RegionDossier{}
	ensure := func(rid string) *RegionDossier {
		if d, ok := regions[rid]; ok {
			return d
		}
		d := emptyDossier()
		regions[rid] = d
		return d
	}

	if rows, err := s.Pool.Query(ctx, `SELECT "id","category"::text,"name","type","metadata" FROM "LoreItem" ORDER BY "name" ASC`); err == nil {
		for rows.Next() {
			var id, cat, name string
			var typ *string
			var metaRaw []byte
			if rows.Scan(&id, &cat, &name, &typ, &metaRaw) != nil {
				continue
			}
			meta := map[string]any{}
			if len(metaRaw) > 0 {
				_ = json.Unmarshal(metaRaw, &meta)
			}
			fb, hasFB := PlaceToRegion[id]
			if cat != "place" {
				hasFB = false
			}
			primary, _ := meta["regionId"].(string)
			primary = strings.TrimSpace(primary)
			if primary == "" && hasFB {
				primary = fb.RegionID
			}
			rids := extractStringSlice(meta["regionId"], meta["regionIds"])
			if len(rids) == 0 && primary != "" {
				rids = []string{primary}
			}
			if len(rids) == 0 {
				continue
			}
			sub := ""
			if typ != nil {
				sub = *typ
			}
			switch cat {
			case "place":
				isFac := hasFB && fb.IsFacility
				if b, ok := meta["isFacility"].(bool); ok {
					isFac = b
				}
				kind := "place"
				if isFac {
					kind = "facility"
				}
				ref := ContextRef{ID: id, Name: name, Kind: kind, Subtitle: sub, URL: "/lore/places/" + id}
				if isFac {
					for _, rid := range rids {
						ensure(rid).Facilities = append(ensure(rid).Facilities, ref)
					}
				} else if ensure(rids[0]).Place == nil {
					cp := ref
					ensure(rids[0]).Place = &cp
				}
			case "character":
				if occ, ok := meta["occupation"].(string); ok && occ != "" {
					sub = occ
				}
				ref := ContextRef{ID: id, Name: name, Kind: "character", Subtitle: sub, URL: "/lore/characters/" + id}
				for _, rid := range rids {
					ensure(rid).Characters = append(ensure(rid).Characters, ref)
				}
			case "creature":
				var dl *int
				if f, ok := meta["dangerLevel"].(float64); ok {
					v := int(f)
					dl = &v
				}
				ref := ContextRef{ID: id, Name: name, Kind: "creature", Subtitle: sub, DangerLevel: dl, URL: "/lore/creatures/" + id}
				for _, rid := range rids {
					ensure(rid).Creatures = append(ensure(rid).Creatures, ref)
				}
			case "technology":
				ref := ContextRef{ID: id, Name: name, Kind: "technology", Subtitle: sub, URL: "/lore/tech/" + id}
				for _, rid := range rids {
					ensure(rid).Technology = append(ensure(rid).Technology, ref)
				}
			case "event":
				ref := ContextRef{ID: id, Name: name, Kind: "event", Subtitle: sub, URL: "/lore/events/" + id}
				for _, rid := range rids {
					ensure(rid).Events = append(ensure(rid).Events, ref)
				}
			}
		}
		rows.Close()
	}

	if rows, err := s.Pool.Query(ctx, `SELECT "id","title","status"::text,"meta" FROM "Project" WHERE "archived"=false ORDER BY "updatedAt" DESC`); err == nil {
		for rows.Next() {
			var id, title, status string
			var metaRaw []byte
			if rows.Scan(&id, &title, &status, &metaRaw) != nil {
				continue
			}
			meta := map[string]any{}
			if len(metaRaw) > 0 {
				_ = json.Unmarshal(metaRaw, &meta)
			}
			rids := extractStringSlice(meta["regionId"], meta["regionIds"])
			if len(rids) == 0 {
				continue
			}
			if status == "OnProgress" {
				status = "On Progress"
			} else if status == "OnHold" {
				status = "On Hold"
			}
			ref := ContextRef{ID: id, Name: title, Kind: "project", Status: status, URL: "/projects/" + id}
			for _, rid := range rids {
				ensure(rid).Projects = append(ensure(rid).Projects, ref)
			}
		}
		rows.Close()
	}

	if rows, err := s.Pool.Query(ctx, `
		SELECT n."id",n."text",a."url" FROM "News" n JOIN "NewsAttachment" a ON a."newsId"=n."id"
		ORDER BY n."publishDate" DESC LIMIT 200`); err == nil {
		seen := map[string]bool{}
		for rows.Next() {
			var nid, text, attURL string
			if rows.Scan(&nid, &text, &attURL) != nil {
				continue
			}
			var rids []string
			if m := siteQueryRe.FindStringSubmatch(attURL); len(m) == 2 {
				rids = append(rids, strings.ToLower(m[1]))
			}
			if m := placeLinkRe.FindStringSubmatch(attURL); len(m) == 2 {
				if fb, ok := PlaceToRegion[m[1]]; ok {
					rids = append(rids, fb.RegionID)
				}
			}
			ref := ContextRef{ID: nid, Name: text, Kind: "news", URL: "/news/" + nid}
			for _, rid := range rids {
				key := rid + ":" + nid
				if !seen[key] {
					seen[key] = true
					ensure(rid).News = append(ensure(rid).News, ref)
				}
			}
		}
		rows.Close()
	}

	markers := []map[string]any{}
	if rows, err := s.Pool.Query(ctx, `SELECT "id","name","status"::text,"x","y","description","loreLink" FROM "MapMarker" ORDER BY "name" ASC`); err == nil {
		for rows.Next() {
			var id, name, status, desc string
			var x, y float64
			var link *string
			if rows.Scan(&id, &name, &status, &x, &y, &desc, &link) == nil {
				markers = append(markers, map[string]any{"id": id, "name": name, "status": status, "x": x, "y": y, "description": desc, "loreLink": link})
			}
		}
		rows.Close()
	}

	st := s.GetState()
	result := map[string]any{
		"regions": regions,
		"markers": markers,
		"sync": map[string]any{
			"lastSyncAt":        st.LastSyncAt,
			"lastTick":          st.LastTick,
			"lastError":         st.LastError,
			"syncedNewsCount":   st.SyncedNewsCount,
			"syncedEventsCount": st.SyncedEventsCount,
			"pulseConfigured":   s.Cfg.WorldPulseURL != "" && s.Cfg.WorldPulseKey != "",
			"adminWriteEnabled": s.Cfg.WorldPulseURL != "" && s.Cfg.WorldPulseAdminKey != "",
		},
	}
	s.mu.Lock()
	s.ctxCache = result
	s.ctxUntil = time.Now().Add(15 * time.Second)
	s.mu.Unlock()
	return result, nil
}

func (s *SyncService) AdminCall(ctx context.Context, method, path string, body any) (int, map[string]any, error) {
	if s.Cfg.WorldPulseURL == "" || s.Cfg.WorldPulseAdminKey == "" {
		return http.StatusServiceUnavailable, nil, fmt.Errorf("World Pulse admin key is not configured on this server.")
	}
	u, err := url.Parse(s.Cfg.WorldPulseURL)
	if err != nil {
		return http.StatusBadGateway, nil, err
	}
	u.Path = path
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return http.StatusBadGateway, nil, err
	}
	req.Header.Set("X-API-Key", s.Cfg.WorldPulseAdminKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := security.ProxyHTTPClient(5 * time.Second).Do(req)
	if err != nil {
		return http.StatusBadGateway, nil, err
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, nil
}

func extractStringSlice(single, multi any) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(s string) {
		t := strings.TrimSpace(s)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if s, ok := single.(string); ok {
		add(s)
	}
	if arr, ok := multi.([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok {
				add(s)
			}
		}
	}
	return out
}
