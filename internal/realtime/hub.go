package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
)

type client struct {
	conn      *websocket.Conn
	username  string
	sessionID string
	ipHash    string
	send      chan []byte
}

type Hub struct {
	cfg     *config.Config
	mu      sync.RWMutex
	clients map[*client]struct{}
	byIP    map[string]int
	lastSeen map[string]time.Time
}

func NewHub(cfg *config.Config) *Hub {
	return &Hub{
		cfg:      cfg,
		clients:  make(map[*client]struct{}),
		byIP:     make(map[string]int),
		lastSeen: make(map[string]time.Time),
	}
}

func (h *Hub) Presence(username string) (bool, string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if c.username == username {
			return true, httpapi.FormatISO(time.Now())
		}
	}
	if t, ok := h.lastSeen[username]; ok {
		return false, httpapi.FormatISO(t)
	}
	return false, ""
}

func (h *Hub) EmitToUser(username, event string, payload any) {
	raw, err := json.Marshal(map[string]any{"event": event, "data": payload})
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if c.username == username {
			select {
			case c.send <- raw:
			default:
			}
		}
	}
}

func (h *Hub) Broadcast(event string, payload any) {
	raw, err := json.Marshal(map[string]any{"event": event, "data": payload})
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		select {
		case c.send <- raw:
		default:
		}
	}
}

func (h *Hub) InvalidateSession(username, sessionID, reason string) {
	raw, _ := json.Marshal(map[string]any{"event": "session.invalidated", "data": map[string]any{"sessionId": sessionID, "reason": reason}})
	h.mu.RLock()
	var victims []*client
	for c := range h.clients {
		if (username == "" || c.username == username) && (sessionID == "" || c.sessionID == sessionID) {
			victims = append(victims, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range victims {
		select {
		case c.send <- raw:
		default:
		}
		_ = c.conn.Close(websocket.StatusPolicyViolation, reason)
	}
}

func (h *Hub) HandleWS(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if tok == "" {
		tok = httpapi.ReadCookie(r, "morneven_access_token")
	}
	u, err := auth.ParseAccessToken(h.cfg.JWTAccessSecret, tok)
	if err != nil || u.ID == "guest" {
		httpapi.Fail(w, http.StatusUnauthorized, "Unauthorized", "UNAUTHORIZED")
		return
	}
	sc := security.FromContext(r.Context())
	ipHash := ""
	if sc != nil {
		ipHash = sc.IPHash
	}

	h.mu.Lock()
	if len(h.clients) >= h.cfg.WSMaxConnTotal || (ipHash != "" && h.byIP[ipHash] >= h.cfg.WSMaxConnPerIP) {
		h.mu.Unlock()
		httpapi.Fail(w, http.StatusTooManyRequests, "WebSocket connection limit reached", "WS_LIMIT")
		return
	}
	h.mu.Unlock()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	c := &client{conn: conn, username: u.Username, sessionID: u.SessionID, ipHash: ipHash, send: make(chan []byte, 32)}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	if ipHash != "" {
		h.byIP[ipHash]++
	}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.clients, c)
		if ipHash != "" {
			h.byIP[ipHash]--
			if h.byIP[ipHash] <= 0 {
				delete(h.byIP, ipHash)
			}
		}
		h.lastSeen[c.username] = time.Now().UTC()
		h.mu.Unlock()
		_ = conn.Close(websocket.StatusNormalClosure, "bye")
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-c.send:
				wCtx, wCancel := context.WithTimeout(ctx, 5*time.Second)
				err := conn.Write(wCtx, websocket.MessageText, msg)
				wCancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	for {
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
	}
}

func (h *Hub) CloseAll() {
	h.mu.Lock()
	var list []*client
	for c := range h.clients {
		list = append(list, c)
	}
	h.clients = make(map[*client]struct{})
	h.mu.Unlock()
	for _, c := range list {
		_ = c.conn.Close(websocket.StatusGoingAway, "server shutting down")
	}
}
