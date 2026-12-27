package auth

import (
	"context"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"morneven.com/backend/internal/db"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

func (s *Service) Router() http.Handler {
	r := chi.NewRouter()
	authLim := s.Limiters.Auth.Middleware

	r.With(authLim).Post("/register", s.handleRegister)
	r.With(authLim).Post("/login", s.handleLogin)
	r.With(authLim).Post("/refresh", s.handleRefresh)
	r.With(s.Middleware).Get("/me", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, UserFromContext(r.Context()))
	})
	r.With(s.Middleware).Post("/ward-session", s.handleCreateWardSession)
	r.Get("/ward-session", s.handleGetWardSession)
	r.Delete("/ward-session", s.handleDeleteWardSession)
	r.With(authLim).Post("/ward-session/website", s.handleWardWebsite)
	r.With(authLim).Post("/ward-password", s.handleWardPassword)
	r.With(authLim).Post("/ward-erase", s.handleWardErase)
	r.With(s.Limiters.Guest.Middleware).Post("/guest", s.handleGuest)
	r.With(s.Middleware).Post("/logout", s.handleLogout)
	r.With(s.Middleware).Post("/validate-token", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"valid": true})
	})
	r.With(authLim).Post("/forgot-password", s.handleForgotPassword)
	r.With(authLim).Post("/password-reset/request", s.handlePasswordResetRequest)
	r.With(s.Middleware, Allow(HasPL7MaintenanceAccess)).Get("/password-reset/requests", s.handleListResetRequests)
	r.With(s.Middleware, Allow(HasPL7MaintenanceAccess)).Delete("/password-reset/requests/history", s.handleClearResetHistory)
	r.With(s.Middleware, Allow(HasPL7MaintenanceAccess)).Post("/password-reset/requests/{id}/review", s.handleReviewResetRequest)
	r.With(authLim).Post("/password-reset/confirm", s.handleConfirmResetRequest)
	r.With(s.Middleware).Post("/change-password", s.handleChangePassword)
	r.With(s.Middleware).Delete("/delete-account", s.handleDeleteAccount)
	return r
}

func (s *Service) checkTurnstile(w http.ResponseWriter, r *http.Request, body map[string]any) bool {
	if s.Cfg.TurnstileSecretKey == "" {
		return true
	}
	tok := security.ExtractTurnstileToken(r, body)
	sc := security.FromContext(r.Context())
	if tok == "" || len(tok) > 2048 {
		s.Auditor.Record(sc, security.EventInput{Action: "auth.turnstile.missing", Severity: "medium", Decision: "deny"})
		httpapi.Fail(w, http.StatusBadRequest, "Human verification (Turnstile) is required", "TURNSTILE_REQUIRED")
		return false
	}
	ip := security.GetRequestIP(r, s.Cfg.TrustCloudflare)
	res := security.VerifyTurnstile(r.Context(), s.Cfg.TurnstileSecretKey, tok, ip)
	if !res.Success {
		s.Auditor.Record(sc, security.EventInput{Action: "auth.turnstile.failed", Severity: "medium", Decision: "deny", Metadata: map[string]any{"errorCodes": res.ErrorCodes}})
		httpapi.Fail(w, http.StatusForbidden, "Human verification failed, please retry", "TURNSTILE_FAILED")
		return false
	}
	return true
}

func (s *Service) issueTokens(ctx context.Context, exec interface {
	Exec(context.Context, string, ...any) (interface{ RowsAffected() int64 }, error)
}, u UserRow, sc *security.RequestContext, existingSessionID string) (accessTok, refreshTok string, err error) {
	sessionID := existingSessionID
	if sessionID == "" {
		sessionID, err = CreateSecuritySession(ctx, s.Pool, s.Policy, u.ID, sc)
		if err != nil {
			return "", "", err
		}
	}
	au := AuthUser{ID: u.ID, Username: u.Username, Role: u.Role, Level: u.Level, Track: u.Track, SessionID: sessionID}
	accessTok, err = SignAccessToken(s.Cfg.JWTAccessSecret, au, time.Hour)
	if err != nil {
		return "", "", err
	}
	refreshTok, err = SignRefreshToken(s.Cfg.JWTRefreshSecret, u.ID, sessionID)
	if err != nil {
		return "", "", err
	}
	var sid any
	if sessionID != "" {
		sid = sessionID
	}
	_, err = exec.Exec(ctx, `
		INSERT INTO "RefreshToken" ("id","token","userId","sessionId","expiresAt","createdAt")
		VALUES ($1,$2,$3,$4,$5,now())`,
		uuid.NewString(), HashRefreshToken(refreshTok), u.ID, sid, time.Now().Add(7*24*time.Hour),
	)
	if err != nil {
		return "", "", err
	}
	if sessionID != "" {
		TouchSecuritySession(ctx, s.Pool, s.Policy, sessionID, nil)
	}
	return accessTok, refreshTok, nil
}

