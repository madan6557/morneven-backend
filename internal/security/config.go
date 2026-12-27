package security

import (
	"morneven.com/backend/internal/config"
)

const MaxLevel = 5

type Features struct {
	Observe               bool `json:"observe"`
	Audit                 bool `json:"audit"`
	RouteRateLimit        bool `json:"routeRateLimit"`
	BlockHighRiskRequests bool `json:"blockHighRiskRequests"`
	ActiveDefense         bool `json:"activeDefense"`
	Full                  bool `json:"full"`
}

type Policy struct {
	Level    int
	Enabled  bool
	Features Features
	Cfg      *config.Config
}

var levelLabels = map[int]string{
	0: "off",
	1: "observe",
	2: "audit-and-rate-limit",
	3: "block-high-risk",
	4: "active-defense",
	5: "full",
}

func NewPolicy(cfg *config.Config) *Policy {
	lvl := cfg.SecurityLevel
	if lvl < 0 {
		lvl = 0
	}
	if lvl > MaxLevel {
		lvl = MaxLevel
	}
	return &Policy{
		Level:   lvl,
		Enabled: lvl > 0,
		Features: Features{
			Observe:               lvl >= 1,
			Audit:                 lvl >= 1,
			RouteRateLimit:        lvl >= 2,
			BlockHighRiskRequests: lvl >= 3,
			ActiveDefense:         lvl >= 4,
			Full:                  lvl >= MaxLevel,
		},
		Cfg: cfg,
	}
}

func (p *Policy) Status() map[string]any {
	label := levelLabels[p.Level]
	if label == "" {
		label = "custom"
	}
	return map[string]any{
		"enabled":           p.Enabled,
		"level":             p.Level,
		"maxLevel":          MaxLevel,
		"label":             label,
		"features":          p.Features,
		"retentionDays":     p.Cfg.SecurityRetainDays,
		"fileScanProvider":  p.Cfg.FileScanProvider,
		"authCookieEnabled": p.Cfg.AuthCookieEnabled,
	}
}
