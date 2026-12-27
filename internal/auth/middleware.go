package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

type Service struct {
	Cfg      *config.Config
	Pool     *pgxpool.Pool
	Policy   *security.Policy
	Auditor  *security.Auditor
	Limiters *security.Limiters
	Hooks    Hooks
	bcryptCh chan struct{}
}

func NewService(cfg *config.Config, pool *pgxpool.Pool, policy *security.Policy, auditor *security.Auditor, limiters *security.Limiters, hooks Hooks) *Service {
	maxB := cfg.MaxConcurrentBcrypt
	if maxB <= 0 {
		maxB = 4
	}
	return &Service{
		Cfg:      cfg,
		Pool:     pool,
		Policy:   policy,
		Auditor:  auditor,
		Limiters: limiters,
		Hooks:    hooks,
		bcryptCh: make(chan struct{}, maxB),
	}
}

func (s *Service) acquireBcrypt() bool {
	select {
	case s.bcryptCh <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Service) releaseBcrypt() {
	select {
	case <-s.bcryptCh:
	default:
	}
}

func inactiveAccountFailure(status string) (string, string) {
	switch status {
	case "banned":
		return "Account is banned", "ACCOUNT_BANNED"
	case "suspended":
		return "Account is suspended", "ACCOUNT_SUSPENDED"
	case "deleted":
		return "Account has been deleted", "ACCOUNT_DELETED"
	default:
		return "Account is not active", "ACCOUNT_INACTIVE"
	}
}

func restoreExpiredStatus(ctx context.Context, pool *pgxpool.Pool, u UserRow) (UserRow, error) {
	if u.AccountStatus == "suspended" && u.StatusExpiresAt != nil && !time.Now().Before(*u.StatusExpiresAt) {
		_, err := pool.Exec(ctx, `
			UPDATE "User"
			SET "accountStatus" = 'active', "statusReason" = NULL, "statusExpiresAt" = NULL, "statusChangedAt" = now(), "updatedAt" = now()
			WHERE "id" = $1`, u.ID)
		if err != nil {
			return u, err
		}
		u.AccountStatus = "active"
		u.StatusReason = nil
		u.StatusExpiresAt = nil
	}
	return u, nil
}

func (s *Service) loadUserByID(ctx context.Context, id string) (UserRow, error) {
	var u UserRow
	err := s.Pool.QueryRow(ctx, `
		SELECT "id","username","email","passwordHash","isBot","role"::text,"accountStatus"::text,"level","track"::text,"note","statusReason","statusExpiresAt","disciplineStrikeCount","disciplineTier","updatedAt"
		FROM "User" WHERE "id" = $1`, id).Scan(
		&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.IsBot, &u.Role, &u.AccountStatus,
		&u.Level, &u.Track, &u.Note, &u.StatusReason, &u.StatusExpiresAt, &u.DisciplineStrikeCount, &u.DisciplineTier, &u.UpdatedAt,
	)
	return u, err
}

func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if delegated, _ := r.Context().Value(delegatedKey{}).(*AuthUser); delegated != nil {
			r = r.WithContext(WithUser(r.Context(), delegated))
			next.ServeHTTP(w, r)
			return
		}

		hdr := r.Header.Get("Authorization")
		token := ""
		if strings.HasPrefix(hdr, "Bearer ") {
			token = strings.TrimPrefix(hdr, "Bearer ")
		} else {
			token = httpapi.ReadCookie(r, "morneven_access_token")
		}
		if token == "" {
			httpapi.Fail(w, http.StatusUnauthorized, "Missing token", "UNAUTHORIZED")
			return
		}

		claims, err := ParseAccessToken(s.Cfg.JWTAccessSecret, token)
		if err != nil {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid token", "UNAUTHORIZED")
			return
		}

		if claims.ID == "guest" && claims.Role == "guest" {
			track := claims.Track
			if track == "" {
				track = "executive"
			}
			username := claims.Username
			if username == "" {
				username = "guest"
			}
			u := &AuthUser{
				ID:            "guest",
				Username:      username,
				Role:          "guest",
				AccountStatus: "active",
				Level:         0,
				Track:         track,
				SessionID:     claims.SessionID,
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
			return
		}

		uRow, err := s.loadUserByID(r.Context(), claims.ID)
		if err != nil {
			if err == pgx.ErrNoRows {
				httpapi.Fail(w, http.StatusUnauthorized, "Invalid token", "UNAUTHORIZED")
				return
			}
			// Never return 401 when the database is unavailable; otherwise browsers and WARD sign users out.
			httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
			return
		}
		if uRow.IsBot {
			httpapi.Fail(w, http.StatusUnauthorized, "Invalid token", "UNAUTHORIZED")
			return
		}
		uRow, err = restoreExpiredStatus(r.Context(), s.Pool, uRow)
		if err != nil {
			httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
			return
		}

		sc := security.FromContext(r.Context())
		if uRow.AccountStatus != "active" {
			s.Auditor.Record(sc, security.EventInput{
				Action:   "auth.inactive-account",
				Severity: "medium",
				Decision: "deny",
				Metadata: map[string]any{"accountStatus": uRow.AccountStatus},
			})
			msg, code := inactiveAccountFailure(uRow.AccountStatus)
			httpapi.Fail(w, http.StatusForbidden, msg, code)
			return
		}

		if claims.SessionID != "" && s.Policy.Features.RouteRateLimit {
			var revokedAt *time.Time
			var lastSeenAt time.Time
			var riskScore int
			sErr := s.Pool.QueryRow(r.Context(), `
				SELECT "revokedAt", "lastSeenAt", "riskScore" FROM "SecuritySession" WHERE "id" = $1`,
				claims.SessionID,
			).Scan(&revokedAt, &lastSeenAt, &riskScore)
			if sErr == pgx.ErrNoRows {
				s.Auditor.Record(sc, security.EventInput{
					Action:   "auth.session.missing",
					Severity: "medium",
					Decision: "allow",
					Metadata: map[string]any{"sessionIdPresent": true},
				})
			} else if sErr != nil {
				httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
				return
			} else if revokedAt != nil {
				s.Auditor.Record(sc, security.EventInput{
					Action:   "auth.session.revoked",
					Severity: "high",
					Decision: "deny",
					Metadata: map[string]any{"sessionId": claims.SessionID},
				})
				httpapi.Fail(w, http.StatusUnauthorized, "Invalid token", "UNAUTHORIZED")
				return
			} else {
				var nextRisk *int
				if sc != nil && sc.RiskScore != riskScore {
					val := sc.RiskScore
					nextRisk = &val
				}
				if nextRisk != nil || time.Since(lastSeenAt) >= sessionTouchInterval {
					TouchSecuritySession(r.Context(), s.Pool, s.Policy, claims.SessionID, nextRisk)
				}
			}
		}

		authUser := &AuthUser{
			ID:            uRow.ID,
			Username:      uRow.Username,
			Role:          NormalizeUserRole(uRow.Role, uRow.Level),
			AccountStatus: uRow.AccountStatus,
			Level:         uRow.Level,
			Track:         uRow.Track,
			SessionID:     claims.SessionID,
		}
		if sc != nil {
			sc.ActorID = authUser.ID
			sc.ActorUsername = authUser.Username
			sc.SessionID = authUser.SessionID
		}
		if s.Hooks.RecordSiteVisit != nil {
			s.Hooks.RecordSiteVisit(authUser)
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), authUser)))
	})
}

func Allow(rule func(*AuthUser) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := UserFromContext(r.Context())
			if u == nil {
				httpapi.Fail(w, http.StatusUnauthorized, "Unauthorized", "UNAUTHORIZED")
				return
			}
			if !rule(u) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