type poolExecAdapter struct{ fn func(context.Context, string, ...any) (interface{ RowsAffected() int64 }, error) }

func (a poolExecAdapter) Exec(ctx context.Context, sql string, args ...any) (interface{ RowsAffected() int64 }, error) {
	return a.fn(ctx, sql, args...)
}

func (s *Service) poolExec() poolExecAdapter {
	return poolExecAdapter{fn: func(ctx context.Context, sql string, args ...any) (interface{ RowsAffected() int64 }, error) {
		return s.Pool.Exec(ctx, sql, args...)
	}}
}

func txExec(tx pgx.Tx) poolExecAdapter {
	return poolExecAdapter{fn: func(ctx context.Context, sql string, args ...any) (interface{ RowsAffected() int64 }, error) {
		return tx.Exec(ctx, sql, args...)
	}}
}

func validEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && strings.Contains(addr.Address, "@")
}

func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON body", "VALIDATION_ERROR")
		return
	}
	if !s.checkTurnstile(w, r, body) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(strField(body, "email")))
	password := strField(body, "password")
	username := strings.TrimSpace(strField(body, "username"))
	if !validEmail(email) || len(password) < 12 || len(password) > 128 || len(username) < 3 || len(username) > 30 {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}

	var exists string
	err := s.Pool.QueryRow(r.Context(), `SELECT "id" FROM "User" WHERE lower("email") = lower($1) OR lower("username") = lower($2) LIMIT 1`, email, username).Scan(&exists)
	if err == nil {
		httpapi.Fail(w, http.StatusConflict, "User already exists", "CONFLICT")
		return
	}
	if err != pgx.ErrNoRows {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}

	if !s.acquireBcrypt() {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Authentication service busy, please retry shortly", "AUTH_BUSY")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	s.releaseBcrypt()
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to hash password", "INTERNAL_SERVER_ERROR")
		return
	}

	u := UserRow{
		ID:            uuid.NewString(),
		Email:         email,
		Username:      username,
		PasswordHash:  string(hash),
		Role:          "personel",
		AccountStatus: "active",
		Level:         1,
		Track:         "executive",
	}
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO "User" ("id","email","username","passwordHash","role","accountStatus","level","track","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4,'personel','active',1,'executive',now(),now())
		RETURNING "updatedAt"`, u.ID, u.Email, u.Username, u.PasswordHash).Scan(&u.UpdatedAt)
	if err != nil {
		if db.IsUniqueViolation(err) {
			httpapi.Fail(w, http.StatusConflict, "User already exists", "CONFLICT")
			return
		}
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to create user", "INTERNAL_SERVER_ERROR")
		return
	}

	accessTok, refreshTok, err := s.issueTokens(r.Context(), s.poolExec(), u, security.FromContext(r.Context()), "")
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to issue tokens", "INTERNAL_SERVER_ERROR")
		return
	}
	SetAuthCookies(w, s.Cfg, accessTok, refreshTok)
	if s.Hooks.OnRegister != nil {
		go s.Hooks.OnRegister(context.Background(), u.Username, u.Track, u.Level)
	}
	if s.Hooks.Notify != nil {
		go s.Hooks.Notify(context.Background(), "system", "Welcome to Morneven Institute", "Your personnel account is active.", u.Username, "system", "/home")
	}
	httpapi.OKMessage(w, http.StatusOK, map[string]any{
		"token":        accessTok,
		"refreshToken": refreshTok,
		"user":         SerializeUser(u, s.Hooks.UserPresence),
	}, "Registered")
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON body", "VALIDATION_ERROR")
		return
	}
	if !s.checkTurnstile(w, r, body) {
		return
	}
	login := strings.ToLower(strings.TrimSpace(strField(body, "email")))
	password := strField(body, "password")
	if len(login) < 3 || len(login) > 254 || len(password) < 1 || len(password) > 128 {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}

	col := `"username"`
	if strings.Contains(login, "@") {
		col = `"email"`
	}
	var u UserRow
	err := s.Pool.QueryRow(r.Context(), `
		SELECT "id","username","email","passwordHash","isBot","role"::text,"accountStatus"::text,"level","track"::text,"note","statusReason","statusExpiresAt","disciplineStrikeCount","disciplineTier","updatedAt"
		FROM "User" WHERE lower(`+col+`) = lower($1) LIMIT 1`, login).Scan(
		&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.IsBot, &u.Role, &u.AccountStatus,
		&u.Level, &u.Track, &u.Note, &u.StatusReason, &u.StatusExpiresAt, &u.DisciplineStrikeCount, &u.DisciplineTier, &u.UpdatedAt,
	)
	sc := security.FromContext(r.Context())
	if err == pgx.ErrNoRows {
		s.Auditor.Record(sc, security.EventInput{Action: "auth.login.failed", Severity: "low", Decision: "deny", Metadata: map[string]any{"reason": "unknown-email"}})
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid credentials", "UNAUTHORIZED")
		return
	}
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	if u.IsBot {
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid credentials", "UNAUTHORIZED")
		return
	}
	u, err = restoreExpiredStatus(r.Context(), s.Pool, u)
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	if u.AccountStatus != "active" {
		msg, code := inactiveAccountFailure(u.AccountStatus)
		s.Auditor.Record(sc, security.EventInput{Action: "auth.login.inactive", Severity: "medium", Decision: "deny", Metadata: map[string]any{"accountStatus": u.AccountStatus}})
		httpapi.Fail(w, http.StatusForbidden, msg, code)
		return
	}

	if !s.acquireBcrypt() {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Authentication service busy, please retry shortly", "AUTH_BUSY")
		return
	}
	cmpErr := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password))
	s.releaseBcrypt()
	if cmpErr != nil {
		s.Auditor.Record(sc, security.EventInput{Action: "auth.login.failed", Severity: "low", Decision: "deny", Metadata: map[string]any{"reason": "bad-password", "userId": u.ID}})
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid credentials", "UNAUTHORIZED")
		return
	}

	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId" = $1 AND "expiresAt" <= now()`, u.ID)
	accessTok, refreshTok, err := s.issueTokens(r.Context(), s.poolExec(), u, sc, "")
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to issue tokens", "INTERNAL_SERVER_ERROR")
		return
	}
	SetAuthCookies(w, s.Cfg, accessTok, refreshTok)
	s.Auditor.Record(sc, security.EventInput{Action: "auth.login.success", Severity: "low", Decision: "allow", Metadata: map[string]any{"userId": u.ID}})
	httpapi.OK(w, map[string]any{
		"token":        accessTok,
		"refreshToken": refreshTok,
		"user":         SerializeUser(u, s.Hooks.UserPresence),
	})
}

