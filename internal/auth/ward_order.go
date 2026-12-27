package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

const (
	wardAudPassword = "https://api.morneven.com/auth/ward-password"
	wardAudErase    = "https://api.morneven.com/auth/ward-erase"
	wardKeyLifetime = 5 * time.Minute
	wardRetryDelay  = 10 * time.Second
)

type wardJWKSCache struct {
	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

var (
	globalWardKeys    = &wardJWKSCache{keys: map[string]*rsa.PublicKey{}}
	errWardUnavail    = errors.New("WARD signing keys are unavailable")
)

type jwksDoc struct {
	Keys []struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

func (c *wardJWKSCache) load(ctx context.Context, wardOrigin string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(wardOrigin, "/")+"/oidc/jwks", nil)
	if err != nil {
		return errWardUnavail
	}
	client := security.ProxyHTTPClient(5 * time.Second)
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return errWardUnavail
	}
	defer resp.Body.Close()
	var doc jwksDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return errWardUnavail
	}
	next := make(map[string]*rsa.PublicKey, len(doc.Keys))
	for _, k := range doc.Keys {
		if k.Kty != "RSA" || k.Kid == "" || k.N == "" || k.E == "" {
			continue
		}
		nb, err1 := base64.RawURLEncoding.DecodeString(k.N)
		eb, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		eVal := 0
		for _, b := range eb {
			eVal = (eVal << 8) | int(b)
		}
		if eVal <= 0 {
			continue
		}
		next[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: eVal}
	}
	c.keys = next
	c.fetchedAt = time.Now()
	return nil
}

func (c *wardJWKSCache) keyFor(ctx context.Context, wardOrigin, kid string) (*rsa.PublicKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	age := time.Since(c.fetchedAt)
	_, has := c.keys[kid]
	if c.fetchedAt.IsZero() || age > wardKeyLifetime || (!has && age > wardRetryDelay) {
		if err := c.load(ctx, wardOrigin); err != nil {
			return nil, err
		}
	}
	return c.keys[kid], nil
}

func verifyWardOrder(ctx context.Context, wardOrigin, token, audience string) (string, error) {
	if len(token) < 10 || len(token) > 4096 {
		return "", nil
	}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(strings.TrimRight(wardOrigin, "/")), jwt.WithAudience(audience))
	unverified, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	if err != nil {
		return "", nil
	}
	kid, _ := unverified.Header["kid"].(string)
	if kid == "" {
		return "", nil
	}
	pub, err := globalWardKeys.keyFor(ctx, wardOrigin, kid)
	if err != nil {
		return "", err
	}
	if pub == nil {
		return "", nil
	}
	parsed, err := parser.Parse(token, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != "RS256" {
			return nil, fmt.Errorf("unexpected alg")
		}
		return pub, nil
	})
	if err != nil || !parsed.Valid {
		return "", nil
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return "", nil
	}
	if iat, err := claims.GetIssuedAt(); err == nil && iat != nil && time.Since(iat.Time) > 2*time.Minute {
		return "", nil
	}
	sub, _ := claims["sub"].(string)
	return sub, nil
}

func (s *Service) handleWardPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Order       string `json:"order"`
		NewPassword string `json:"newPassword"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.Order) < 10 || len(body.NewPassword) < 12 || len(body.NewPassword) > 128 {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	userID, err := verifyWardOrder(r.Context(), s.Cfg.WardOrigin, body.Order, wardAudPassword)
	if errors.Is(err, errWardUnavail) {
		httpapi.Fail(w, http.StatusServiceUnavailable, "WARD could not be reached. Try again shortly.", "WARD_UNAVAILABLE")
		return
	}
	if userID == "" {
		sc := security.FromContext(r.Context())
		s.Auditor.Record(sc, security.EventInput{Action: "auth.ward-password.invalid", Severity: "high", Decision: "deny"})
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid order", "UNAUTHORIZED")
		return
	}
	var isBot bool
	var status string
	if err := s.Pool.QueryRow(r.Context(), `SELECT "isBot","accountStatus"::text FROM "User" WHERE "id"=$1`, userID).Scan(&isBot, &status); err != nil || isBot {
		httpapi.Fail(w, http.StatusNotFound, "This website account no longer exists", "NOT_FOUND")
		return
	}
	if status == "deleted" {
		httpapi.Fail(w, http.StatusConflict, "This account was deleted on the website, so it cannot get a new password", "ACCOUNT_DELETED")
		return
	}
	if !s.acquireBcrypt() {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Authentication service busy, please retry shortly", "AUTH_BUSY")
		return
	}
	hash, hErr := bcrypt.GenerateFromPassword([]byte(body.NewPassword), 12)
	s.releaseBcrypt()
	if hErr != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to hash password", "INTERNAL_SERVER_ERROR")
		return
	}
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	_, _ = tx.Exec(r.Context(), `UPDATE "User" SET "passwordHash"=$2,"updatedAt"=now() WHERE "id"=$1`, userID, string(hash))
	_, _ = tx.Exec(r.Context(), `UPDATE "PasswordResetRequest" SET "status"='rejected',"updatedAt"=now() WHERE "targetUserId"=$1 AND "status" IN ('pending','approved')`, userID)
	_, _ = tx.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId"=$1`, userID)
	_ = security.WriteAudit(r.Context(), tx, "WARD", "auth.ward-password", "User", userID, nil)
	if err := tx.Commit(r.Context()); err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "DB error", "INTERNAL_SERVER_ERROR")
		return
	}
	RevokeSecuritySessions(r.Context(), s.Pool, s.Policy, s.Hooks, userID, "", "Password reset in WARD")
	httpapi.OK(w, map[string]bool{"changed": true})
}

