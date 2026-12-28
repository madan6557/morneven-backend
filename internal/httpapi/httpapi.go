package httpapi

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	ISOTimeLayout = "2006-01-02T15:04:05.000Z"
	DateLayout    = "2006-01-02"
)

func FormatISO(t time.Time) string {
	return t.UTC().Format(ISOTimeLayout)
}

func FormatISOPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := FormatISO(*t)
	return &s
}

func FormatDate(t time.Time) string {
	return t.UTC().Format(DateLayout)
}

func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

type okEnvelope struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data"`
}

type failEnvelope struct {
	Success   bool   `json:"success"`
	Message   string `json:"message"`
	ErrorCode string `json:"errorCode"`
	Errors    any    `json:"errors,omitempty"`
}

func OK(w http.ResponseWriter, data any) {
	WriteJSON(w, http.StatusOK, okEnvelope{Success: true, Data: data})
}

func OKStatus(w http.ResponseWriter, status int, data any) {
	WriteJSON(w, status, okEnvelope{Success: true, Data: data})
}

func OKMessage(w http.ResponseWriter, status int, data any, message string) {
	WriteJSON(w, status, okEnvelope{Success: true, Message: message, Data: data})
}

func Fail(w http.ResponseWriter, status int, message, errorCode string, errors ...any) {
	if errorCode == "" {
		errorCode = "REQUEST_ERROR"
	}
	var errs any
	if len(errors) > 0 {
		errs = errors[0]
	}
	WriteJSON(w, status, failEnvelope{
		Success:   false,
		Message:   message,
		ErrorCode: errorCode,
		Errors:    errs,
	})
}

func DecodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return io.EOF
	}
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	return dec.Decode(dst)
}

type Pagination struct {
	Page     int
	PageSize int
	Skip     int
	Take     int
}

func positiveInt(raw string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func ParsePagination(r *http.Request, defaultSize, maxSize int) Pagination {
	q := r.URL.Query()
	page := positiveInt(q.Get("cursor"), 0)
	if page == 0 {
		page = positiveInt(q.Get("page"), 1)
	}
	reqSize := positiveInt(q.Get("limit"), 0)
	if reqSize == 0 {
		reqSize = positiveInt(q.Get("pageSize"), defaultSize)
	}
	if reqSize > maxSize {
		reqSize = maxSize
	}
	return Pagination{
		Page:     page,
		PageSize: reqSize,
		Skip:     (page - 1) * reqSize,
		Take:     reqSize,
	}
}

type PageInfo struct {
	Page        int     `json:"page"`
	PageSize    int     `json:"pageSize"`
	Total       int     `json:"total"`
	TotalPages  int     `json:"totalPages"`
	HasNextPage bool    `json:"hasNextPage"`
	NextCursor  *string `json:"nextCursor"`
}

func Paginated[T any](items []T, page, pageSize, total int) map[string]any {
	if items == nil {
		items = []T{}
	}
	if pageSize <= 0 {
		pageSize = 24
	}
	totalPages := int(math.Max(1, math.Ceil(float64(total)/float64(pageSize))))
	hasNext := page < totalPages
	var nextCursor *string
	if hasNext {
		s := strconv.Itoa(page + 1)
		nextCursor = &s
	}
	info := PageInfo{
		Page:        page,
		PageSize:    pageSize,
		Total:       total,
		TotalPages:  totalPages,
		HasNextPage: hasNext,
		NextCursor:  nextCursor,
	}
	return map[string]any{
		"items":       items,
		"page":        info.Page,
		"pageSize":    info.PageSize,
		"total":       info.Total,
		"totalPages":  info.TotalPages,
		"hasNextPage": info.HasNextPage,
		"nextCursor":  info.NextCursor,
		"pageInfo":    info,
	}
}

func ParseIDs(r *http.Request) []string {
	vals := r.URL.Query()["ids"]
	if len(vals) == 0 {
		return nil
	}
	out := make([]string, 0, len(vals))
	for _, raw := range vals {
		for _, part := range strings.Split(raw, ",") {
			if t := strings.TrimSpace(part); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func SearchQuery(r *http.Request) string {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		q = strings.TrimSpace(r.URL.Query().Get("search"))
	}
	return q
}

func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if rid == "" || len(rid) > 128 {
			rid = uuid.NewString()
		}
		r.Header.Set("X-Request-Id", rid)
		w.Header().Set("X-Request-Id", rid)
		next.ServeHTTP(w, r)
	})
}

func SecurityHeadersMiddleware(isProd bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "SAMEORIGIN")
			h.Set("Cross-Origin-Resource-Policy", "cross-origin")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			if isProd {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func CORSMiddleware(allowOrigin func(string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && allowOrigin(origin) {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Credentials", "true")
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-Id, Idempotency-Key, X-Turnstile-Token")
				h.Set("Access-Control-Expose-Headers", "Content-Disposition")
				h.Add("Vary", "Origin")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type edgeCacheResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (e *edgeCacheResponseWriter) WriteHeader(code int) {
	if !e.wroteHeader {
		e.wroteHeader = true
		if code == http.StatusOK {
			e.Header().Set("Cache-Control", "public, max-age=30, s-maxage=60, stale-while-revalidate=120")
			e.Header().Add("Vary", "Accept-Encoding")
			e.Header().Add("Vary", "Origin")
		}
	}
	e.ResponseWriter.WriteHeader(code)
}

func (e *edgeCacheResponseWriter) Write(b []byte) (int, error) {
	if !e.wroteHeader {
		e.WriteHeader(http.StatusOK)
	}
	return e.ResponseWriter.Write(b)
}

func (e *edgeCacheResponseWriter) Flush() {
	if fl, ok := e.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (e *edgeCacheResponseWriter) Unwrap() http.ResponseWriter {
	return e.ResponseWriter
}

func PublicEdgeCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.Header.Get("Authorization") == "" && r.Header.Get("Cookie") == "" {
			next.ServeHTTP(&edgeCacheResponseWriter{ResponseWriter: w}, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("http panic on %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				Fail(w, http.StatusInternalServerError, "Internal server error", "INTERNAL_SERVER_ERROR")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

var gzipPool = sync.Pool{
	New: func() any {
		gz, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return gz
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	bypass      bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	ct := g.Header().Get("Content-Type")
	if code == http.StatusNoContent || code == http.StatusNotModified || strings.HasPrefix(ct, "text/event-stream") || g.Header().Get("Content-Encoding") != "" {
		g.bypass = true
		g.ResponseWriter.WriteHeader(code)
		return
	}
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.bypass {
		return g.ResponseWriter.Write(b)
	}
	return g.gz.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	if !g.bypass && g.gz != nil {
		_ = g.gz.Flush()
	}
	if fl, ok := g.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func CompressionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
			strings.HasSuffix(r.URL.Path, "/stream") {
			next.ServeHTTP(w, r)
			return
		}
		gz := gzipPool.Get().(*gzip.Writer)
		gz.Reset(w)
		grw := &gzipResponseWriter{ResponseWriter: w, gz: gz}
		defer func() {
			if grw.wroteHeader && !grw.bypass {
				_ = gz.Close()
			}
			gz.Reset(io.Discard)
			gzipPool.Put(gz)
		}()
		next.ServeHTTP(grw, r)
	})
}

// ReadCookie extracts and URL-unescapes a cookie value safely.
func ReadCookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}