func (s *Service) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = httpapi.DecodeJSON(r, &body)
	refreshTok := strField(body, "refreshToken")
	if refreshTok == "" {
		refreshTok = httpapi.ReadCookie(r, "morneven_refresh_token")
	}
	sc := security.FromContext(r.Context())
	userID, sid, err := ParseRefreshToken(s.Cfg.JWTRefreshSecret, refreshTok)
	if err != nil {
		s.Auditor.Record(sc, security.EventInput{Action: "auth.refresh.invalid", Severity: "medium", Decision: "deny"})
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid refresh token", "UNAUTHORIZED")
		return
	}

	rejectReuse := func() {
		if s.Policy.Features.ActiveDefense {
			_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId" = $1`, userID)
			RevokeSecuritySessions(r.Context(), s.Pool, s.Policy, s.Hooks, userID, "", "Refresh token reuse or invalid refresh token")
		}
		s.Auditor.Record(sc, security.EventInput{Action: "auth.refresh.reuse-or-invalid", Severity: "high", Decision: "deny", Metadata: map[string]any{"userId": userID, "sessionId": sid}})
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid refresh token", "UNAUTHORIZED")
	}

	tokHash := HashRefreshToken(refreshTok)
	var storedUserID string
	var storedSessionID *string
	var expiresAt time.Time
	err = s.Pool.QueryRow(r.Context(), `SELECT "userId", "sessionId", "expiresAt" FROM "RefreshToken" WHERE "token" = $1`, tokHash).Scan(&storedUserID, &storedSessionID, &expiresAt)
	if err != nil || storedUserID != userID || !time.Now().Before(expiresAt) {
		rejectReuse()
		return
	}

	u, err := s.loadUserByID(r.Context(), userID)
	if err != nil || u.IsBot {
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid refresh token", "UNAUTHORIZED")
		return
	}
	u, err = restoreExpiredStatus(r.Context(), s.Pool, u)
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	if u.AccountStatus != "active" {
		_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId" = $1`, u.ID)
		msg, code := inactiveAccountFailure(u.AccountStatus)
		httpapi.Fail(w, http.StatusForbidden, msg, code)
		return
	}

	useSID := sid
	if storedSessionID != nil && *storedSessionID != "" {
		useSID = *storedSessionID
	}
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	tag, err := tx.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "token" = $1 AND "userId" = $2 AND "expiresAt" > now()`, tokHash, u.ID)
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	if tag.RowsAffected() != 1 {
		rejectReuse()
		return
	}
	newAccess, newRefresh, err := s.issueTokens(r.Context(), txExec(tx), u, sc, useSID)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to rotate tokens", "INTERNAL_SERVER_ERROR")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	SetAuthCookies(w, s.Cfg, newAccess, newRefresh)
	httpapi.OK(w, map[string]any{"token": newAccess, "refreshToken": newRefresh})
}

func (s *Service) handleCreateWardSession(w http.ResponseWriter, r *http.Request) {
	u := UserFromContext(r.Context())
	if u == nil || u.ID == "guest" || u.SessionID == "" {
		httpapi.Fail(w, http.StatusConflict, "This session cannot be followed", "SESSION_NOT_TRACKED")
		return
	}
	tok, err := SignWardSession(s.Cfg.JWTAccessSecret, u.ID, u.SessionID)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to sign ward session", "INTERNAL_SERVER_ERROR")
		return
	}
	httpapi.OK(w, map[string]any{"token": tok})
}

func (s *Service) handleGetWardSession(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	userID, sid, ok := VerifyWardSession(s.Cfg.JWTAccessSecret, raw)
	if !ok {
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid token", "UNAUTHORIZED")
		return
	}
	var revokedAt *time.Time
	var sessUserID, username, status string
	var isBot bool
	err := s.Pool.QueryRow(r.Context(), `
		SELECT s."revokedAt", s."userId", u."username", u."accountStatus"::text, u."isBot"
		FROM "SecuritySession" s JOIN "User" u ON u."id" = s."userId"
		WHERE s."id" = $1`, sid).Scan(&revokedAt, &sessUserID, &username, &status, &isBot)
	if err != nil || revokedAt != nil || sessUserID != userID || isBot {
		httpapi.Fail(w, http.StatusUnauthorized, "Session ended", "UNAUTHORIZED")
		return
	}
	if status != "active" {
		msg, code := inactiveAccountFailure(status)
		httpapi.Fail(w, http.StatusForbidden, msg, code)
		return
	}
	httpapi.OK(w, map[string]any{"id": userID, "username": username, "accountStatus": status, "sessionId": sid})
}

func (s *Service) handleDeleteWardSession(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	userID, sid, ok := VerifyWardSession(s.Cfg.JWTAccessSecret, raw)
	if !ok {
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid token", "UNAUTHORIZED")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId" = $1 AND "sessionId" = $2`, userID, sid)
	RevokeSecuritySessions(r.Context(), s.Pool, s.Policy, s.Hooks, userID, sid, "Signed out in WARD")
	httpapi.OK(w, map[string]any{"loggedOut": true})
}