func (s *Service) handleWardErase(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Order string `json:"order"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.Order) < 10 {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	userID, err := verifyWardOrder(r.Context(), s.Cfg.WardOrigin, body.Order, wardAudErase)
	if errors.Is(err, errWardUnavail) {
		httpapi.Fail(w, http.StatusServiceUnavailable, "WARD could not be reached. Try again shortly.", "WARD_UNAVAILABLE")
		return
	}
	if userID == "" {
		sc := security.FromContext(r.Context())
		s.Auditor.Record(sc, security.EventInput{Action: "auth.ward-erase.invalid", Severity: "high", Decision: "deny"})
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid order", "UNAUTHORIZED")
		return
	}
	refusal, err := eraseAccountSQL(r.Context(), s.Pool, userID)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to erase account", "INTERNAL_SERVER_ERROR")
		return
	}
	if refusal != "" {
		httpapi.Fail(w, http.StatusConflict, refusal, "CONFLICT")
		return
	}
	RevokeSecuritySessions(r.Context(), s.Pool, s.Policy, s.Hooks, userID, "", "Account erased in WARD")
	httpapi.OK(w, map[string]bool{"erased": true})
}

func eraseAccountSQL(ctx context.Context, pool *pgxpool.Pool, id string) (string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, _ = tx.Exec(ctx, `SELECT 1 FROM "User" WHERE "level">=7 AND "role"='author' ORDER BY "id" FOR UPDATE`)
	var username, email, role, status string
	var level int
	var isBot bool
	err = tx.QueryRow(ctx, `SELECT "username","email","role"::text,"accountStatus"::text,"level","isBot" FROM "User" WHERE "id"=$1`, id).
		Scan(&username, &email, &role, &status, &level, &isBot)
	if err != nil {
		return "", nil
	}
	if status == "deleted" && strings.HasSuffix(email, "@deleted.invalid") {
		return "", nil
	}
	if isBot {
		return "A bot account cannot be deleted here", nil
	}
	if status == "active" && role == "author" && level >= 7 {
		var others int
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM "User" WHERE "accountStatus"='active' AND "role"='author' AND "level">=7 AND "isBot"=false AND "id"<>$1`, id).Scan(&others)
		if others == 0 {
			return "This is the last PL-7 author of the website. Give another account that role first", nil
		}
	}
	_, _ = tx.Exec(ctx, `UPDATE "User" SET "accountStatus"='deleted',"email"=$2,"passwordHash"=$3,"note"=NULL,"statusReason"=NULL,"updatedAt"=now() WHERE "id"=$1`, id, id+"@deleted.invalid", "erased:"+id)
	_, _ = tx.Exec(ctx, `DELETE FROM "RefreshToken" WHERE "userId"=$1`, id)
	_, _ = tx.Exec(ctx, `DELETE FROM "PasswordResetRequest" WHERE "targetUserId"=$1`, id)
	_, _ = tx.Exec(ctx, `DELETE FROM "Notification" WHERE "recipient"=$1`, username)
	_, _ = tx.Exec(ctx, `DELETE FROM "NotificationRead" WHERE "username"=$1`, username)
	_, _ = tx.Exec(ctx, `DELETE FROM "SiteVisitEvent" WHERE "userId"=$1`, id)
	_, _ = tx.Exec(ctx, `DELETE FROM "ChatReadState" WHERE "username"=$1`, username)
	_, _ = tx.Exec(ctx, `UPDATE "ChatConversationMember" SET "status"='removed' WHERE "username"=$1`, username)
	_, _ = tx.Exec(ctx, `DELETE FROM "MemberBotRuntimePairing" WHERE "ownerId"=$1`, id)
	_, _ = tx.Exec(ctx, `DELETE FROM "MemberBotConnection" WHERE "botId" IN (SELECT "id" FROM "MemberBot" WHERE "ownerId"=$1)`, id)
	_, _ = tx.Exec(ctx, `UPDATE "MemberBotApiToken" SET "revokedAt"=now() WHERE "revokedAt" IS NULL AND "botId" IN (SELECT "id" FROM "MemberBot" WHERE "ownerId"=$1)`, id)
	_, _ = tx.Exec(ctx, `UPDATE "MemberBot" SET "active"=false,"allowMemberChat"=false,"allowContent"=false,"updatedAt"=now() WHERE "ownerId"=$1`, id)
	_ = security.WriteAudit(ctx, tx, "WARD", "account.erase", "User", id, nil)
	return "", tx.Commit(ctx)
}
