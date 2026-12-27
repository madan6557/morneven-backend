package notifications

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/httpapi"
)

func Create(ctx context.Context, pool *pgxpool.Pool, kind, title, body, recipient, sender, link string) {
	if pool == nil || title == "" || recipient == "" {
		return
	}
	var b, s, l any
	if body != "" {
		b = body
	}
	if sender != "" {
		s = sender
	}
	if link != "" {
		l = link
	}
	_, _ = pool.Exec(ctx, `
		INSERT INTO "Notification" ("id","kind","title","body","recipient","sender","link","read","createdAt")
		VALUES ($1,$2,$3,$4,$5,$6,$7,false,now())`,
		uuid.NewString(), kind, title, b, recipient, s, l)
}

func UnreadCount(ctx context.Context, pool *pgxpool.Pool, username string) int {
	var direct, broadcast int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Notification" WHERE "recipient"=$1 AND "read"=false`, username).Scan(&direct)
	_ = pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM "Notification" n
		WHERE n."recipient"='*' AND NOT EXISTS (
			SELECT 1 FROM "NotificationRead" r WHERE r."notificationId"=n."id" AND r."username"=$1
		)`, username).Scan(&broadcast)
	return direct + broadcast
}

func Router(pool *pgxpool.Pool, authSvc *auth.Service) http.Handler {
	r := chi.NewRouter()
	r.Use(authSvc.Middleware)

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		limit := 50
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 100 {
				limit = n
			} else {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid notification limit", "VALIDATION_ERROR")
				return
			}
		}
		rows, err := pool.Query(r.Context(), `
			SELECT n."id",n."kind",n."title",n."body",n."recipient",n."sender",n."link",n."read",n."createdAt",
			       EXISTS (SELECT 1 FROM "NotificationRead" nr WHERE nr."notificationId"=n."id" AND nr."username"=$1)
			FROM "Notification" n
			WHERE n."recipient"=$1 OR n."recipient"='*'
			ORDER BY n."createdAt" DESC, n."id" DESC LIMIT $2`, u.Username, limit)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to load notifications", "INTERNAL_SERVER_ERROR")
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, kind, title, recipient string
			var body, sender, link *string
			var read, bRead bool
			var cr time.Time
			if rows.Scan(&id, &kind, &title, &body, &recipient, &sender, &link, &read, &cr, &bRead) == nil {
				if recipient == "*" {
					read = bRead
				}
				out = append(out, map[string]any{
					"id": id, "kind": kind, "title": title, "body": body, "recipient": recipient,
					"sender": sender, "link": link, "read": read, "createdAt": httpapi.FormatISO(cr),
				})
			}
		}
		httpapi.OK(w, out)
	})

	r.Get("/unread-count", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		httpapi.OK(w, map[string]int{"count": UnreadCount(r.Context(), pool, u.Username)})
	})

	r.With(auth.Allow(func(u *auth.AuthUser) bool { return u.Level == 7 })).Post("/", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Kind      string `json:"kind"`
			Title     string `json:"title"`
			Body      string `json:"body"`
			Recipient string `json:"recipient"`
			Sender    string `json:"sender"`
			Link      string `json:"link"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.Title == "" || body.Recipient == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		if body.Kind == "" {
			body.Kind = "info"
		}
		if body.Sender == "" {
			body.Sender = auth.UserFromContext(r.Context()).Username
		}
		Create(r.Context(), pool, body.Kind, body.Title, body.Body, body.Recipient, body.Sender, body.Link)
		httpapi.OKStatus(w, http.StatusCreated, body)
	})

	r.Post("/{id}/read", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var recipient string
		if pool.QueryRow(r.Context(), `SELECT "recipient" FROM "Notification" WHERE "id"=$1 AND ("recipient"=$2 OR "recipient"='*')`, id, u.Username).Scan(&recipient) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Notification not found", "NOT_FOUND")
			return
		}
		if recipient == "*" {
			_, _ = pool.Exec(r.Context(), `INSERT INTO "NotificationRead" ("notificationId","username","readAt") VALUES ($1,$2,now()) ON CONFLICT ("notificationId","username") DO UPDATE SET "readAt"=now()`, id, u.Username)
		} else {
			_, _ = pool.Exec(r.Context(), `UPDATE "Notification" SET "read"=true WHERE "id"=$1`, id)
		}
		httpapi.OK(w, map[string]any{"id": id, "read": true})
	})

	r.Post("/read-all", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		tag, _ := pool.Exec(r.Context(), `UPDATE "Notification" SET "read"=true WHERE "recipient"=$1 AND "read"=false`, u.Username)
		bTag, _ := pool.Exec(r.Context(), `
			INSERT INTO "NotificationRead" ("notificationId","username","readAt")
			SELECT n."id", $1, now() FROM "Notification" n
			WHERE n."recipient"='*' AND NOT EXISTS (SELECT 1 FROM "NotificationRead" r WHERE r."notificationId"=n."id" AND r."username"=$1)`, u.Username)
		httpapi.OK(w, map[string]int64{"updated": tag.RowsAffected() + bTag.RowsAffected()})
	})

	r.Delete("/", func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		tag, _ := pool.Exec(r.Context(), `DELETE FROM "Notification" WHERE "recipient"=$1`, u.Username)
		bTag, _ := pool.Exec(r.Context(), `
			INSERT INTO "NotificationRead" ("notificationId","username","readAt")
			SELECT n."id", $1, now() FROM "Notification" n
			WHERE n."recipient"='*' AND NOT EXISTS (SELECT 1 FROM "NotificationRead" r WHERE r."notificationId"=n."id" AND r."username"=$1)`, u.Username)
		httpapi.OK(w, map[string]int64{"deleted": tag.RowsAffected() + bTag.RowsAffected()})
	})

	r.Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		u := auth.UserFromContext(r.Context())
		var recipient string
		if pool.QueryRow(r.Context(), `SELECT "recipient" FROM "Notification" WHERE "id"=$1 AND ("recipient"=$2 OR "recipient"='*')`, id, u.Username).Scan(&recipient) != nil {
			httpapi.Fail(w, http.StatusNotFound, "Notification not found", "NOT_FOUND")
			return
		}
		if recipient == "*" {
			_, _ = pool.Exec(r.Context(), `INSERT INTO "NotificationRead" ("notificationId","username","readAt") VALUES ($1,$2,now()) ON CONFLICT ("notificationId","username") DO UPDATE SET "readAt"=now()`, id, u.Username)
		} else {
			_, _ = pool.Exec(r.Context(), `DELETE FROM "Notification" WHERE "id"=$1`, id)
		}
		httpapi.OK(w, map[string]int{"deleted": 1})
	})

	return r
}