func (s *Service) handleWardWebsite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refreshToken"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.RefreshToken) < 10 {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	var storedUserID string
	var storedSessionID *string
	var expiresAt time.Time
	err := s.Pool.QueryRow(r.Context(), `SELECT "userId", "sessionId", "expiresAt" FROM "RefreshToken" WHERE "token" = $1`, HashRefreshToken(body.RefreshToken)).Scan(&storedUserID, &storedSessionID, &expiresAt)
	if err != nil || storedSessionID == nil || *storedSessionID == "" || !time.Now().Before(expiresAt) {
		httpapi.Fail(w, http.StatusUnauthorized, "Session ended", "UNAUTHORIZED")
		return
	}
	var revokedAt *time.Time
	var sessUserID string
	err = s.Pool.QueryRow(r.Context(), `SELECT "revokedAt", "userId" FROM "SecuritySession" WHERE "id" = $1`, *storedSessionID).Scan(&revokedAt, &sessUserID)
	if err != nil || revokedAt != nil || sessUserID != storedUserID {
		httpapi.Fail(w, http.StatusUnauthorized, "Session ended", "UNAUTHORIZED")
		return
	}
	u, err := s.loadUserByID(r.Context(), storedUserID)
	if err != nil || u.IsBot {
		httpapi.Fail(w, http.StatusUnauthorized, "Session ended", "UNAUTHORIZED")
		return
	}
	if u.AccountStatus != "active" {
		msg, code := inactiveAccountFailure(u.AccountStatus)
		httpapi.Fail(w, http.StatusForbidden, msg, code)
		return
	}
	accessTok, refreshTok, err := s.issueTokens(r.Context(), s.poolExec(), u, security.FromContext(r.Context()), *storedSessionID)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to issue tokens", "INTERNAL_SERVER_ERROR")
		return
	}
	httpapi.OK(w, map[string]any{
		"token":        accessTok,
		"refreshToken": refreshTok,
		"user":         SerializeUser(u, s.Hooks.UserPresence),
	})
}

