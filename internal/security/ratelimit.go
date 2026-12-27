package security

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"morneven.com/backend/internal/httpapi"
)

type rateBucket struct {
	count   int
	resetAt time.Time
}

type RateLimiter struct {
	group        string
	window       time.Duration
	max          int
	strikeWeight int
	skipFn       func(*http.Request) bool
	errorCode    string
	message      string
	policy       *Policy
	defense      *ActiveDefense
	auditor      *Auditor

	mu      sync.Mutex
	buckets map[string]rateBucket
}

func NewRateLimiter(
	policy *Policy,
	defense *ActiveDefense,
	auditor *Auditor,
	group string,
	window time.Duration,
	max int,
	strikeWeight int,
	skipFn func(*http.Request) bool,
) *RateLimiter {
	if window <= 0 {
		window = 15 * time.Minute
	}
	if max <= 0 {
		max = 200
	}
	return &RateLimiter{
		group:        group,
		window:       window,
		max:          max,
		strikeWeight: strikeWeight,
		skipFn:       skipFn,
		errorCode:    "RATE_LIMITED",
		message:      "Too many requests, please try again later.",
		policy:       policy,
		defense:      defense,
		auditor:      auditor,
		buckets:      make(map[string]rateBucket),
	}
}

func (rl *RateLimiter) allowKey(key string) (allowed bool, remaining int, resetAt time.Time) {
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if len(rl.buckets) > 10000 {
		for k, b := range rl.buckets {
			if now.After(b.resetAt) {
				delete(rl.buckets, k)
			}
		}
	}
	b, ok := rl.buckets[key]
	if !ok || now.After(b.resetAt) {
		b = rateBucket{count: 1, resetAt: now.Add(rl.window)}
		rl.buckets[key] = b
		return true, rl.max - 1, b.resetAt
	}
	if b.count >= rl.max {
		return false, 0, b.resetAt
	}
	b.count++
	rl.buckets[key] = b
	return true, rl.max - b.count, b.resetAt
}

func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rl == nil || (rl.group != "global" && !rl.policy.Features.RouteRateLimit) {
			next.ServeHTTP(w, r)
			return
		}
		if rl.skipFn != nil && rl.skipFn(r) {
			next.ServeHTTP(w, r)
			return
		}
		sc := FromContext(r.Context())
		key := rl.group + ":ip:unknown"
		if sc != nil && sc.ActorID != "" && sc.ActorID != "guest" {
			key = rl.group + ":user:" + sc.ActorID
		} else if sc != nil && sc.IPHash != "" {
			key = rl.group + ":ip:" + sc.IPHash
		} else {
			ip := GetRequestIP(r, rl.policy.Cfg.TrustCloudflare)
			key = rl.group + ":ip:" + HashValue(rl.policy.Cfg.SecurityHashPepper, ip)
		}

		allowed, remaining, resetAt := rl.allowKey(key)
		w.Header().Set("RateLimit-Limit", strconv.Itoa(rl.max))
		w.Header().Set("RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("RateLimit-Reset", strconv.FormatInt(int64(time.Until(resetAt).Seconds()), 10))
		if !allowed {
			if rl.strikeWeight > 0 && sc != nil && sc.IPHash != "" {
				rl.defense.RecordStrike(sc.IPHash, "Rate-limit abuse ("+rl.group+")", rl.strikeWeight)
			}
			if rl.auditor != nil {
				rl.auditor.Record(sc, EventInput{
					Action:   "rate-limit." + rl.group,
					Severity: "medium",
					Decision: "deny",
					Metadata: map[string]any{"group": rl.group},
				})
			}
			httpapi.Fail(w, http.StatusTooManyRequests, rl.message, rl.errorCode)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type Limiters struct {
	Global         *RateLimiter
	Auth           *RateLimiter
	WardOrder      *RateLimiter
	Guest          *RateLimiter
	Files          *RateLimiter
	Chat           *RateLimiter
	Management     *RateLimiter
	Admin          *RateLimiter
	Migration      *RateLimiter
	BotManagerRead *RateLimiter
	BotManagerWrt  *RateLimiter
	Security       *RateLimiter
	API            *RateLimiter
	PublicRead     *RateLimiter
}

func NewLimiters(policy *Policy, defense *ActiveDefense, auditor *Auditor) *Limiters {
	cfg := policy.Cfg
	globalWin := time.Duration(cfg.RateLimitWindowMs) * time.Millisecond
	authWin := time.Duration(cfg.AuthRateWinMs) * time.Millisecond
	migWin := time.Duration(cfg.MigrationRateWinMs) * time.Millisecond

	filesMax := cfg.RateLimitMax
	if filesMax > 80 {
		filesMax = 80
	}

	globalSkip := func(r *http.Request) bool {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/bot-manager") || strings.HasPrefix(p, "/v1/bot-manager") {
			return true
		}
		if strings.HasPrefix(p, "/api/settings/migration/") || strings.HasPrefix(p, "/v1/settings/migration/") {
			return true
		}
		if r.Method == http.MethodGet && (p == "/api/auth/ward-session" || p == "/v1/auth/ward-session") {
			return true
		}
		return false
	}

	authSkip := func(r *http.Request) bool {
		p := r.URL.Path
		if r.Method == http.MethodGet && strings.HasSuffix(p, "/auth/me") {
			return true
		}
		return strings.HasSuffix(p, "/ward-session") ||
			strings.HasSuffix(p, "/ward-password") ||
			strings.HasSuffix(p, "/ward-erase")
	}

	adminSkip := func(r *http.Request) bool {
		return strings.Contains(r.URL.Path, "/migration/")
	}

	authLim := NewRateLimiter(policy, defense, auditor, "auth", authWin, cfg.AuthRateMax, 2, authSkip)
	authLim.errorCode = "AUTH_RATE_LIMITED"
	authLim.message = "Too many authentication attempts, please try again later."

	return &Limiters{
		Global:         NewRateLimiter(policy, defense, auditor, "global", globalWin, cfg.RateLimitMax, 0, globalSkip),
		Auth:           authLim,
		WardOrder:      NewRateLimiter(policy, defense, auditor, "ward-order", 15*time.Minute, 60, 0, nil),
		Guest:          NewRateLimiter(policy, defense, auditor, "guest", 5*time.Minute, 15, 1, nil),
		Files:          NewRateLimiter(policy, defense, auditor, "files", globalWin, filesMax, 1, nil),
		Chat:           NewRateLimiter(policy, defense, auditor, "chat", time.Minute, 90, 1, nil),
		Management:     NewRateLimiter(policy, defense, auditor, "management", 15*time.Minute, 120, 1, nil),
		Admin:          NewRateLimiter(policy, defense, auditor, "admin", 15*time.Minute, 120, 1, adminSkip),
		Migration:      NewRateLimiter(policy, defense, auditor, "migration", migWin, cfg.MigrationRateMax, 0, nil),
		BotManagerRead: NewRateLimiter(policy, defense, auditor, "bot-manager-read", time.Minute, 180, 0, nil),
		BotManagerWrt:  NewRateLimiter(policy, defense, auditor, "bot-manager-write", 15*time.Minute, 120, 0, nil),
		Security:       NewRateLimiter(policy, defense, auditor, "security", 15*time.Minute, 240, 0, nil),
		API:            NewRateLimiter(policy, defense, auditor, "api", globalWin, cfg.RateLimitMax, 1, nil),
		PublicRead:     NewRateLimiter(policy, defense, auditor, "public-read", time.Minute, 90, 1, nil),
	}
}
