package personnel

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

func canModerateAccount(actor *auth.AuthUser, targetRole string, targetLevel int) bool {
	if actor == nil || actor.Level < 6 {
		return false
	}
	if actor.Level >= 7 && (actor.Role == "author" || actor.Role == "security") {
		return true
	}
	if targetLevel >= 7 && (targetRole == "author" || targetRole == "security") {
		return false
	}
	if actor.Level == 6 && targetLevel >= 6 {
		return false
	}
	return true
}

func resolveRole(level int, reqRole string) string {
	if level <= 0 {
		return "guest"
	}
	if reqRole == "security" {
		return "security"
	}
	if level >= 7 {
		if reqRole == "author" {
			return "author"
		}
		return "admin"
	}
	return "personel"
}

func Router(pool *pgxpool.Pool, authSvc *auth.Service, presenceFn func(string) (bool, string)) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u.Level < 4 {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		conds := []string{`NOT ("accountStatus"='deleted' AND "email" LIKE '%@deleted.invalid')`}
		args := []any{}
		if tr := strings.TrimSpace(r.URL.Query().Get("track")); tr != "" {
			args = append(args, tr)
			conds = append(conds, `"track"=$`+strconv.Itoa(len(args))+`::"Track"`)
		}
		if lv := strings.TrimSpace(r.URL.Query().Get("level")); lv != "" {
			if n, err := strconv.Atoi(lv); err == nil {
				args = append(args, n)
				conds = append(conds, `"level"=$`+strconv.Itoa(len(args)))
			}
		}
		if st := strings.TrimSpace(r.URL.Query().Get("status")); st != "" {
			args = append(args, st)
			conds = append(conds, `"accountStatus"=$`+strconv.Itoa(len(args))+`::"AccountStatus"`)
		}
		if q := httpapi.SearchQuery(r); q != "" {
			args = append(args, "%"+q+"%")
			pi := strconv.Itoa(len(args))
			conds = append(conds, `("username" ILIKE $`+pi+` OR "email" ILIKE $`+pi+` OR COALESCE("note",'') ILIKE $`+pi+`)`)
		}
		rows, err := pool.Query(r.Context(), `
			SELECT "id","username","email","isBot","role"::text,"accountStatus"::text,"level","track"::text,"note","statusReason","statusExpiresAt","updatedAt"
			FROM "User" WHERE `+strings.Join(conds, " AND ")+` ORDER BY "level" DESC, "username" ASC`, args...)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load personnel", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var row auth.UserRow
			if rows.Scan(&row.ID, &row.Username, &row.Email, &row.IsBot, &row.Role, &row.AccountStatus, &row.Level, &row.Track, &row.Note, &row.StatusReason, &row.StatusExpiresAt, &row.UpdatedAt) == nil {
				items = append(items, auth.SerializeUser(row, presenceFn))
			}
		}
		httpapi.OK(w, items)
	})

	r.Get("/lookup", func(w http.ResponseWriter, r *http.Request) {
		raw := r.URL.Query().Get("usernames")
		names := []string{}
		seen := map[string]bool{}
		for _, p := range strings.Split(raw, ",") {
			n := strings.TrimSpace(p)
			if n != "" && !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				names = append(names, strings.ToLower(n))
			}
		}
		if len(names) == 0 {
			httpapi.OK(w, []any{})
			return
		}
		rows, err := pool.Query(r.Context(), `
			SELECT "id","username","email","isBot","role"::text,"accountStatus"::text,"level","track"::text,"note","statusReason","statusExpiresAt","updatedAt"
			FROM "User" WHERE lower("username") = ANY($1)`, names)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var row auth.UserRow
			if rows.Scan(&row.ID, &row.Username, &row.Email, &row.IsBot, &row.Role, &row.AccountStatus, &row.Level, &row.Track, &row.Note, &row.StatusReason, &row.StatusExpiresAt, &row.UpdatedAt) == nil {
				out = append(out, auth.SerializeUser(row, presenceFn))
			}
		}
		httpapi.OK(w, out)
	})

	r.Post("/presence/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"online": true, "lastSeenAt": httpapi.FormatISO(time.Now().UTC())})
	})

	r.Get("/reports/mine", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		httpapi.OK(w, loadReports(r, pool, presenceFn, `WHERE r."reporterId"=$1`, u.ID))
	})

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level >= 6 })).Get("/reports", func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, loadReports(r, pool, presenceFn, ``))
	})

	r.Post("/reports", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u.Level < 1 {
			httpapi.Fail(w, http.StatusForbidden, "Personnel access required", "FORBIDDEN")
			return
		}
		var body struct {
			Target   string `json:"target"`
			TargetID string `json:"targetId"`
			Category string `json:"category"`
			Details  string `json:"details"`
			Reason   string `json:"reason"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		targetRef := strings.TrimSpace(body.Target)
		if targetRef == "" {
			targetRef = strings.TrimSpace(body.TargetID)
		}
		details := strings.TrimSpace(body.Details)
		if details == "" {
			details = strings.TrimSpace(body.Reason)
		}
		if targetRef == "" || len(details) < 10 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		if body.Category == "" {
			body.Category = "conduct"
		}
		var targetID, targetRole, targetStatus string
		if pool.QueryRow(r.Context(), `SELECT "id","role"::text,"accountStatus"::text FROM "User" WHERE "id"=$1 OR lower("username")=lower($1) OR lower("email")=lower($1) LIMIT 1`, targetRef).Scan(&targetID, &targetRole, &targetStatus) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Target personnel not found", "NOT_FOUND")
			return
		}
		if targetID == u.ID {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "You cannot report yourself", "VALIDATION_ERROR")
			return
		}
		if targetRole == "author" || targetRole == "security" {
			httpapi.Fail(w, http.StatusForbidden, "Privileged accounts are outside personnel moderation scope", "FORBIDDEN")
			return
		}
		if targetStatus == "deleted" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Deleted accounts cannot be reported", "VALIDATION_ERROR")
			return
		}
		id := uuid.NewString()
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "PersonnelReport" ("id","reporterId","targetUserId","category","details","status","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,$5,'open',now(),now())`, id, u.ID, targetID, body.Category, details)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to submit report", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "category": body.Category, "details": details, "status": "open"})
	})

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level >= 6 })).Post("/reports/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Status         string `json:"status"`
			ResolutionNote string `json:"resolutionNote"`
			Action         string `json:"action"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || (body.Status != "confirmed" && body.Status != "dismissed") {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		if body.Action == "" {
			body.Action = "none"
		}
		var targetID, curStatus string
		if pool.QueryRow(r.Context(), `SELECT "targetUserId","status" FROM "PersonnelReport" WHERE "id"=$1`, id).Scan(&targetID, &curStatus) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Report not found", "NOT_FOUND")
			return
		}
		if curStatus != "open" {
			httpapi.Fail(w, http.StatusConflict, "Report already resolved", "CONFLICT")
			return
		}
		_, err := pool.Exec(r.Context(), `
			UPDATE "PersonnelReport" SET "status"=$2,"resolutionAction"=$3,"resolutionNote"=$4,"resolvedById"=$5,"resolvedAt"=now(),"updatedAt"=now()
			WHERE "id"=$1`, id, body.Status, body.Action, body.ResolutionNote, u.ID)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to resolve report", "INTERNAL_SERVER_ERROR")
			return
		}
		if body.Status == "confirmed" && (body.Action == "suspend" || body.Action == "ban") {
			st := "suspended"
			if body.Action == "ban" {
				st = "banned"
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "accountStatus"=$2::"AccountStatus","statusReason"=$3,"statusChangedAt"=now(),"updatedAt"=now() WHERE "id"=$1`, targetID, st, body.ResolutionNote)
		}
		_ = security.WriteAudit(r.Context(), pool, u.Username, "personnel.report.resolve", "PersonnelReport", id, body)
		httpapi.OK(w, map[string]any{"id": id, "status": body.Status, "resolutionAction": body.Action})
	})

	r.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		if u.Level < 4 && u.ID != id {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		var row auth.UserRow
		err := pool.QueryRow(r.Context(), `
			SELECT "id","username","email","isBot","role"::text,"accountStatus"::text,"level","track"::text,"note","statusReason","statusExpiresAt","updatedAt"
			FROM "User" WHERE "id"=$1`, id).
			Scan(&row.ID, &row.Username, &row.Email, &row.IsBot, &row.Role, &row.AccountStatus, &row.Level, &row.Track, &row.Note, &row.StatusReason, &row.StatusExpiresAt, &row.UpdatedAt)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Personnel not found", "NOT_FOUND")
			return
		}
		httpapi.OK(w, auth.SerializeUser(row, presenceFn))
	})

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level >= 6 })).Post("/", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var body struct {
			Username string  `json:"username"`
			Email    string  `json:"email"`
			Password string  `json:"password"`
			Level    int     `json:"level"`
			Track    string  `json:"track"`
			Role     string  `json:"role"`
			Note     *string `json:"note"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.Username) < 3 || !strings.Contains(body.Email, "@") || len(body.Password) < 12 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		if body.Level == 0 {
			body.Level = 1
		}
		if body.Track == "" {
			body.Track = "executive"
		}
		if body.Level >= 7 && u.Level < 7 {
			httpapi.Fail(w, http.StatusForbidden, "Only PL7 can create PL7 users", "FORBIDDEN")
			return
		}
		role := resolveRole(body.Level, body.Role)
		hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), 12)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Hash failed", "INTERNAL_SERVER_ERROR")
			return
		}
		id := uuid.NewString()
		_, err = pool.Exec(r.Context(), `
			INSERT INTO "User" ("id","username","email","passwordHash","isBot","role","accountStatus","level","track","note","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,false,$5::"Role",'active',$6,$7::"Track",$8,now(),now())`,
			id, body.Username, strings.ToLower(body.Email), string(hash), role, body.Level, body.Track, body.Note)
		if err != nil {
			httpapi.Fail(w, http.StatusConflict, "User already exists", "CONFLICT")
			return
		}
		_ = security.WriteAudit(r.Context(), pool, u.Username, "personnel.create", "User", id, nil)
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "username": body.Username, "email": body.Email, "role": role, "level": body.Level, "track": body.Track, "status": "active"})
	})

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level >= 6 })).Post("/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Status         string `json:"status"`
			Reason         string `json:"reason"`
			DurationMode   string `json:"durationMode"`
			DurationAmount int    `json:"durationAmount"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || (body.Status != "active" && body.Status != "suspended" && body.Status != "banned") || len(strings.TrimSpace(body.Reason)) < 3 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		var tRole string
		var tLevel int
		if pool.QueryRow(r.Context(), `SELECT "role"::text,"level" FROM "User" WHERE "id"=$1`, id).Scan(&tRole, &tLevel) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Personnel not found", "NOT_FOUND")
			return
		}
		if !canModerateAccount(u, tRole, tLevel) {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		var expires *time.Time
		if body.Status != "active" && body.DurationAmount > 0 {
			var d time.Duration
			switch body.DurationMode {
			case "minutes":
				d = time.Duration(body.DurationAmount) * time.Minute
			case "hours":
				d = time.Duration(body.DurationAmount) * time.Hour
			case "days":
				d = time.Duration(body.DurationAmount) * 24 * time.Hour
			}
			if d > 0 {
				t := time.Now().UTC().Add(d)
				expires = &t
			}
		}
		_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "accountStatus"=$2::"AccountStatus","statusReason"=$3,"statusChangedAt"=now(),"statusExpiresAt"=$4,"updatedAt"=now() WHERE "id"=$1`, id, body.Status, body.Reason, expires)
		if body.Status != "active" {
			_, _ = pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId"=$1`, id)
		}
		_ = security.WriteAudit(r.Context(), pool, u.Username, "personnel.status.update", "User", id, body)
		httpapi.OK(w, map[string]any{"id": id, "status": body.Status})
	})

	updateHandler := func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		if u.Level < 5 {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		var body struct {
			Email *string `json:"email"`
			Level *int    `json:"level"`
			Track *string `json:"track"`
			Role  *string `json:"role"`
			Note  *string `json:"note"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid JSON", "VALIDATION_ERROR")
			return
		}
		if body.Level != nil {
			if *body.Level >= 7 && u.Level < 7 {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "level"=$2,"updatedAt"=now() WHERE "id"=$1`, id, *body.Level)
		}
		if body.Email != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "email"=$2,"updatedAt"=now() WHERE "id"=$1`, id, strings.ToLower(*body.Email))
		}
		if body.Track != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "track"=$2::"Track","updatedAt"=now() WHERE "id"=$1`, id, *body.Track)
		}
		if body.Role != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "role"=$2::"Role","updatedAt"=now() WHERE "id"=$1`, id, *body.Role)
		}
		if body.Note != nil {
			_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "note"=$2,"updatedAt"=now() WHERE "id"=$1`, id, *body.Note)
		}
		_ = security.WriteAudit(r.Context(), pool, u.Username, "personnel.update", "User", id, body)
		httpapi.OK(w, map[string]any{"id": id, "updated": true})
	}
	r.Patch("/{id}", updateHandler)
	r.Put("/{id}", updateHandler)

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level >= 6 })).Patch("/bulk", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var body struct {
			IDs   []string `json:"ids"`
			Patch struct {
				Level *int    `json:"level"`
				Track *string `json:"track"`
				Note  *string `json:"note"`
			} `json:"patch"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.IDs) == 0 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		updated := []map[string]any{}
		for _, id := range body.IDs {
			if id == u.ID {
				continue
			}
			if body.Patch.Level != nil && (*body.Patch.Level < 7 || u.Level >= 7) {
				_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "level"=$2,"updatedAt"=now() WHERE "id"=$1`, id, *body.Patch.Level)
			}
			if body.Patch.Track != nil {
				_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "track"=$2::"Track","updatedAt"=now() WHERE "id"=$1`, id, *body.Patch.Track)
			}
			if body.Patch.Note != nil {
				_, _ = pool.Exec(r.Context(), `UPDATE "User" SET "note"=$2,"updatedAt"=now() WHERE "id"=$1`, id, *body.Patch.Note)
			}
			updated = append(updated, map[string]any{"id": id})
		}
		httpapi.OK(w, updated)
	})

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level >= 7 })).Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		_, err := pool.Exec(r.Context(), `UPDATE "User" SET "accountStatus"='deleted',"statusReason"='Deleted by personnel management',"statusChangedAt"=now(),"updatedAt"=now() WHERE "id"=$1`, id)
		if err != nil {
			httpapi.Fail(w, http.StatusNotFound, "Personnel not found", "NOT_FOUND")
			return
		}
		_, _ = pool.Exec(r.Context(), `DELETE FROM "RefreshToken" WHERE "userId"=$1`, id)
		_ = security.WriteAudit(r.Context(), pool, u.Username, "personnel.delete", "User", id, nil)
		httpapi.OK(w, map[string]any{"deleted": true})
	})

	return r
}

func loadReports(r *http.Request, pool *pgxpool.Pool, presenceFn func(string) (bool, string), whereSQL string, args ...any) []map[string]any {
	rows, err := pool.Query(r.Context(), `
		SELECT r."id",r."category",r."details",r."status",r."resolutionAction",r."resolutionNote",r."createdAt",r."updatedAt",r."resolvedAt",
		       rep."id",rep."username",tgt."id",tgt."username"
		FROM "PersonnelReport" r
		JOIN "User" rep ON rep."id"=r."reporterId"
		JOIN "User" tgt ON tgt."id"=r."targetUserId"
		`+whereSQL+` ORDER BY r."createdAt" DESC LIMIT 100`, args...)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cat, details, status, repID, repName, tgtID, tgtName string
		var resAct, resNote *string
		var cr, upd time.Time
		var resAt *time.Time
		if rows.Scan(&id, &cat, &details, &status, &resAct, &resNote, &cr, &upd, &resAt, &repID, &repName, &tgtID, &tgtName) == nil {
			out = append(out, map[string]any{
				"id": id, "category": cat, "details": details, "status": status,
				"resolutionAction": resAct, "resolutionNote": resNote,
				"createdAt": httpapi.FormatISO(cr), "updatedAt": httpapi.FormatISO(upd), "resolvedAt": httpapi.FormatISOPtr(resAt),
				"reporter": map[string]any{"id": repID, "username": repName},
				"target":   map[string]any{"id": tgtID, "username": tgtName},
			})
		}
	}
	return out
}