func (s *Service) handleGuest(w http.ResponseWriter, r *http.Request) {
	guest := AuthUser{ID: "guest", Username: "guest", Role: "guest", Level: 0, Track: "executive"}
	tok, err := SignAccessToken(s.Cfg.JWTAccessSecret, guest, 15*time.Minute)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to issue guest token", "INTERNAL_SERVER_ERROR")
		return
	}
	httpapi.OK(w, map[string]any{
		"token":        tok,
		"refreshToken": nil,
		"user": map[string]any{
			"id": "guest", "username": "guest", "email": nil, "role": "guest", "status": "active", "level": 0, "track": "executive",
		},
	})
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	u := UserFromContext(r.Context())
	if u != nil && u.ID != "guest" {
		_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId" = $1`, u.ID)
		RevokeSecuritySessions(r.Context(), s.Pool, s.Policy, s.Hooks, u.ID, "", "User logout")
	}
	ClearAuthCookies(w, s.Cfg)
	httpapi.OK(w, map[string]any{"loggedOut": true})
}

func (s *Service) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = httpapi.DecodeJSON(r, &body)
	if !s.checkTurnstile(w, r, body) {
		return
	}
	httpapi.Fail(w, http.StatusGone, "Request an administrator review from Forgot password.", "ADMIN_REVIEW_REQUIRED")
}

func (s *Service) handlePasswordResetRequest(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	if !s.checkTurnstile(w, r, body) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(strField(body, "email")))
	username := strings.TrimSpace(strField(body, "username"))
	newPass := strField(body, "newPassword")
	confirm := strField(body, "confirmPassword")
	proof := strings.TrimSpace(strField(body, "identityProof"))
	if !validEmail(email) || len(username) < 3 || len(newPass) < 12 || newPass != confirm || len(proof) < 12 {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	acceptedMsg := "If the submitted account details are valid, the reset request has been queued for review."
	var userID, realUsername, status string
	var isBot bool
	err := s.Pool.QueryRow(r.Context(), `SELECT "id","username","accountStatus"::text,"isBot" FROM "User" WHERE lower("email") = lower($1) AND lower("username") = lower($2) LIMIT 1`, email, username).Scan(&userID, &realUsername, &status, &isBot)
	if err != nil || isBot || status == "deleted" {
		httpapi.OKMessage(w, http.StatusAccepted, map[string]any{"accepted": true, "status": "pending"}, acceptedMsg)
		return
	}
	cutoff := time.Now().Add(-48 * time.Hour)
	var openID string
	if s.Pool.QueryRow(r.Context(), `SELECT "id" FROM "PasswordResetRequest" WHERE "targetUserId" = $1 AND "createdAt" >= $2 AND "status" IN ('pending','approved') LIMIT 1`, userID, cutoff).Scan(&openID) == nil {
		httpapi.OKMessage(w, http.StatusAccepted, map[string]any{"accepted": true, "status": "pending"}, acceptedMsg)
		return
	}
	if !s.acquireBcrypt() {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Authentication service busy, please retry shortly", "AUTH_BUSY")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPass), 12)
	s.releaseBcrypt()
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to hash password", "INTERNAL_SERVER_ERROR")
		return
	}
	reqID := uuid.NewString()
	var createdAt, updatedAt time.Time
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO "PasswordResetRequest" ("id","targetUserId","email","username","identityProof","newPasswordHash","status","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4,$5,$6,'pending',now(),now()) RETURNING "createdAt","updatedAt"`,
		reqID, userID, email, realUsername, proof, string(hash),
	).Scan(&createdAt, &updatedAt)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to create reset request", "INTERNAL_SERVER_ERROR")
		return
	}
	_ = security.WriteAudit(r.Context(), s.Pool, realUsername, "auth.password-reset.request", "PasswordResetRequest", reqID, nil)
	if s.Hooks.Notify != nil {
		rows, nErr := s.Pool.Query(r.Context(), `SELECT "username" FROM "User" WHERE "level" >= 7 AND "accountStatus" = 'active' AND "role" IN ('author','admin','security')`)
		if nErr == nil {
			for rows.Next() {
				var rev string
				if rows.Scan(&rev) == nil {
					go s.Hooks.Notify(context.Background(), "warning", "Password reset request submitted", realUsername+" submitted a password reset request for manual review.", rev, "system", "/settings")
				}
			}
			rows.Close()
		}
	}
	httpapi.OKStatus(w, http.StatusCreated, map[string]any{
		"id":            reqID,
		"email":         email,
		"username":      realUsername,
		"identityProof": proof,
		"status":        "pending",
		"createdAt":     httpapi.FormatISO(createdAt),
		"updatedAt":     httpapi.FormatISO(updatedAt),
	})
}

