package chat

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/realtime"
)

func EnsureMemberships(ctx context.Context, pool *pgxpool.Pool, username, track string, level int) {
	if pool == nil || username == "" {
		return
	}
	roomID := "room-institute"
	_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversation" ("id","name","kind","createdAt","updatedAt") VALUES ($1,'Morneven Institute','institute',now(),now()) ON CONFLICT ("id") DO NOTHING`, roomID)
	_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversationMember" ("id","conversationId","username","joinedAt") VALUES ($1,$2,$3,now()) ON CONFLICT ("conversationId","username") DO NOTHING`, uuid.NewString(), roomID, username)
	if track != "" {
		divID := "room-div-" + strings.ToLower(track)
		_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversation" ("id","name","kind","createdAt","updatedAt") VALUES ($1,$2,'division',now(),now()) ON CONFLICT ("id") DO NOTHING`, divID, strings.ToUpper(track)+" Division")
		_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversationMember" ("id","conversationId","username","joinedAt") VALUES ($1,$2,$3,now()) ON CONFLICT ("conversationId","username") DO NOTHING`, uuid.NewString(), divID, username)
	}
}

func Router(pool *pgxpool.Pool, authSvc *auth.Service, hub *realtime.Hub) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/rooms", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		EnsureMemberships(r.Context(), pool, u.Username, u.Track, u.Level)
		rows, err := pool.Query(r.Context(), `
			SELECT r."id",r."name",r."kind",r."createdAt"
			FROM "ChatConversation" r JOIN "ChatConversationMember" m ON m."conversationId"=r."id"
			WHERE m."username"=$1 ORDER BY r."createdAt" ASC`, u.Username)
		if err != nil {
			httpapi.OK(w, []any{})
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, name, kind string
			var cr time.Time
			if rows.Scan(&id, &name, &kind, &cr) == nil {
				out = append(out, map[string]any{"id": id, "name": name, "kind": kind, "createdAt": httpapi.FormatISO(cr)})
			}
		}
		httpapi.OK(w, out)
	})

	r.Get("/rooms/{roomId}/messages", func(w http.ResponseWriter, r *http.Request) {
		roomID := chi.URLParam(r, "roomId")
		p := httpapi.ParsePagination(r, 50, 100)
		var total int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ChatMessage" WHERE "conversationId"=$1`, roomID).Scan(&total)
		rows, err := pool.Query(r.Context(), `
			SELECT "id","author","text","createdAt"
			FROM "ChatMessage" WHERE "conversationId"=$1 ORDER BY "createdAt" DESC LIMIT $2 OFFSET $3`, roomID, p.Take, p.Skip)
		if err != nil {
			httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, sender, text string
			var cr time.Time
			if rows.Scan(&id, &sender, &text, &cr) == nil {
				items = append(items, map[string]any{"id": id, "roomId": roomID, "sender": sender, "text": text, "createdAt": httpapi.FormatISO(cr)})
			}
		}
		httpapi.OK(w, httpapi.Paginated(items, p.Page, p.PageSize, total))
	})

	r.Post("/rooms/{roomId}/messages", func(w http.ResponseWriter, r *http.Request) {
		roomID := chi.URLParam(r, "roomId")
		u := auth.UserFromContext(r.Context())
		if u.ID == "guest" {
			httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
			return
		}
		var body struct {
			Text string `json:"text"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Message text required", "VALIDATION_ERROR")
			return
		}
		id := uuid.NewString()
		var cr time.Time
		err := pool.QueryRow(r.Context(), `
			INSERT INTO "ChatMessage" ("id","conversationId","author","text","createdAt")
			VALUES ($1,$2,$3,$4,now()) RETURNING "createdAt"`, id, roomID, u.Username, body.Text).Scan(&cr)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to send message", "INTERNAL_SERVER_ERROR")
			return
		}
		msg := map[string]any{"id": id, "roomId": roomID, "sender": u.Username, "text": body.Text, "createdAt": httpapi.FormatISO(cr)}
		if hub != nil {
			hub.Broadcast("chat.message", msg)
		}
		httpapi.OKStatus(w, http.StatusCreated, msg)
	})

	return r
}
