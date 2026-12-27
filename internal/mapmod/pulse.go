package mapmod

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

var publicBulletins = map[string]bool{
	"crossing_closed": true,
	"crossing_open":   true,
	"migration":       true,
	"food_watch":      true,
	"food_recovered":  true,
	"planting":        true,
}

// PublicSurvey filters raw /v1/atlas payloads identically to src/modules/map/pulse.ts.
func PublicSurvey(raw map[string]any) (map[string]any, bool) {
	if raw == nil {
		return nil, false
	}
	if wid, _ := raw["world_id"].(string); wid != "gemora-yar" {
		return nil, false
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		switch k {
		case "world_id", "tick", "anchor_ms", "server_ms", "currency", "markets", "factions", "regions", "routes", "calendar":
			out[k] = v
		case "events":
			evs, _ := v.([]any)
			filtered := make([]any, 0, len(evs))
			for _, item := range evs {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				kind, _ := m["kind"].(string)
				msg, _ := m["message"].(string)
				if publicBulletins[kind] && !strings.Contains(msg, "[L") {
					filtered = append(filtered, m)
				}
			}
			out["events"] = filtered
		}
	}
	if _, ok := out["events"]; !ok {
		out["events"] = []any{}
	}
	return out, true
}

type PulseHub struct {
	Cfg      *config.Config
	OnChange func()

	mu         sync.Mutex
	cached     map[string]any
	cachedAt   time.Time
	cachedTill time.Time
	revision   int
	readers    map[chan string]struct{}
	cancelUp   context.CancelFunc
}

func NewPulseHub(cfg *config.Config, onChange func()) *PulseHub {
	return &PulseHub{
		Cfg:      cfg,
		OnChange: onChange,
		readers:  make(map[chan string]struct{}),
	}
}

func (p *PulseHub) Invalidate() {
	p.mu.Lock()
	p.revision++
	p.cached = nil
	p.cachedTill = time.Time{}
	p.mu.Unlock()
}

func (p *PulseHub) notifyChanged() {
	p.mu.Lock()
	p.revision++
	p.cached = nil
	p.cachedTill = time.Time{}
	readers := make([]chan string, 0, len(p.readers))
	for ch := range p.readers {
		readers = append(readers, ch)
	}
	p.mu.Unlock()

	for _, ch := range readers {
		select {
		case ch <- "refresh":
		default:
		}
	}
	if p.OnChange != nil {
		go p.OnChange()
	}
}

func (p *PulseHub) fetchCurrent(ctx context.Context) (map[string]any, int64, bool) {
	p.mu.Lock()
	if p.cached != nil && time.Now().Before(p.cachedTill) {
		data := p.cached
		elapsed := time.Since(p.cachedAt).Milliseconds()
		p.mu.Unlock()
		return data, elapsed, true
	}
	rev := p.revision
	p.mu.Unlock()

	u, err := url.Parse(p.Cfg.WorldPulseURL)
	if err != nil {
		return nil, 0, false
	}
	u.Path = "/v1/atlas"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, false
	}
	req.Header.Set("X-API-Key", p.Cfg.WorldPulseKey)
	resp, err := security.ProxyHTTPClient(3200 * time.Millisecond).Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil, 0, false
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, 0, false
	}
	pub, ok := PublicSurvey(raw)
	if !ok {
		return nil, 0, false
	}
	now := time.Now()
	p.mu.Lock()
	p.cached = pub
	p.cachedAt = now
	if p.revision == rev {
		p.cachedTill = now.Add(15 * time.Second)
	} else {
		p.cachedTill = now
	}
	p.mu.Unlock()
	return pub, 0, true
}

func (p *PulseHub) HandlePulse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if p.Cfg.WorldPulseURL == "" || p.Cfg.WorldPulseKey == "" {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Archive only", "PULSE_OFFLINE")
		return
	}
	data, elapsed, ok := p.fetchCurrent(r.Context())
	if !ok {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Last archive available", "PULSE_OFFLINE")
		return
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = v
	}
	if sm, ok := data["server_ms"].(float64); ok && elapsed > 0 {
		out["server_ms"] = sm + float64(elapsed)
	}
	httpapi.OK(w, out)
}

func (p *PulseHub) relayUpstream(ctx context.Context) {
	u, err := url.Parse(p.Cfg.WorldPulseURL)
	if err != nil {
		return
	}
	u.Path = "/v1/stream"
	u.RawQuery = "topics=tick,shock"
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment},
	}
	for ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return
		}
		req.Header.Set("X-API-Key", p.Cfg.WorldPulseKey)
		resp, err := client.Do(req)
		if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			p.notifyChanged()
			scanner := bufio.NewScanner(resp.Body)
			for scanner.Scan() {
				line := scanner.Text()
				if strings.HasPrefix(line, "event: tick") || strings.HasPrefix(line, "event: shock") {
					p.notifyChanged()
				}
			}
			_ = resp.Body.Close()
		} else if resp != nil {
			_ = resp.Body.Close()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

func (p *PulseHub) HandleStream(w http.ResponseWriter, r *http.Request) {
	if p.Cfg.WorldPulseURL == "" || p.Cfg.WorldPulseKey == "" {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Stream unavailable", "PULSE_OFFLINE")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Stream unavailable", "PULSE_OFFLINE")
		return
	}
	ch := make(chan string, 4)
	p.mu.Lock()
	if len(p.readers) >= 512 {
		p.mu.Unlock()
		httpapi.Fail(w, http.StatusServiceUnavailable, "Stream unavailable", "PULSE_OFFLINE")
		return
	}
	p.readers[ch] = struct{}{}
	if p.cancelUp == nil {
		upCtx, cancel := context.WithCancel(context.Background())
		p.cancelUp = cancel
		go p.relayUpstream(upCtx)
	}
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		delete(p.readers, ch)
		if len(p.readers) == 0 && p.cancelUp != nil {
			p.cancelUp()
			p.cancelUp = nil
		}
		p.mu.Unlock()
	}()

	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "private, no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("retry: 15000\n\n"))
	fl.Flush()

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			_, _ = w.Write([]byte("data: refresh\n\n"))
			fl.Flush()
		case <-ping.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			fl.Flush()
		}
	}
}