func (s *Service) handleListResetRequests(w http.ResponseWriter, r *http.Request) {
	p := httpapi.ParsePagination(r, 6, 50)
	var total, pending, completed, clearable int
	_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*), COUNT(*) FILTER (WHERE "status"='pending'), COUNT(*) FILTER (WHERE "status"='completed'), COUNT(*) FILTER (WHERE "status" IN ('rejected','completed')) FROM "PasswordResetRequest"`).Scan(&total, &pending, &completed, &clearable)
	rows, err := s.Pool.Query(r.Context(), `
		SELECT "id","email","username","identityProof","status","reviewNote","createdAt","updatedAt","reviewedAt","completedAt"
		FROM "PasswordResetRequest"
		ORDER BY "status" ASC, "createdAt" DESC
		LIMIT $1 OFFSET $2`, p.Take, p.Skip)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to list reset requests", "INTERNAL_SERVER_ERROR")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, email, username, proof, status string
		var reviewNote *string
		var createdAt, updatedAt time.Time
		var reviewedAt, completedAt *time.Time
		if rows.Scan(&id, &email, &username, &proof, &status, &reviewNote, &createdAt, &updatedAt, &reviewedAt, &completedAt) == nil {
			item := map[string]any{
				"id": id, "email": email, "username": username, "identityProof": proof, "status": status,
				"createdAt": httpapi.FormatISO(createdAt), "updatedAt": httpapi.FormatISO(updatedAt),
			}
			if reviewNote != nil {
				item["reviewNote"] = *reviewNote
			}
			if reviewedAt != nil {
				item["reviewedAt"] = httpapi.FormatISO(*reviewedAt)
			}
			if completedAt != nil {
				item["completedAt"] = httpapi.FormatISO(*completedAt)
			}
			items = append(items, item)
		}
	}
	resp := httpapi.Paginated(items, p.Page, p.PageSize, total)
	resp["summary"] = map[string]any{"total": total, "pending": pending, "completed": completed, "clearable": clearable}
	httpapi.OK(w, resp)
}

func (s *Service) handleClearResetHistory(w http.ResponseWriter, r *http.Request) {
	tag, err := s.Pool.Exec(r.Context(), `DELETE FROM "PasswordResetRequest" WHERE "status" IN ('rejected','completed')`)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to clear reset history", "INTERNAL_SERVER_ERROR")
		return
	}
	u := UserFromContext(r.Context())
	_ = security.WriteAudit(r.Context(), s.Pool, u.Username, "auth.password-reset.history.clear", "PasswordResetRequest", "", map[string]any{"count": tag.RowsAffected()})
	httpapi.OK(w, map[string]any{"deleted": tag.RowsAffected()})
}

func (s *Service) handleReviewResetRequest(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Status     string `json:"status"`
		ReviewNote string `json:"reviewNote"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || (body.Status != "approved" && body.Status != "rejected") {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	cutoff := time.Now().Add(-48 * time.Hour)
	var curStatus, targetUsername, email, proof string
	var createdAt time.Time
	err := s.Pool.QueryRow(r.Context(), `SELECT "status","username","email","identityProof","createdAt" FROM "PasswordResetRequest" WHERE "id" = $1`, id).Scan(&curStatus, &targetUsername, &email, &proof, &createdAt)
	if err == pgx.ErrNoRows {
		httpapi.Fail(w, http.StatusNotFound, "Password reset request not found", "NOT_FOUND")
		return
	}
	if createdAt.Before(cutoff) {
		httpapi.Fail(w, http.StatusGone, "Request expired", "EXPIRED")
		return
	}
	if curStatus != "pending" {
		httpapi.Fail(w, http.StatusConflict, "Password reset request is already reviewed", "CONFLICT")
		return
	}
	u := UserFromContext(r.Context())
	var note any
	if t := strings.TrimSpace(body.ReviewNote); t != "" {
		note = t
	}
	var updatedAt, reviewedAt time.Time
	err = s.Pool.QueryRow(r.Context(), `
		UPDATE "PasswordResetRequest"
		SET "status" = $2, "reviewNote" = $3, "reviewedById" = $4, "reviewedAt" = now(), "updatedAt" = now()
		WHERE "id" = $1 AND "status" = 'pending' AND "createdAt" >= $5
		RETURNING "updatedAt", "reviewedAt"`,
		id, body.Status, note, u.ID, cutoff,
	).Scan(&updatedAt, &reviewedAt)
	if err != nil {
		httpapi.Fail(w, http.StatusConflict, "Password reset request is already reviewed", "CONFLICT")
		return
	}
	_ = security.WriteAudit(r.Context(), s.Pool, u.Username, "auth.password-reset.review", "PasswordResetRequest", id, map[string]any{"status": body.Status})
	if s.Hooks.Notify != nil {
		kind, title, msg := "warning", "Password reset request rejected", strings.TrimSpace(body.ReviewNote)
		if msg == "" {
			msg = "Your password reset request was rejected."
		}
		if body.Status == "approved" {
			kind, title, msg = "system", "Password reset request approved", "Your password reset request has been approved. Open credential confirmation to activate the new password."
		}
		go s.Hooks.Notify(context.Background(), kind, title, msg, targetUsername, u.Username, "/auth/password-reset/confirm")
	}
	out := map[string]any{
		"id": id, "email": email, "username": targetUsername, "identityProof": proof, "status": body.Status,
		"createdAt": httpapi.FormatISO(createdAt), "updatedAt": httpapi.FormatISO(updatedAt), "reviewedAt": httpapi.FormatISO(reviewedAt),
	}
	if note != nil {
		out["reviewNote"] = note
	}
	httpapi.OK(w, out)
}

