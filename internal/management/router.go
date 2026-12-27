package management

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/requests", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `SELECT "id","kind","requester","requesterTrack"::text,"requesterLevel","payload","reason","status","reviewer","reviewNote","createdAt","decidedAt" FROM "ManagementRequest" ORDER BY "createdAt" DESC LIMIT 100`)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load requests", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, kind, reqBy, track, reason, status string
			var lvl int
			var payloadRaw []byte
			var rev, note *string
			var cr time.Time
			var dec *time.Time
			if rows.Scan(&id, &kind, &reqBy, &track, &lvl, &payloadRaw, &reason, &status, &rev, &note, &cr, &dec) == nil {
				var payload any
				_ = json.Unmarshal(payloadRaw, &payload)
				m := map[string]any{
					"id": id, "kind": kind, "requester": reqBy, "requesterTrack": track, "requesterLevel": lvl,
					"payload": payload, "reason": reason, "status": status, "reviewer": rev, "reviewNote": note,
					"createdAt": httpapi.FormatISO(cr), "decidedAt": httpapi.FormatISOPtr(dec),
				}
				out = append(out, m)
			}
		}
		httpapi.OK(w, out)
	})

	r.Post("/requests", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		var body struct {
			Kind    string         `json:"kind"`
			Reason  string         `json:"reason"`
			Payload map[string]any `json:"payload"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Kind == "" || body.Reason == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		id := uuid.NewString()
		pJSON, _ := json.Marshal(body.Payload)
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "ManagementRequest" ("id","kind","requester","requesterTrack","requesterLevel","payload","reason","status","createdAt")
			VALUES ($1,$2,$3,$4::"Track",$5,$6,$7,'pending',now())`, id, body.Kind, u.Username, u.Track, u.Level, pJSON, body.Reason)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to create request", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{"id": id, "status": "pending"})
	})

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level >= 6 })).Post("/requests/{id}/decide", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var body struct {
			Status     string `json:"status"`
			ReviewNote string `json:"reviewNote"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || (body.Status != "approved" && body.Status != "rejected") {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		_, _ = pool.Exec(r.Context(), `UPDATE "ManagementRequest" SET "status"=$2,"reviewer"=$3,"reviewNote"=$4,"decidedAt"=now() WHERE "id"=$1`, id, body.Status, u.Username, body.ReviewNote)
		httpapi.OK(w, map[string]any{"id": id, "status": body.Status})
	})

	r.Get("/teams", func(w http.ResponseWriter, r *http.Request) {
		rows, err := pool.Query(r.Context(), `SELECT "id","name","leader","members","track"::text,"cycleYear","completed","createdAt" FROM "Team" ORDER BY "createdAt" DESC`)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, leader, track string
			var membersRaw []byte
			var yr, comp int
			var cr time.Time
			if rows.Scan(&id, &name, &leader, &membersRaw, &track, &yr, &comp, &cr) == nil {
				var members []any
				_ = json.Unmarshal(membersRaw, &members)
				if members == nil {
					members = []any{}
				}
				out = append(out, map[string]any{"id": id, "name": name, "leader": leader, "members": members, "track": track, "cycleYear": yr, "completed": comp, "createdAt": httpapi.FormatISO(cr)})
			}
		}
		httpapi.OK(w, out)
	})

	r.Get("/requests/pending-count", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u.Level < 1 {
			httpapi.Fail(w, http.StatusForbidden, "Personnel access required", "FORBIDDEN")
			return
		}
		var count int
		if u.Level >= 7 {
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ManagementRequest" WHERE "status"='pending' AND "requester"<>$1`, u.Username).Scan(&count)
		} else if u.Level >= 4 {
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ManagementRequest" WHERE "status"='pending' AND "requester"<>$1 AND "requesterTrack"=$2::"Track"`, u.Username, u.Track).Scan(&count)
		}
		httpapi.OK(w, map[string]int{"count": count})
	})

	r.Delete("/requests/mine/history", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u.Level < 1 {
			httpapi.Fail(w, http.StatusForbidden, "Personnel access required", "FORBIDDEN")
			return
		}
		tag, err := pool.Exec(r.Context(), `DELETE FROM "ManagementRequest" WHERE "requester"=$1 AND "status"<>'pending'`, u.Username)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to clear history", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected()})
	})

	r.Delete("/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u.Level < 1 {
			httpapi.Fail(w, http.StatusForbidden, "Personnel access required", "FORBIDDEN")
			return
		}
		id := chi.URLParam(r, "id")
		var requester, status string
		if pool.QueryRow(r.Context(), `SELECT "requester","status" FROM "ManagementRequest" WHERE "id"=$1`, id).Scan(&requester, &status) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Request not found", "NOT_FOUND")
			return
		}
		if requester != u.Username {
			httpapi.Fail(w, http.StatusForbidden, "Only the requester can delete their own history item", "FORBIDDEN")
			return
		}
		if status == "pending" {
			httpapi.Fail(w, http.StatusConflict, "Pending management requests cannot be deleted from history", "CONFLICT")
			return
		}
		_, _ = pool.Exec(r.Context(), `DELETE FROM "ManagementRequest" WHERE "id"=$1`, id)
		httpapi.OK(w, map[string]any{"id": id, "deleted": true})
	})

	r.Post("/teams", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if u.Level < 3 {
			httpapi.Fail(w, http.StatusForbidden, "PL3 access required", "FORBIDDEN")
			return
		}
		var body struct {
			Name    string   `json:"name"`
			Members []string `json:"members"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Name == "" || len(body.Members) == 0 || len(body.Members) > 4 {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		seen := map[string]bool{}
		filtered := []string{}
		for _, m := range body.Members {
			if m != "" && m != u.Username && !seen[m] {
				seen[m] = true
				filtered = append(filtered, m)
			}
		}
		membersJSON, _ := json.Marshal(filtered)
		id := uuid.NewString()
		yr := time.Now().UTC().Year()
		_, err := pool.Exec(r.Context(), `
			INSERT INTO "Team" ("id","name","leader","members","track","cycleYear","completed","createdAt")
			VALUES ($1,$2,$3,$4,$5::"Track",$6,0,now())`, id, body.Name, u.Username, membersJSON, u.Track, yr)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to create team", "INTERNAL_SERVER_ERROR")
			return
		}
		httpapi.OKStatus(w, http.StatusCreated, map[string]any{
			"id": id, "name": body.Name, "leader": u.Username, "members": filtered, "track": u.Track, "cycleYear": yr, "completed": 0,
		})
	})

	r.Get("/quotas/{username}", func(w http.ResponseWriter, r *http.Request) {
		target := chi.URLParam(r, "username")
		u := auth.UserFromContext(r.Context())
		if u.Username != target && u.Level < 4 {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		var monthlyRaw, yearlyRaw, supRaw []byte
		err := pool.QueryRow(r.Context(), `SELECT "monthly","yearly","supervised" FROM "QuotaRecord" WHERE "username"=$1`, target).Scan(&monthlyRaw, &yearlyRaw, &supRaw)
		monthly := map[string]int{}
		yearly := map[string]int{}
		sup := map[string]int{}
		if err == nil {
			_ = json.Unmarshal(monthlyRaw, &monthly)
			_ = json.Unmarshal(yearlyRaw, &yearly)
			_ = json.Unmarshal(supRaw, &sup)
		}
		now := time.Now().UTC()
		mKey := now.Format("2006-01")
		yKey := now.Format("2006")
		httpapi.OK(w, map[string]any{
			"username": target, "monthly": monthly, "yearly": yearly, "supervised": sup,
			"pl2": map[string]any{"met": monthly[mKey] >= 1, "count": monthly[mKey]},
			"pl3": map[string]any{"met": yearly[yKey] >= 1, "count": yearly[yKey]},
			"pl4": map[string]any{"met": sup[yKey] >= 2, "count": sup[yKey], "target": 2},
		})
	})

	return r
}
