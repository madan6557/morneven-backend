package botmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/config"
)

const (
	mornevenReloadTokenHeader = "x-morneven-reload-token"
	runtimeStatusCacheTTL     = 30 * time.Second
)

var errRuntimeFrozen = errors.New("runtime start is blocked by global freeze")

// isInternalRuntimeHost reports whether a host belongs to the private container
// network (Docker/HIVE service names, .internal/.local/.localhost, or private IPs)
// and must bypass HTTP_PROXY so HIVE's EgressProxy does not reject it with 403.
func isInternalRuntimeHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".local") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	if !strings.Contains(h, ".") {
		return true
	}
	return false
}

func runtimeProxyFunc(req *http.Request) (*url.URL, error) {
	if req != nil && req.URL != nil && isInternalRuntimeHost(req.URL.Hostname()) {
		return nil, nil
	}
	return http.ProxyFromEnvironment(req)
}

func runtimeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:               runtimeProxyFunc,
			MaxIdleConns:        16,
			MaxIdleConnsPerHost: 8,
			IdleConnTimeout:     60 * time.Second,
		},
	}
}

func runtimeBaseURLCandidates(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(v string) {
		n := strings.TrimRight(strings.TrimSpace(v), "/")
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	add(trimmed)
	parsed, err := url.Parse(trimmed)
	if err == nil && strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".railway.internal") {
		parsed.Scheme = "http"
		add(parsed.String())
		if parsed.Port() == "" {
			parsed.Host = net.JoinHostPort(parsed.Hostname(), "8080")
			add(parsed.String())
		}
	}
	return out
}

func runtimePayloadMessage(payload any) string {
	if m, ok := payload.(map[string]any); ok {
		if s, ok := m["error"].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
		if s, ok := m["message"].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	if s, ok := payload.(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return ""
}

type runtimeController struct {
	cfg    *config.Config
	pool   *pgxpool.Pool
	mu     sync.Mutex
	cached any
	cacheT time.Time
}

func newRuntimeController(cfg *config.Config, pool *pgxpool.Pool) *runtimeController {
	return &runtimeController{cfg: cfg, pool: pool}
}

func (rc *runtimeController) clearStatusCache() {
	rc.mu.Lock()
	rc.cached = nil
	rc.cacheT = time.Time{}
	rc.mu.Unlock()
}

func (rc *runtimeController) setStatusCache(payload any) {
	rc.mu.Lock()
	rc.cached = payload
	rc.cacheT = time.Now()
	rc.mu.Unlock()
}

func (rc *runtimeController) getCachedStatus() (any, bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.cached != nil && time.Since(rc.cacheT) < runtimeStatusCacheTTL {
		return rc.cached, true
	}
	return nil, false
}

func (rc *runtimeController) isConfigured() bool {
	return strings.TrimSpace(rc.cfg.ZeroClawBaseURL) != "" && strings.TrimSpace(rc.cfg.ZeroClawReloadToken) != ""
}

func (rc *runtimeController) callRuntimeService(ctx context.Context, method, path string, body any, allowNotFound bool) (any, int, error) {
	if !rc.isConfigured() {
		return nil, 0, errors.New("ZeroClaw runtime endpoint is not configured")
	}
	timeout := 20 * time.Second
	if method == http.MethodPost {
		timeout = 45 * time.Second
	}
	client := runtimeHTTPClient(timeout)

	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
	}

	bases := runtimeBaseURLCandidates(rc.cfg.ZeroClawBaseURL)
	lastErr := fmt.Errorf("ZeroClaw request failed: %s", path)
	for _, base := range bases {
		endpoint := base + path
		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
		if err != nil {
			lastErr = fmt.Errorf("ZeroClaw request failed at %s: %w", endpoint, err)
			break
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(mornevenReloadTokenHeader, rc.cfg.ZeroClawReloadToken)

		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("ZeroClaw request failed at %s: %w", endpoint, err)
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("ZeroClaw response read failed at %s: %w", endpoint, readErr)
			break
		}
		var payload any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &payload); err != nil {
				payload = string(raw)
			}
		}
		if resp.StatusCode == http.StatusNotFound && allowNotFound {
			return payload, resp.StatusCode, nil
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := runtimePayloadMessage(payload)
			if msg == "" {
				msg = fmt.Sprintf("ZeroClaw responded with %d", resp.StatusCode)
			}
			lastErr = fmt.Errorf("%s (%d)", msg, resp.StatusCode)
			break
		}
		return payload, resp.StatusCode, nil
	}
	return nil, 0, lastErr
}

