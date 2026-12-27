package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/realtime"
	"morneven.com/backend/internal/security"
)

type convMember struct {
	Username  string  `json:"username"`
	Role      string  `json:"role"`
	Status    string  `json:"status"`
	InvitedBy *string `json:"invitedBy,omitempty"`
	JoinedAt  string  `json:"joinedAt"`
}

func defaultBotPolicy() map[string]any {
	return map[string]any{
		"mode":               "disabled",
		"allowedIdentityIds": []string{},
		"allowBotToBot":      false,
		"maxTurns":           2,
		"maxTokensPerRun":    1200,
	}
}

func EnsureMemberships(ctx context.Context, pool *pgxpool.Pool, username, track string, level int) {
	if pool == nil || username == "" {
		return
	}
	roomID := "room-institute"
	_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversation" ("id","name","kind","systemManaged","createdAt","updatedAt") VALUES ($1,'Morneven Institute','institute',true,now(),now()) ON CONFLICT ("id") DO NOTHING`, roomID)
	_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","joinedAt") VALUES ($1,$2,$3,'member','active',now()) ON CONFLICT ("conversationId","username") DO NOTHING`, uuid.NewString(), roomID, username)
	if track != "" {
		divID := "room-div-" + strings.ToLower(track)
		_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversation" ("id","name","kind","systemManaged","createdAt","updatedAt") VALUES ($1,$2,'division',true,now(),now()) ON CONFLICT ("id") DO NOTHING`, divID, strings.ToUpper(track)+" Division")
		_, _ = pool.Exec(ctx, `INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","joinedAt") VALUES ($1,$2,$3,'member','active',now()) ON CONFLICT ("conversationId","username") DO NOTHING`, uuid.NewString(), divID, username)
	}
}

func loadConversation(ctx context.Context, pool *pgxpool.Pool, id string) (map[string]any, []convMember, bool) {
	var kind, name, createdBy string
	var source, memberBotID *string
	var sysManaged bool
	var botPolicyRaw []byte
	var createdAt time.Time
	err := pool.QueryRow(ctx, `
		SELECT "kind","name","source","systemManaged","memberBotId","botPolicy","createdBy","createdAt"
		FROM "ChatConversation" WHERE "id"=$1`, id).
		Scan(&kind, &name, &source, &sysManaged, &memberBotID, &botPolicyRaw, &createdBy, &createdAt)
	if err != nil {
		return nil, nil, false
	}
	members := []convMember{}
	if rows, err := pool.Query(ctx, `SELECT "username","role","status","invitedBy","joinedAt" FROM "ChatConversationMember" WHERE "conversationId"=$1 ORDER BY "joinedAt" ASC`, id); err == nil {
		for rows.Next() {
			var m convMember
			var jAt time.Time
			if rows.Scan(&m.Username, &m.Role, &m.Status, &m.InvitedBy, &jAt) == nil {
				m.JoinedAt = httpapi.FormatISO(jAt)
				members = append(members, m)
			}
		}
		rows.Close()
	}
	bp := defaultBotPolicy()
	if len(botPolicyRaw) > 0 {
		var parsed map[string]any
		if json.Unmarshal(botPolicyRaw, &parsed) == nil && parsed != nil {
			bp = parsed
		}
	}
	out := map[string]any{
		"id": id, "kind": kind, "name": name, "members": members,
		"source": source, "systemManaged": sysManaged, "memberBotId": memberBotID,
		"botPolicy": bp, "createdBy": createdBy, "createdAt": httpapi.FormatISO(createdAt),
	}
	return out, members, true
}

func activeRole(members []convMember, username string) string {
	for _, m := range members {
		if m.Username == username && m.Status == "active" {
			return m.Role
		}
	}
	return ""
}

func canManageConv(members []convMember, username string) bool {
	r := activeRole(members, username)
	return r == "owner" || r == "admin"
}

func activeNames(members []convMember) []string {
	out := []string{}
	for _, m := range members {
		if m.Status == "active" {
			out = append(out, m.Username)
		}
	}
	return out
}

func emitUsers(hub *realtime.Hub, users []string, event string, payload any) {
	if hub == nil {
		return
	}
	for _, u := range users {
		hub.EmitToUser(u, event, payload)
	}
}

