package security

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

type ctxKey struct{}

type Signal struct {
	Key      string `json:"key"`
	Severity string `json:"severity"`
	Score    int    `json:"score"`
	Detail   string `json:"detail,omitempty"`
}

type RequestContext struct {
	Enabled       bool
	Level         int
	RequestID     string
	IP            string
	IPHash        string
	UserAgent     string
	UserAgentHash string
	Method        string
	Path          string
	Origin        string
	RouteGroup    string
	SessionID     string
	ActorID       string
	ActorUsername string
	RiskScore     int
	Signals       []Signal
}

func WithRequestContext(ctx context.Context, sc *RequestContext) context.Context {
	return context.WithValue(ctx, ctxKey{}, sc)
}

func FromContext(ctx context.Context) *RequestContext {
	if ctx == nil {
		return nil
	}
	sc, _ := ctx.Value(ctxKey{}).(*RequestContext)
	return sc
}

func normalizeIPToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	// Strip port if host:port
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	trimmed = strings.TrimPrefix(trimmed, "::ffff:")
	trimmed = strings.TrimPrefix(trimmed, "::FFFF:")
	if ip := net.ParseIP(trimmed); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
		return ip.String()
	}
	return ""
}

func HashValue(pepper, value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(pepper + ":" + value))
	return hex.EncodeToString(sum[:])
}

// GetRequestIP extracts client IP without trusting attacker-spoofable X-Forwarded-For values.
// Behind Cloudflare Tunnel + Traefik, CF-Connecting-IP is authoritative when TrustCloudflare=true.
func GetRequestIP(r *http.Request, trustCloudflare bool) string {
	if trustCloudflare {
		if cf := normalizeIPToken(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
	}
	if remote := normalizeIPToken(r.RemoteAddr); remote != "" {
		return remote
	}
	return r.RemoteAddr
}

func DetermineRouteGroup(path string) string {
	n := strings.ToLower(path)
	switch {
	case strings.Contains(n, "/auth"):
		return "auth"
	case strings.Contains(n, "/files"):
		return "files"
	case strings.Contains(n, "/chat"):
		return "chat"
	case strings.Contains(n, "/management"), strings.Contains(n, "/mgmt"):
		return "management"
	case strings.Contains(n, "/security"):
		return "security"
	case strings.Contains(n, "/settings"), strings.Contains(n, "/command-center"):
		return "admin"
	case strings.Contains(n, "/lore"):
		return "lore"
	case strings.Contains(n, "/gallery"):
		return "gallery"
	case strings.Contains(n, "/projects"):
		return "projects"
	default:
		return "api"
	}
}

func NewRequestContext(p *Policy, r *http.Request) *RequestContext {
	ip := GetRequestIP(r, p.Cfg.TrustCloudflare)
	ua := r.Header.Get("User-Agent")
	fullPath := r.URL.RequestURI()
	return &RequestContext{
		Enabled:       p.Enabled,
		Level:         p.Level,
		RequestID:     r.Header.Get("X-Request-Id"),
		IP:            ip,
		IPHash:        HashValue(p.Cfg.SecurityHashPepper, ip),
		UserAgent:     ua,
		UserAgentHash: HashValue(p.Cfg.SecurityHashPepper, ua),
		Method:        r.Method,
		Path:          fullPath,
		Origin:        r.Header.Get("Origin"),
		RouteGroup:    DetermineRouteGroup(r.URL.Path),
		Signals:       []Signal{},
	}
}

var redactedKeys = map[string]bool{
	"password":             true,
	"newpassword":          true,
	"confirmpassword":      true,
	"token":                true,
	"refreshtoken":         true,
	"turnstiletoken":       true,
	"cf-turnstile-response": true,
	"authorization":        true,
	"cookie":               true,
}

func ToSafeMetadata(value map[string]any) map[string]any {
	out := make(map[string]any, len(value))
	for k, v := range value {
		if redactedKeys[strings.ToLower(k)] {
			out[k] = "[redacted]"
			continue
		}
		out[k] = redactAny(v)
	}
	return out
}

func redactAny(input any) any {
	switch val := input.(type) {
	case nil:
		return nil
	case string:
		if len(val) > 500 {
			return val[:500] + "..."
		}
		return val
	case []any:
		limit := len(val)
		if limit > 20 {
			limit = 20
		}
		out := make([]any, limit)
		for i := 0; i < limit; i++ {
			out[i] = redactAny(val[i])
		}
		return out
	case []string:
		limit := len(val)
		if limit > 20 {
			limit = 20
		}
		out := make([]string, limit)
		copy(out, val[:limit])
		return out
	case map[string]any:
		return ToSafeMetadata(val)
	default:
		return val
	}
}