func (rc *runtimeController) getRuntimeStatus(ctx context.Context, force bool) (any, error) {
	if !force {
		if cached, ok := rc.getCachedStatus(); ok {
			return cached, nil
		}
	}
	payload, _, err := rc.callRuntimeService(ctx, http.MethodGet, "/api/morneven/status", nil, false)
	if err != nil {
		return nil, err
	}
	rc.setStatusCache(payload)
	return payload, nil
}

func (rc *runtimeController) ensureRuntimeControlState(ctx context.Context) (bool, string) {
	_, _ = rc.pool.Exec(ctx, `INSERT INTO "RuntimeControlState" ("id","frozen","updatedAt") VALUES ('global',false,now()) ON CONFLICT ("id") DO NOTHING`)
	var frozen bool
	var reason *string
	_ = rc.pool.QueryRow(ctx, `SELECT "frozen","reason" FROM "RuntimeControlState" WHERE "id"='global'`).Scan(&frozen, &reason)
	if reason != nil {
		return frozen, *reason
	}
	return frozen, ""
}

func isValidRuntimeAction(action string) bool {
	return action == "start" || action == "stop" || action == "restart"
}

type runtimeIdentityRef struct {
	ID       string
	Name     string
	IsActive bool
}

func (rc *runtimeController) executeRuntimeAction(ctx context.Context, identity runtimeIdentityRef, action, actor, source string) (any, error) {
	if !identity.IsActive {
		return nil, errors.New("Runtime controls require an active personality")
	}
	if !isValidRuntimeAction(action) {
		return nil, errors.New("Invalid runtime action")
	}
	if source == "" {
		source = "manual"
	}
	if action != "stop" {
		frozen, reason := rc.ensureRuntimeControlState(ctx)
		if frozen {
			if reason != "" {
				return nil, fmt.Errorf("%w: %s", errRuntimeFrozen, reason)
			}
			return nil, errRuntimeFrozen
		}
	}
	rc.clearStatusCache()
	path := fmt.Sprintf("/api/morneven/runtimes/%s/gateway/%s", identity.ID, action)
	payload, _, err := rc.callRuntimeService(ctx, http.MethodPost, path, map[string]any{
		"requestedBy": actor,
		"source":      source,
	}, false)
	if err != nil {
		return nil, err
	}
	rc.setStatusCache(payload)

	if action != "stop" {
		frozenAfter, reasonAfter := rc.ensureRuntimeControlState(ctx)
		if frozenAfter {
			rc.clearStatusCache()
			stopPath := fmt.Sprintf("/api/morneven/runtimes/%s/gateway/stop", identity.ID)
			if reverted, _, revErr := rc.callRuntimeService(ctx, http.MethodPost, stopPath, map[string]any{
				"requestedBy": actor,
				"source":      "freeze",
			}, false); revErr == nil {
				rc.setStatusCache(reverted)
			}
			writeBotAudit(ctx, rc.pool, actor, "bot-manager.runtime.start.reverted", "ZeroClawGateway", identity.ID, map[string]any{
				"requestedAction": action,
				"source":          source,
				"reason":          reasonAfter,
				"identityId":      identity.ID,
				"identityName":    identity.Name,
			})
			if reasonAfter != "" {
				return nil, fmt.Errorf("%w: Runtime %s was reverted because global freeze became active: %s", errRuntimeFrozen, action, reasonAfter)
			}
			return nil, fmt.Errorf("%w: Runtime %s was reverted because global freeze became active", errRuntimeFrozen, action)
		}
	}

	writeBotAudit(ctx, rc.pool, actor, "bot-manager.runtime."+action, "ZeroClawGateway", identity.ID, map[string]any{
		"action":       action,
		"source":       source,
		"identityId":   identity.ID,
		"identityName": identity.Name,
	})
	return payload, nil
}
