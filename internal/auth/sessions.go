package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/security"
)

const sessionTouchInterval = 60 * time.Second

func HashRefreshToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func SignAccessToken(secret string, u AuthUser, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"sub":      u.ID,
		"username": u.Username,
		"role":     u.Role,
		"level":    u.Level,
		"track":    u.Track,
		"iat":      now.Unix(),
		"exp":      now.Add(ttl).Unix(),
	}
	if u.SessionID != "" {
		claims["sid"] = u.SessionID
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func ParseAccessToken(secret, token string) (*AuthUser, error) {
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok || t.Method.Alg() != "HS256" {
			return nil, fmt.Errorf("unexpected alg")
		}
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return nil, fmt.Errorf("invalid claims")
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return nil, fmt.Errorf("missing sub")
	}
	username, _ := claims["username"].(string)
	role, _ := claims["role"].(string)
	track, _ := claims["track"].(string)
	sid, _ := claims["sid"].(string)
	level := 0
	if lv, ok := claims["level"].(float64); ok {
		level = int(lv)
	}
	return &AuthUser{
		ID:        sub,
		Username:  username,
		Role:      role,
		Level:     level,
		Track:     track,
		SessionID: sid,
	}, nil
}

func SignRefreshToken(secret, userID, sessionID string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"sub": userID,
		"jti": uuid.NewString(),
		"iat": now.Unix(),
		"exp": now.Add(7 * 24 * time.Hour).Unix(),
	}
	if sessionID != "" {
		claims["sid"] = sessionID
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func ParseRefreshToken(secret, token string) (userID, sessionID string, err error) {
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok || t.Method.Alg() != "HS256" {
			return "", fmt.Errorf("unexpected alg")
		}
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid {
		return "", "", fmt.Errorf("invalid refresh token")
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return "", "", fmt.Errorf("invalid claims")
	}
	sub, _ := claims["sub"].(string)
	sid, _ := claims["sid"].(string)
	if sub == "" {
		return "", "", fmt.Errorf("missing sub")
	}
	return sub, sid, nil
}

func CreateSecuritySession(ctx context.Context, pool *pgxpool.Pool, policy *security.Policy, userID string, sc *security.RequestContext) (string, error) {
	if !policy.Features.Audit || pool == nil {
		return "", nil
	}
	id := uuid.NewString()
	var ipHash, uaHash any
	risk := 0
	if sc != nil {
		if sc.IPHash != "" {
			ipHash = sc.IPHash
		}
		if sc.UserAgentHash != "" {
			uaHash = sc.UserAgentHash
		}
		risk = sc.RiskScore
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO "SecuritySession" ("id","userId","ipHash","userAgentHash","riskScore","createdAt","lastSeenAt")
		VALUES ($1,$2,$3,$4,$5,now(),now())`,
		id, userID, ipHash, uaHash, risk,
	)
	if err != nil {
		return "", err
	}
	return id, nil
}

func TouchSecuritySession(ctx context.Context, pool *pgxpool.Pool, policy *security.Policy, sessionID string, riskScore *int) {
	if sessionID == "" || !policy.Features.Audit || pool == nil {
		return
	}
	if riskScore != nil {
		_, _ = pool.Exec(ctx, `UPDATE "SecuritySession" SET "lastSeenAt" = now(), "riskScore" = $2 WHERE "id" = $1 AND "revokedAt" IS NULL`, sessionID, *riskScore)
		return
	}
	_, _ = pool.Exec(ctx, `UPDATE "SecuritySession" SET "lastSeenAt" = now() WHERE "id" = $1 AND "revokedAt" IS NULL`, sessionID)
}

func RevokeSecuritySessions(ctx context.Context, pool *pgxpool.Pool, policy *security.Policy, hooks Hooks, userID, sessionID, reason string) int64 {
	if !policy.Features.Audit || pool == nil {
		return 0
	}
	type sessInfo struct {
		id       string
		username string
	}
	var rows pgx.Rows
	var err error
	switch {
	case userID != "" && sessionID != "":
		rows, err = pool.Query(ctx, `SELECT s."id", u."username" FROM "SecuritySession" s JOIN "User" u ON u."id" = s."userId" WHERE s."userId" = $1 AND s."id" = $2 AND s."revokedAt" IS NULL`, userID, sessionID)
	case userID != "":
		rows, err = pool.Query(ctx, `SELECT s."id", u."username" FROM "SecuritySession" s JOIN "User" u ON u."id" = s."userId" WHERE s."userId" = $1 AND s."revokedAt" IS NULL`, userID)
	case sessionID != "":
		rows, err = pool.Query(ctx, `SELECT s."id", u."username" FROM "SecuritySession" s JOIN "User" u ON u."id" = s."userId" WHERE s."id" = $1 AND s."revokedAt" IS NULL`, sessionID)
	default:
		return 0
	}
	if err != nil {
		return 0
	}
	var list []sessInfo
	var ids []string
	for rows.Next() {
		var si sessInfo
		if scanErr := rows.Scan(&si.id, &si.username); scanErr == nil {
			list = append(list, si)
			ids = append(ids, si.id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return 0
	}
	tag, err := pool.Exec(ctx, `UPDATE "SecuritySession" SET "revokedAt" = now(), "revokeReason" = $2 WHERE "id" = ANY($1) AND "revokedAt" IS NULL`, ids, reason)
	if err != nil {
		return 0
	}
	if hooks.InvalidateRealtime != nil {
		for _, si := range list {
			hooks.InvalidateRealtime(si.username, si.id, reason)
		}
	}
	return tag.RowsAffected()
}

func SetAuthCookies(w http.ResponseWriter, cfg *config.Config, accessToken, refreshToken string) {
	if !cfg.AuthCookieEnabled {
		return
	}
	sameSite := http.SameSiteNoneMode
	secure := cfg.IsProd()
	http.SetCookie(w, &http.Cookie{
		Name:     "morneven_access_token",
		Value:    accessToken,
		Path:     "/",
		Domain:   cfg.AuthCookieDomain,
		MaxAge:   3600,
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "morneven_refresh_token",
		Value:    refreshToken,
		Path:     "/",
		Domain:   cfg.AuthCookieDomain,
		MaxAge:   7 * 86400,
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	})
}

func ClearAuthCookies(w http.ResponseWriter, cfg *config.Config) {
	if !cfg.AuthCookieEnabled {
		return
	}
	sameSite := http.SameSiteNoneMode
	secure := cfg.IsProd()
	for _, name := range []string{"morneven_access_token", "morneven_refresh_token"} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			Domain:   cfg.AuthCookieDomain,
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   secure,
			SameSite: sameSite,
		})
	}
}