func (s *Service) handleConfirmResetRequest(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := httpapi.DecodeJSON(r, &body); err != nil {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	email := strings.ToLower(strings.TrimSpace(strField(body, "email")))
	username := strings.TrimSpace(strField(body, "username"))
	newPass := strField(body, "newPassword")
	if !validEmail(email) || len(username) < 3 || len(newPass) < 12 || newPass != strField(body, "confirmPassword") {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	cutoff := time.Now().Add(-48 * time.Hour)
	var reqID, targetUserID, reqUsername, newHash string
	err := s.Pool.QueryRow(r.Context(), `
		SELECT "id","targetUserId","username","newPasswordHash"
		FROM "PasswordResetRequest"
		WHERE "email" = $1 AND lower("username") = lower($2) AND "createdAt" >= $3 AND "status" = 'approved'
		ORDER BY "reviewedAt" DESC LIMIT 1`,
		email, username, cutoff,
	).Scan(&reqID, &targetUserID, &reqUsername, &newHash)
	if err != nil {
		httpapi.Fail(w, http.StatusNotFound, "No approved password reset request found", "NOT_FOUND")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(newHash), []byte(newPass)) != nil {
		httpapi.Fail(w, http.StatusForbidden, "Submitted credentials do not match the approved request", "FORBIDDEN")
		return
	}
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	tag, err := tx.Exec(r.Context(), `UPDATE "PasswordResetRequest" SET "status"='completed', "completedAt"=now(), "updatedAt"=now() WHERE "id"=$1 AND "status"='approved' AND "createdAt">=$2`, reqID, cutoff)
	if err != nil || tag.RowsAffected() != 1 {
		httpapi.Fail(w, http.StatusConflict, "Request expired or already processed", "CONFLICT")
		return
	}
	_, _ = tx.Exec(r.Context(), `UPDATE "User" SET "passwordHash"=$2, "updatedAt"=now() WHERE "id"=$1`, targetUserID, newHash)
	_, _ = tx.Exec(r.Context(), `UPDATE "PasswordResetRequest" SET "status"='rejected', "updatedAt"=now() WHERE "targetUserId"=$1 AND "status" IN ('pending','approved')`, targetUserID)
	_, _ = tx.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId"=$1`, targetUserID)
	_, _ = tx.Exec(r.Context(), `UPDATE "SecuritySession" SET "revokedAt"=now(), "revokeReason"='Password reset confirmed' WHERE "userId"=$1 AND "revokedAt" IS NULL`, targetUserID)
	_ = security.WriteAudit(r.Context(), tx, reqUsername, "auth.password-reset.confirm", "PasswordResetRequest", reqID, nil)
	if err := tx.Commit(r.Context()); err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	httpapi.OK(w, map[string]any{"confirmed": true})
}

func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || body.CurrentPassword == "" || len(body.NewPassword) < 12 || len(body.NewPassword) > 128 {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	au := UserFromContext(r.Context())
	u, err := s.loadUserByID(r.Context(), au.ID)
	if err != nil {
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid user", "UNAUTHORIZED")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(body.CurrentPassword)) != nil {
		httpapi.Fail(w, http.StatusForbidden, "Current password is invalid", "FORBIDDEN")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), 12)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to hash password", "INTERNAL_SERVER_ERROR")
		return
	}
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	_, _ = tx.Exec(r.Context(), `UPDATE "User" SET "passwordHash"=$2, "updatedAt"=now() WHERE "id"=$1 AND "passwordHash"=$3`, u.ID, string(hash), u.PasswordHash)
	_, _ = tx.Exec(r.Context(), `UPDATE "PasswordResetRequest" SET "status"='rejected', "updatedAt"=now() WHERE "targetUserId"=$1 AND "status" IN ('pending','approved')`, u.ID)
	_ = tx.Commit(r.Context())
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId"=$1`, u.ID)
	RevokeSecuritySessions(r.Context(), s.Pool, s.Policy, s.Hooks, u.ID, "", "Password changed")
	httpapi.OK(w, map[string]any{"changed": true})
}

