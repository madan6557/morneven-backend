package httpapi

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecovererReturnsJSON500WithCORS(t *testing.T) {
	handler := CORSMiddleware(func(origin string) bool { return origin == "https://morneven.com" })(
		Recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic("boom")
		})),
	)
	req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
	req.Header.Set("Origin", "https://morneven.com")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://morneven.com" {
		t.Fatalf("missing CORS header: %v", rec.Header())
	}
	if !strings.Contains(rec.Body.String(), `"INTERNAL_SERVER_ERROR"`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func TestPublicEdgeCacheSkipsNon200(t *testing.T) {
	h401 := PublicEdgeCache(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Fail(w, http.StatusUnauthorized, "Missing token", "UNAUTHORIZED")
	}))
	rec401 := httptest.NewRecorder()
	h401.ServeHTTP(rec401, httptest.NewRequest(http.MethodGet, "/api/projects", nil))
	if cc := rec401.Header().Get("Cache-Control"); cc != "" {
		t.Fatalf("expected empty Cache-Control on 401, got %q", cc)
	}

	h200 := PublicEdgeCache(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		OK(w, map[string]any{"ok": true})
	}))
	rec200 := httptest.NewRecorder()
	h200.ServeHTTP(rec200, httptest.NewRequest(http.MethodGet, "/api/projects", nil))
	if cc := rec200.Header().Get("Cache-Control"); !strings.Contains(cc, "public") {
		t.Fatalf("expected public Cache-Control on 200, got %q", cc)
	}
}

func TestCompressionMiddlewareHandlesNoWriteAnd204(t *testing.T) {
	hEmpty := CompressionMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Intentionally write nothing.
	}))
	req := httptest.NewRequest(http.MethodGet, "/empty", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	hEmpty.ServeHTTP(rec, req)
	if rec.Body.Len() != 0 {
		t.Fatalf("expected 0 bytes when handler writes nothing, got %d", rec.Body.Len())
	}

	h204 := CompressionMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req2 := httptest.NewRequest(http.MethodOptions, "/opt", nil)
	req2.Header.Set("Accept-Encoding", "gzip")
	rec2 := httptest.NewRecorder()
	h204.ServeHTTP(rec2, req2)
	if rec2.Header().Get("Content-Encoding") != "" {
		t.Fatalf("expected no Content-Encoding on 204, got %q", rec2.Header().Get("Content-Encoding"))
	}
	if rec2.Body.Len() != 0 {
		t.Fatalf("expected empty body on 204, got %d", rec2.Body.Len())
	}

	hOK := CompressionMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		OK(w, map[string]string{"hello": "world"})
	}))
	req3 := httptest.NewRequest(http.MethodGet, "/ok", nil)
	req3.Header.Set("Accept-Encoding", "gzip")
	rec3 := httptest.NewRecorder()
	hOK.ServeHTTP(rec3, req3)
	if rec3.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", rec3.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(rec3.Body)
	if err != nil {
		t.Fatalf("invalid gzip body: %v", err)
	}
	defer gr.Close()
	body, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("gzip read failed: %v", err)
	}
	if !strings.Contains(string(body), `"hello":"world"`) {
		t.Fatalf("unexpected decoded body: %s", string(body))
	}
}