func maintenanceReport(ctx context.Context, pool *pgxpool.Pool, ranAt string) map[string]any {
	var dms, groups, inst, div, teams, activeM, removedM int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ChatConversation" WHERE "kind"='dm'`).Scan(&dms)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ChatConversation" WHERE "kind"='group' AND "systemManaged"=false`).Scan(&groups)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ChatConversation" WHERE "systemManaged"=true AND "kind"='institute'`).Scan(&inst)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ChatConversation" WHERE "systemManaged"=true AND "kind"='division'`).Scan(&div)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ChatConversation" WHERE "systemManaged"=true AND "kind"='team'`).Scan(&teams)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ChatConversationMember" WHERE "status"='active'`).Scan(&activeM)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ChatConversationMember" WHERE "status"='removed'`).Scan(&removedM)
	return map[string]any{
		"directConversations": dms, "personnelGroups": groups, "instituteGroups": inst,
		"divisionGroups": div, "teamGroups": teams, "activeMemberships": activeM,
		"removedMemberships": removedM, "ranAt": ranAt,
	}
}

func Router(pool *pgxpool.Pool, authSvc *auth.Service, hub *realtime.Hub, cfgOpt ...*config.Config) http.Handler {
	var cfg *config.Config
	if len(cfgOpt) > 0 {
		cfg = cfgOpt[0]
	}
	r := chi.NewRouter()

	// Unauthenticated internal bot gateway endpoint (guarded by ZeroClaw token)
	r.Post("/bot/messages", func(w http.ResponseWriter, r *http.Request) {
		if cfg != nil && !cfg.LegacyBotRuntime {
			httpapi.Fail(w, http.StatusNotFound, "Route not found", "NOT_FOUND")
			return
		}
		if cfg == nil || cfg.ZeroClawInternalToken == "" {
			httpapi.Fail(w, http.StatusServiceUnavailable, "ZeroClaw bot gateway is not configured", "BOT_GATEWAY_NOT_CONFIGURED")
			return
		}
		hdr := cfg.ZeroClawInternalHeader
		if hdr == "" {
			hdr = "x-zeroclaw-token"
		}
		if r.Header.Get(hdr) != cfg.ZeroClawInternalToken {
			httpapi.Fail(w, http.StatusUnauthorized, "ZeroClaw bot gateway authentication failed", "BOT_GATEWAY_UNAUTHORIZED")
			return
		}
		var body struct {
			ConversationID string         `json:"conversationId"`
			BotIdentityID  string         `json:"botIdentityId"`
			ClientID       *string        `json:"clientId"`
			Text           string         `json:"text"`
			Attachments    []any          `json:"attachments"`
			Metadata       map[string]any `json:"metadata"`
		}
		if err := httpapi.DecodeJSON(r, &body); err != nil || body.ConversationID == "" || strings.TrimSpace(body.Text) == "" {
			httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
			return
		}
		_, members, ok := loadConversation(r.Context(), pool, body.ConversationID)
		if !ok {
			httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
			return
		}
		var slug string
		if pool.QueryRow(r.Context(), `SELECT "slug" FROM "BotManagerIdentity" WHERE "id"=$1 AND "isActive"=true`, body.BotIdentityID).Scan(&slug) != nil {
			httpapi.Fail(w, http.StatusForbidden, "Bot identity inactive", "BOT_IDENTITY_INACTIVE")
			return
		}
		msg, err := insertMessage(r.Context(), pool, body.ConversationID, body.ClientID, slug, "bot", &body.BotIdentityID, body.Text, body.Attachments, nil, body.Metadata)
		if err != nil {
			httpapi.Fail(w, http.StatusInternalServerError, "Failed to post bot message", "INTERNAL_SERVER_ERROR")
			return
		}
		emitUsers(hub, activeNames(members), "chat.message.created", msg)
		httpapi.OKStatus(w, http.StatusCreated, msg)
	})

	r.Group(func(pr chi.Router) {
		pr.Use(authSvc.Middleware)

		pr.Get("/conversations", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			EnsureMemberships(r.Context(), pool, u.Username, u.Track, u.Level)
			rows, err := pool.Query(r.Context(), `
				SELECT c."id" FROM "ChatConversation" c
				WHERE EXISTS (SELECT 1 FROM "ChatConversationMember" m WHERE m."conversationId"=c."id" AND m."username"=$1 AND m."status"='active')
				ORDER BY c."updatedAt" DESC`, u.Username)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			ids := []string{}
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			out := make([]map[string]any, 0, len(ids))
			for _, id := range ids {
				if conv, _, ok := loadConversation(r.Context(), pool, id); ok {
					out = append(out, conv)
				}
			}
			httpapi.OK(w, out)
		})

		pr.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Post("/reconcile", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			report := maintenanceReport(r.Context(), pool, httpapi.FormatISO(time.Now().UTC()))
			_ = security.WriteAudit(r.Context(), pool, u.Username, "chat.reconcile", "ChatConversation", "", report)
			httpapi.OK(w, report)
		})

		pr.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Post("/reset", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Scopes []string `json:"scopes"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || len(body.Scopes) == 0 {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			conds := []string{}
			for _, s := range body.Scopes {
				switch s {
				case "conversations":
					conds = append(conds, `"kind"='dm'`)
				case "personnel_groups":
					conds = append(conds, `("kind"='group' AND "systemManaged"=false)`)
				case "system_groups":
					conds = append(conds, `("systemManaged"=true AND "kind" IN ('institute','division'))`)
				case "team_groups":
					conds = append(conds, `("systemManaged"=true AND "kind"='team')`)
				}
			}
			var deleted int64
			if len(conds) > 0 {
				tag, _ := pool.Exec(r.Context(), `DELETE FROM "ChatConversation" WHERE `+strings.Join(conds, " OR "))
				deleted = tag.RowsAffected()
			}
			report := maintenanceReport(r.Context(), pool, httpapi.FormatISO(time.Now().UTC()))
			httpapi.OK(w, map[string]any{"deleted": deleted, "report": report})
		})

		pr.With(auth.Allow(auth.HasPL7MaintenanceAccess)).Get("/reconcile/status", func(w http.ResponseWriter, r *http.Request) {
			var cr time.Time
			ranAt := httpapi.FormatISO(time.Unix(0, 0).UTC())
			if pool.QueryRow(r.Context(), `SELECT "createdAt" FROM "AuditLog" WHERE "action" IN ('chat.reconcile','chat.reset') ORDER BY "createdAt" DESC LIMIT 1`).Scan(&cr) == nil {
				ranAt = httpapi.FormatISO(cr)
			}
			httpapi.OK(w, maintenanceReport(r.Context(), pool, ranAt))
		})

		pr.Get("/invites", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			rows, err := pool.Query(r.Context(), `
				SELECT c."id" FROM "ChatConversation" c
				WHERE EXISTS (SELECT 1 FROM "ChatConversationMember" m WHERE m."conversationId"=c."id" AND m."username"=$1 AND m."status"='invited')
				ORDER BY c."updatedAt" DESC`, u.Username)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			ids := []string{}
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			out := make([]map[string]any, 0, len(ids))
			for _, id := range ids {
				if conv, _, ok := loadConversation(r.Context(), pool, id); ok {
					out = append(out, conv)
				}
			}
			httpapi.OK(w, out)
		})

		pr.Get("/conversations/{id}/bot-policy", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			conv, members, ok := loadConversation(r.Context(), pool, id)
			if !ok {
				httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
				return
			}
			if activeRole(members, u.Username) == "" {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			httpapi.OK(w, conv["botPolicy"])
		})

		pr.Patch("/conversations/{id}/bot-policy", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok {
				httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
				return
			}
			if !canManageConv(members, u.Username) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			var body map[string]any
			if err := httpapi.DecodeJSON(r, &body); err != nil {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			bJSON, _ := json.Marshal(body)
			_, _ = pool.Exec(r.Context(), `UPDATE "ChatConversation" SET "botPolicy"=$2,"updatedAt"=now() WHERE "id"=$1`, id, bJSON)
			updated, updM, _ := loadConversation(r.Context(), pool, id)
			emitUsers(hub, activeNames(updM), "chat.conversation.bot-policy.updated", updated)
			httpapi.OK(w, updated)
		})

		pr.Get("/conversations/{id}/available-bots", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok {
				httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
				return
			}
			if activeRole(members, u.Username) == "" {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			out := []map[string]any{}
			if rows, err := pool.Query(r.Context(), `
				SELECT b."id",b."name",u."username",c."lastSeenAt"
				FROM "MemberBot" b
				LEFT JOIN "User" u ON u."id"=b."accountId"
				LEFT JOIN "MemberBotConnection" c ON c."botId"=b."id"
				WHERE b."active"=true AND b."allowMemberChat"=true ORDER BY b."name" ASC LIMIT 200`); err == nil {
				for rows.Next() {
					var bid, name string
					var uname *string
					var ls *time.Time
					if rows.Scan(&bid, &name, &uname, &ls) == nil {
						out = append(out, map[string]any{
							"id": bid, "personalityId": bid, "name": name, "slug": uname, "roleTitle": "Bot",
							"online": ls != nil && time.Since(*ls) < 45*time.Second, "effectiveAllowed": true,
						})
					}
				}
				rows.Close()
			}
			httpapi.OK(w, out)
		})

		pr.Post("/bot-dm", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			if u.Role == "guest" {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			var body struct {
				BotID string `json:"botId"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || body.BotID == "" {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Invalid bot", "VALIDATION_ERROR")
				return
			}
			var bName, botUser string
			if pool.QueryRow(r.Context(), `
				SELECT b."name", u."username" FROM "MemberBot" b
				JOIN "User" u ON u."id"=b."accountId"
				WHERE b."id"=$1 AND b."active"=true AND (b."ownerId"=$2 OR b."allowMemberChat"=true)`, body.BotID, u.ID).Scan(&bName, &botUser) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Bot not available", "NOT_FOUND")
				return
			}
			var convID string
			if pool.QueryRow(r.Context(), `SELECT "id" FROM "ChatConversation" WHERE "createdBy"=$1 AND "memberBotId"=$2`, u.Username, body.BotID).Scan(&convID) != nil {
				convID = uuid.NewString()
				bp, _ := json.Marshal(map[string]any{"mode": "respond", "allowedIdentityIds": []string{body.BotID}, "allowBotToBot": false, "maxTurns": 2, "maxTokensPerRun": 1200})
				_, _ = pool.Exec(r.Context(), `
					INSERT INTO "ChatConversation" ("id","kind","name","createdBy","memberBotId","botPolicy","createdAt","updatedAt")
					VALUES ($1,'dm',$2,$3,$4,$5,now(),now())`, convID, bName, u.Username, body.BotID, bp)
				_, _ = pool.Exec(r.Context(), `INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","joinedAt") VALUES ($1,$2,$3,'owner','active',now()) ON CONFLICT DO NOTHING`, uuid.NewString(), convID, u.Username)
				_, _ = pool.Exec(r.Context(), `INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","joinedAt") VALUES ($1,$2,$3,'member','active',now()) ON CONFLICT DO NOTHING`, uuid.NewString(), convID, botUser)
			}
			conv, _, _ := loadConversation(r.Context(), pool, convID)
			httpapi.OK(w, conv)
		})

		pr.Get("/conversations/{id}/bot-runs", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok || activeRole(members, u.Username) == "" {
				httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
				return
			}
			rows, err := pool.Query(r.Context(), `
				SELECT r."id",r."triggerMessageId",b."name",r."status"
				FROM "MemberBotRun" r JOIN "MemberBot" b ON b."id"=r."botId"
				WHERE r."conversationId"=$1 ORDER BY r."createdAt" DESC LIMIT 100`, id)
			if err != nil {
				httpapi.OK(w, []any{})
				return
			}
			defer rows.Close()
			out := []map[string]any{}
			for rows.Next() {
				var rid, trig, bName, st string
				if rows.Scan(&rid, &trig, &bName, &st) == nil {
					out = append(out, map[string]any{"id": rid, "triggerMessageId": trig, "botName": bName, "status": st})
				}
			}
			httpapi.OK(w, out)
		})

		pr.Get("/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok {
				httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
				return
			}
			if activeRole(members, u.Username) == "" {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			if r.URL.Query().Get("cursor") != "" || r.URL.Query().Get("around") != "" || r.URL.Query().Get("q") != "" {
				conds := []string{`"conversationId"=$1`, `"deletedAt" IS NULL`}
				args := []any{id}
				if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
					args = append(args, "%"+q+"%")
					conds = append(conds, `"text" ILIKE $`+strconv.Itoa(len(args)))
				}
				if cur := r.URL.Query().Get("cursor"); cur != "" && cur != "latest" {
					if n, err := strconv.Atoi(cur); err == nil {
						args = append(args, n)
						conds = append(conds, `"serverSequence"<$`+strconv.Itoa(len(args)))
					}
				}
				rows, err := pool.Query(r.Context(), `
					SELECT "id","conversationId","clientId","author","senderType","botIdentityId","text","attachments","system","replyTo","deliveryStatus","serverSequence","metadata","createdAt","editedAt","deletedAt"
					FROM "ChatMessage" WHERE `+strings.Join(conds, " AND ")+` ORDER BY "serverSequence" DESC, "createdAt" DESC LIMIT 51`, args...)
				if err != nil {
					httpapi.OK(w, map[string]any{"messages": []any{}, "nextCursor": nil})
					return
				}
				msgs := scanMessages(rows)
				var nextCur any
				if len(msgs) > 50 {
					msgs = msgs[:50]
					nextCur = msgs[len(msgs)-1]["serverSequence"]
				}
				for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
					msgs[i], msgs[j] = msgs[j], msgs[i]
				}
				httpapi.OK(w, map[string]any{"messages": msgs, "nextCursor": nextCur})
				return
			}
			p := httpapi.ParsePagination(r, 50, 100)
			var total int
			_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM "ChatMessage" WHERE "conversationId"=$1`, id).Scan(&total)
			rows, err := pool.Query(r.Context(), `
				SELECT "id","conversationId","clientId","author","senderType","botIdentityId","text","attachments","system","replyTo","deliveryStatus","serverSequence","metadata","createdAt","editedAt","deletedAt"
				FROM "ChatMessage" WHERE "conversationId"=$1 ORDER BY "serverSequence" ASC, "createdAt" ASC LIMIT $2 OFFSET $3`, id, p.Take, p.Skip)
			if err != nil {
				httpapi.OK(w, httpapi.Paginated([]map[string]any{}, p.Page, p.PageSize, 0))
				return
			}
			httpapi.OK(w, httpapi.Paginated(scanMessages(rows), p.Page, p.PageSize, total))
		})

		pr.Post("/messages", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				ConversationID string         `json:"conversationId"`
				ClientID       *string        `json:"clientId"`
				Text           string         `json:"text"`
				Attachments    []any          `json:"attachments"`
				ReplyTo        map[string]any `json:"replyTo"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || body.ConversationID == "" || (strings.TrimSpace(body.Text) == "" && len(body.Attachments) == 0) {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Text or attachment is required", "VALIDATION_ERROR")
				return
			}
			_, members, ok := loadConversation(r.Context(), pool, body.ConversationID)
			if !ok {
				httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
				return
			}
			if activeRole(members, u.Username) == "" {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			msg, err := insertMessage(r.Context(), pool, body.ConversationID, body.ClientID, u.Username, "user", nil, body.Text, body.Attachments, body.ReplyTo, map[string]any{})
			if err != nil {
				httpapi.Fail(w, http.StatusInternalServerError, "Failed to send message", "INTERNAL_SERVER_ERROR")
				return
			}
			emitUsers(hub, activeNames(members), "chat.message.created", msg)
			httpapi.OKStatus(w, http.StatusCreated, msg)
		})

		pr.Put("/messages/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var body struct{ Text string `json:"text"` }
			if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Text is required", "VALIDATION_ERROR")
				return
			}
			var convID, author string
			if pool.QueryRow(r.Context(), `SELECT "conversationId","author" FROM "ChatMessage" WHERE "id"=$1`, id).Scan(&convID, &author) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Message not found", "NOT_FOUND")
				return
			}
			_, members, _ := loadConversation(r.Context(), pool, convID)
			if author != u.Username && !canManageConv(members, u.Username) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "ChatMessage" SET "text"=$2,"editedAt"=now() WHERE "id"=$1`, id, body.Text)
			msg := map[string]any{"id": id, "conversationId": convID, "text": body.Text, "editedAt": httpapi.FormatISO(time.Now().UTC())}
			emitUsers(hub, activeNames(members), "chat.message.updated", msg)
			httpapi.OK(w, msg)
		})

		pr.Delete("/messages/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var convID, author string
			if pool.QueryRow(r.Context(), `SELECT "conversationId","author" FROM "ChatMessage" WHERE "id"=$1`, id).Scan(&convID, &author) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Message not found", "NOT_FOUND")
				return
			}
			_, members, _ := loadConversation(r.Context(), pool, convID)
			if author != u.Username && !canManageConv(members, u.Username) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "ChatMessage" SET "deletedAt"=now(),"deliveryStatus"='deleted',"text"='',"attachments"='[]'::jsonb WHERE "id"=$1`, id)
			emitUsers(hub, activeNames(members), "chat.message.deleted", map[string]any{"id": id, "conversationId": convID, "deletedAt": httpapi.FormatISO(time.Now().UTC())})
			httpapi.OK(w, map[string]bool{"deleted": true})
		})

		pr.Post("/dm", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Username       string `json:"username"`
				Target         string `json:"target"`
				TargetUsername string `json:"targetUsername"`
			}
			_ = httpapi.DecodeJSON(r, &body)
			target := strings.TrimSpace(body.Username)
			if target == "" {
				target = strings.TrimSpace(body.Target)
			}
			if target == "" {
				target = strings.TrimSpace(body.TargetUsername)
			}
			if target == "" || strings.EqualFold(target, u.Username) {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Valid target username is required", "VALIDATION_ERROR")
				return
			}
			var targetName string
			if pool.QueryRow(r.Context(), `SELECT "username" FROM "User" WHERE lower("username")=lower($1) AND "accountStatus"='active' AND "level">=1 AND "isBot"=false LIMIT 1`, target).Scan(&targetName) != nil {
				httpapi.Fail(w, http.StatusNotFound, "Target personnel is not available for chat", "NOT_FOUND")
				return
			}
			var existingID string
			if pool.QueryRow(r.Context(), `
				SELECT c."id" FROM "ChatConversation" c
				WHERE c."kind"='dm' AND c."memberBotId" IS NULL
				AND EXISTS (SELECT 1 FROM "ChatConversationMember" m1 WHERE m1."conversationId"=c."id" AND m1."username"=$1 AND m1."status"='active')
				AND EXISTS (SELECT 1 FROM "ChatConversationMember" m2 WHERE m2."conversationId"=c."id" AND m2."username"=$2 AND m2."status"='active')
				LIMIT 1`, u.Username, targetName).Scan(&existingID) == nil {
				conv, _, _ := loadConversation(r.Context(), pool, existingID)
				httpapi.OK(w, conv)
				return
			}
			id := uuid.NewString()
			_, _ = pool.Exec(r.Context(), `INSERT INTO "ChatConversation" ("id","kind","name","createdBy","createdAt","updatedAt") VALUES ($1,'dm',$2,$3,now(),now())`, id, "DM "+u.Username+" & "+targetName, u.Username)
			_, _ = pool.Exec(r.Context(), `INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","joinedAt") VALUES ($1,$2,$3,'owner','active',now()),($4,$2,$5,'owner','active',now())`, uuid.NewString(), id, u.Username, uuid.NewString(), targetName)
			conv, _, _ := loadConversation(r.Context(), pool, id)
			emitUsers(hub, []string{u.Username, targetName}, "chat.conversation.created", conv)
			httpapi.OKStatus(w, http.StatusCreated, conv)
		})

		pr.Post("/groups", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				Name     string   `json:"name"`
				Invitees []string `json:"invitees"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" || len(body.Invitees) == 0 {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			id := uuid.NewString()
			bp, _ := json.Marshal(map[string]any{"mode": "mention-only", "allowedIdentityIds": []string{}, "allowBotToBot": false, "maxTurns": 2, "maxTokensPerRun": 1200})
			_, _ = pool.Exec(r.Context(), `INSERT INTO "ChatConversation" ("id","kind","name","createdBy","botPolicy","createdAt","updatedAt") VALUES ($1,'group',$2,$3,$4,now(),now())`, id, body.Name, u.Username, bp)
			_, _ = pool.Exec(r.Context(), `INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","joinedAt") VALUES ($1,$2,$3,'owner','active',now())`, uuid.NewString(), id, u.Username)
			for _, inv := range body.Invitees {
				if inv == "" || strings.EqualFold(inv, u.Username) {
					continue
				}
				_, _ = pool.Exec(r.Context(), `INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","invitedBy","joinedAt") VALUES ($1,$2,$3,'member','invited',$4,now()) ON CONFLICT DO NOTHING`, uuid.NewString(), id, inv, u.Username)
			}
			conv, _, _ := loadConversation(r.Context(), pool, id)
			httpapi.OKStatus(w, http.StatusCreated, conv)
		})

		pr.Post("/conversations/{id}/invites", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok {
				httpapi.Fail(w, http.StatusNotFound, "Conversation not found", "NOT_FOUND")
				return
			}
			if !canManageConv(members, u.Username) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			var body struct{ Usernames []string `json:"usernames"` }
			_ = httpapi.DecodeJSON(r, &body)
			for _, name := range body.Usernames {
				if name != "" && name != u.Username {
					_, _ = pool.Exec(r.Context(), `
						INSERT INTO "ChatConversationMember" ("id","conversationId","username","role","status","invitedBy","joinedAt")
						VALUES ($1,$2,$3,'member','invited',$4,now())
						ON CONFLICT ("conversationId","username") DO UPDATE SET "status"='invited',"invitedBy"=$4`, uuid.NewString(), id, name, u.Username)
				}
			}
			conv, _, _ := loadConversation(r.Context(), pool, id)
			httpapi.OK(w, conv)
		})

		pr.Post("/conversations/{id}/invites/accept", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			tag, _ := pool.Exec(r.Context(), `UPDATE "ChatConversationMember" SET "status"='active' WHERE "conversationId"=$1 AND "username"=$2 AND "status"='invited'`, id, u.Username)
			if tag.RowsAffected() == 0 {
				httpapi.Fail(w, http.StatusNotFound, "Invite not found", "NOT_FOUND")
				return
			}
			conv, _, _ := loadConversation(r.Context(), pool, id)
			httpapi.OK(w, conv)
		})

		pr.Post("/conversations/{id}/invites/reject", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			tag, _ := pool.Exec(r.Context(), `UPDATE "ChatConversationMember" SET "status"='removed' WHERE "conversationId"=$1 AND "username"=$2 AND "status"='invited'`, id, u.Username)
			if tag.RowsAffected() == 0 {
				httpapi.Fail(w, http.StatusNotFound, "Invite not found", "NOT_FOUND")
				return
			}
			httpapi.OK(w, map[string]bool{"rejected": true})
		})

		pr.Post("/conversations/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var body struct{ Username string `json:"username"` }
			_ = httpapi.DecodeJSON(r, &body)
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok || !canManageConv(members, u.Username) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "ChatConversationMember" SET "status"='removed' WHERE "conversationId"=$1 AND "username"=$2`, id, body.Username)
			conv, _, _ := loadConversation(r.Context(), pool, id)
			httpapi.OK(w, conv)
		})

		pr.Post("/conversations/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			_, _ = pool.Exec(r.Context(), `UPDATE "ChatConversationMember" SET "status"='removed' WHERE "conversationId"=$1 AND "username"=$2`, id, u.Username)
			httpapi.OK(w, map[string]bool{"left": true})
		})

		pr.Delete("/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok || !canManageConv(members, u.Username) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			_, _ = pool.Exec(r.Context(), `DELETE FROM "ChatConversation" WHERE "id"=$1 AND "systemManaged"=false AND "kind"='group'`, id)
			httpapi.OK(w, map[string]bool{"deleted": true})
		})

		pr.Put("/conversations/{id}/member-role", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var body struct {
				Username string `json:"username"`
				Role     string `json:"role"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || body.Username == "" || (body.Role != "owner" && body.Role != "admin" && body.Role != "member") {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok || activeRole(members, u.Username) != "owner" {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			if body.Role == "owner" {
				_, _ = pool.Exec(r.Context(), `UPDATE "ChatConversationMember" SET "role"='admin' WHERE "conversationId"=$1 AND "username"=$2`, id, u.Username)
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "ChatConversationMember" SET "role"=$3 WHERE "conversationId"=$1 AND "username"=$2`, id, body.Username, body.Role)
			conv, _, _ := loadConversation(r.Context(), pool, id)
			httpapi.OK(w, conv)
		})

		pr.Put("/conversations/{id}/name", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			u := auth.UserFromContext(r.Context())
			var body struct{ Name string `json:"name"` }
			if err := httpapi.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			_, members, ok := loadConversation(r.Context(), pool, id)
			if !ok || !canManageConv(members, u.Username) {
				httpapi.Fail(w, http.StatusForbidden, "Forbidden", "FORBIDDEN")
				return
			}
			_, _ = pool.Exec(r.Context(), `UPDATE "ChatConversation" SET "name"=$2,"updatedAt"=now() WHERE "id"=$1`, id, body.Name)
			conv, _, _ := loadConversation(r.Context(), pool, id)
			httpapi.OK(w, conv)
		})

		pr.Post("/read", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			var body struct {
				ConversationID string  `json:"conversationId"`
				LastReadAt     *string `json:"lastReadAt"`
			}
			if err := httpapi.DecodeJSON(r, &body); err != nil || body.ConversationID == "" {
				httpapi.Fail(w, http.StatusUnprocessableEntity, "Validation failed", "VALIDATION_ERROR")
				return
			}
			ts := time.Now().UTC()
			if body.LastReadAt != nil {
				if parsed, err := time.Parse(time.RFC3339, *body.LastReadAt); err == nil {
					ts = parsed
				}
			}
			_, _ = pool.Exec(r.Context(), `
				INSERT INTO "ChatReadState" ("id","conversationId","username","lastReadAt")
				VALUES ($1,$2,$3,$4)
				ON CONFLICT ("conversationId","username") DO UPDATE SET "lastReadAt"=$4`, uuid.NewString(), body.ConversationID, u.Username, ts)
			out := map[string]any{"conversationId": body.ConversationID, "username": u.Username, "lastReadAt": httpapi.FormatISO(ts)}
			emitUsers(hub, []string{u.Username}, "chat.read.updated", out)
			httpapi.OK(w, out)
		})

		pr.Get("/unread-count", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			counts := unreadCounts(r.Context(), pool, u.Username)
			total := 0
			for _, v := range counts {
				total += v
			}
			httpapi.OK(w, map[string]int{"count": total})
		})

		pr.Get("/unread-counts", func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			httpapi.OK(w, unreadCounts(r.Context(), pool, u.Username))
		})
	})

	return r
}

func unreadCounts(ctx context.Context, pool *pgxpool.Pool, username string) map[string]int {
	out := map[string]int{}
	rows, err := pool.Query(ctx, `
		SELECT m."conversationId", COUNT(msg."id")
		FROM "ChatConversationMember" m
		LEFT JOIN "ChatReadState" rs ON rs."conversationId"=m."conversationId" AND rs."username"=m."username"
		LEFT JOIN "ChatMessage" msg ON msg."conversationId"=m."conversationId" AND msg."deletedAt" IS NULL AND msg."author"<>$1
			AND (rs."lastReadAt" IS NULL OR msg."createdAt" > rs."lastReadAt")
		WHERE m."username"=$1 AND m."status"='active'
		GROUP BY m."conversationId"`, username)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var cid string
		var cnt int
		if rows.Scan(&cid, &cnt) == nil && cnt > 0 {
			out[cid] = cnt
		}
	}
	return out
}

func insertMessage(ctx context.Context, pool *pgxpool.Pool, convID string, clientID *string, author, senderType string, botID *string, text string, attachments []any, replyTo map[string]any, metadata map[string]any) (map[string]any, error) {
	var seq int
	if err := pool.QueryRow(ctx, `UPDATE "ChatConversation" SET "lastServerSequence"="lastServerSequence"+1,"updatedAt"=now() WHERE "id"=$1 RETURNING "lastServerSequence"`, convID).Scan(&seq); err != nil {
		return nil, err
	}
	if attachments == nil {
		attachments = []any{}
	}
	attJSON, _ := json.Marshal(attachments)
	var repJSON []byte
	if replyTo != nil {
		repJSON, _ = json.Marshal(replyTo)
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	metaJSON, _ := json.Marshal(metadata)
	id := uuid.NewString()
	var cr time.Time
	err := pool.QueryRow(ctx, `
		INSERT INTO "ChatMessage" ("id","conversationId","clientId","author","senderType","botIdentityId","text","attachments","replyTo","deliveryStatus","serverSequence","metadata","createdAt")
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'sent',$10,$11,now()) RETURNING "createdAt"`,
		id, convID, clientID, author, senderType, botID, text, attJSON, repJSON, seq, metaJSON).Scan(&cr)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": id, "conversationId": convID, "clientId": clientID, "author": author,
		"senderType": senderType, "botIdentityId": botID, "text": text,
		"attachments": attachments, "replyTo": replyTo, "deliveryStatus": "sent",
		"serverSequence": seq, "metadata": metadata, "createdAt": httpapi.FormatISO(cr),
	}, nil
}

func scanMessages(rows interface {
	Next() bool
	Scan(...any) error
	Close()
}) []map[string]any {
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, convID, author, senderType, text, delivery string
		var clientID, botID *string
		var attRaw, repRaw, metaRaw []byte
		var sys bool
		var seq int
		var cr time.Time
		var ed, del *time.Time
		if rows.Scan(&id, &convID, &clientID, &author, &senderType, &botID, &text, &attRaw, &sys, &repRaw, &delivery, &seq, &metaRaw, &cr, &ed, &del) == nil {
			var atts, rep, meta any
			_ = json.Unmarshal(attRaw, &atts)
			if len(repRaw) > 0 {
				_ = json.Unmarshal(repRaw, &rep)
			}
			_ = json.Unmarshal(metaRaw, &meta)
			out = append(out, map[string]any{
				"id": id, "conversationId": convID, "clientId": clientID, "author": author,
				"senderType": senderType, "botIdentityId": botID, "text": text,
				"attachments": atts, "system": sys, "replyTo": rep, "deliveryStatus": delivery,
				"serverSequence": seq, "metadata": meta, "createdAt": httpapi.FormatISO(cr),
				"editedAt": httpapi.FormatISOPtr(ed), "deletedAt": httpapi.FormatISOPtr(del),
			})
		}
	}
	return out
}