func (s *Service) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := httpapi.DecodeJSON(r, &body); err != nil || body.Password == "" {
		httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
		return
	}
	au := UserFromContext(r.Context())
	u, err := s.loadUserByID(r.Context(), au.ID)
	if err != nil {
		httpapi.Fail(w, http.StatusUnauthorized, "Invalid user", "UNAUTHORIZED")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(body.Password)) != nil {
		httpapi.Fail(w, http.StatusForbidden, "Password confirmation failed", "FORBIDDEN")
		return
	}
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	_, err = tx.Exec(r.Context(), `
		UPDATE "User" SET "accountStatus"='deleted', "statusReason"='Self-deleted account', "statusChangedAt"=now(), "statusExpiresAt"=NULL, "updatedAt"=now()
		WHERE "id"=$1`, u.ID)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to delete account", "INTERNAL_SERVER_ERROR")
		return
	}
	_, _ = tx.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId"=$1`, u.ID)
	_, _ = tx.Exec(r.Context(), `UPDATE "SecuritySession" SET "revokedAt"=now(), "revokeReason"='Account deleted' WHERE "userId"=$1 AND "revokedAt" IS NULL`, u.ID)
	_ = security.WriteAudit(r.Context(), tx, u.Username, "auth.delete-account", "User", u.ID, nil)
	if err := tx.Commit(r.Context()); err != nil {
		httpapi.Fail(w, http.StatusServiceUnavailable, "Service temporarily unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	u.AccountStatus = "deleted"
	reason := "Self-deleted account"
	u.StatusReason = &reason
	httpapi.OK(w, map[string]any{"deleted": true, "user": SerializeUser(u, s.Hooks.UserPresence)})
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}
