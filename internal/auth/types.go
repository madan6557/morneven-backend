package auth

import (
	"context"
	"time"
)

type AuthUser struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	Role          string `json:"role"`
	AccountStatus string `json:"accountStatus"`
	Level         int    `json:"level"`
	Track         string `json:"track"`
	SessionID     string `json:"sessionId,omitempty"`
}

type UserRow struct {
	ID                    string
	Username              string
	Email                 string
	PasswordHash          string
	IsBot                 bool
	Role                  string
	AccountStatus         string
	Level                 int
	Track                 string
	Note                  *string
	StatusReason          *string
	StatusExpiresAt       *time.Time
	DisciplineStrikeCount int
	DisciplineTier        int
	UpdatedAt             time.Time
}

func NormalizeUserRole(role string, level int) string {
	if role == "author" {
		return "author"
	}
	if role == "security" {
		return "security"
	}
	if level >= 7 {
		return "admin"
	}
	if level <= 0 {
		return "guest"
	}
	if role == "guest" {
		return "guest"
	}
	return "personel"
}

func IsPL7Author(u *AuthUser) bool {
	return u != nil && u.Level >= 7 && u.Role == "author"
}

func IsPL7Admin(u *AuthUser) bool {
	return u != nil && u.Level >= 7 && u.Role == "admin"
}

func IsSecurityManager(u *AuthUser) bool {
	return u != nil && u.Role == "security"
}

func HasPL7MaintenanceAccess(u *AuthUser) bool {
	return IsPL7Author(u) || IsPL7Admin(u) || IsSecurityManager(u)
}

func CanManageSecurity(u *AuthUser) bool {
	return IsSecurityManager(u) || IsPL7Author(u) || IsPL7Admin(u)
}

func CanRunExtractionJobs(u *AuthUser) bool {
	return IsPL7Author(u)
}

func CanWriteNews(u *AuthUser) bool {
	return u != nil && (u.Level == 7 || (u.Level == 6 && u.Track == "executive"))
}

func CanWriteProjects(u *AuthUser) bool {
	return u != nil && (u.Level == 7 || (u.Level == 6 && (u.Track == "mechanic" || u.Track == "executive")))
}

func CanWriteLore(u *AuthUser, category string) bool {
	if u == nil {
		return false
	}
	if u.Level == 7 || (u.Level == 6 && u.Track == "executive") {
		return true
	}
	if u.Level != 6 {
		return false
	}
	switch category {
	case "places", "creatures":
		return u.Track == "field"
	case "technology":
		return u.Track == "mechanic"
	default:
		return false
	}
}

func CanModerateDiscussion(u *AuthUser) bool {
	return u != nil && u.Level >= 6
}

func CanWriteGallery(u *AuthUser) bool {
	return u != nil && u.Level >= 6 && u.Role != "guest"
}

func CanWriteMap(u *AuthUser) bool {
	return u != nil && (u.Level == 7 || (u.Level == 6 && u.Track == "executive"))
}

type authUserKey struct{}
type delegatedKey struct{}

func WithUser(ctx context.Context, u *AuthUser) context.Context {
	return context.WithValue(ctx, authUserKey{}, u)
}

func UserFromContext(ctx context.Context) *AuthUser {
	if ctx == nil {
		return nil
	}
	u, _ := ctx.Value(authUserKey{}).(*AuthUser)
	return u
}

func WithDelegatedUser(ctx context.Context, u *AuthUser) context.Context {
	return context.WithValue(ctx, delegatedKey{}, u)
}

func IsDelegatedBotContent(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	u, _ := ctx.Value(delegatedKey{}).(*AuthUser)
	return u != nil
}

// Hooks connects auth side-effects to later-phase modules without circular dependencies.
type Hooks struct {
	OnRegister         func(ctx context.Context, username, track string, level int)
	Notify             func(ctx context.Context, kind, title, body, recipient, sender, link string)
	RecordSiteVisit    func(u *AuthUser)
	InvalidateRealtime func(username, sessionID, reason string)
	UserPresence       func(username string) (online bool, lastSeenAt string)
}

func SerializeUser(u UserRow, presenceFn func(username string) (bool, string)) map[string]any {
	note := ""
	if u.Note != nil {
		note = *u.Note
	}
	online := false
	lastSeen := ""
	if presenceFn != nil {
		online, lastSeen = presenceFn(u.Username)
	}
	out := map[string]any{
		"id":        u.ID,
		"username":  u.Username,
		"email":     u.Email,
		"isBot":     u.IsBot,
		"role":      NormalizeUserRole(u.Role, u.Level),
		"status":    u.AccountStatus,
		"level":     u.Level,
		"track":     u.Track,
		"note":      note,
		"updatedAt": u.UpdatedAt.UTC().Format("2006-01-02"),
		"online":    online,
	}
	if u.StatusReason != nil && *u.StatusReason != "" {
		out["statusReason"] = *u.StatusReason
	}
	if u.StatusExpiresAt != nil {
		out["statusExpiresAt"] = u.StatusExpiresAt.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if lastSeen != "" {
		out["lastSeenAt"] = lastSeen
	}
	return out
}
