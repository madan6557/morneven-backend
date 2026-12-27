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

	return r
}
