package db

import (
	"net/url"
	"testing"
)

func TestSanitizeDatabaseURL(t *testing.T) {
	cases := []struct {
		name         string
		in           string
		wantSearch   string
		wantSSL      string
		wantNoPrisma bool
	}{
		{
			name:         "prisma schema public",
			in:           "postgresql://postgres:postgres@localhost:5432/morneven?schema=public",
			wantSearch:   "public",
			wantNoPrisma: true,
		},
		{
			name:         "custom schema with sslmode and connection_limit",
			in:           "postgresql://u:p@db.internal:5432/app?schema=custom&sslmode=disable&connection_limit=5&pool_timeout=10&pgbouncer=true&statement_cache_size=0&socket_timeout=5",
			wantSearch:   "custom",
			wantSSL:      "disable",
			wantNoPrisma: true,
		},
		{
			name:         "plain url unchanged",
			in:           "postgresql://postgres:postgres@localhost:5432/morneven",
			wantNoPrisma: true,
		},
		{
			name:         "existing search_path preserved",
			in:           "postgresql://u:p@localhost:5432/app?schema=public&search_path=myschema",
			wantSearch:   "myschema",
			wantNoPrisma: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeDatabaseURL(tc.in)
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("parse sanitized url: %v", err)
			}
			q := u.Query()
			if tc.wantNoPrisma {
				for _, k := range []string{"schema", "connection_limit", "pool_timeout", "pgbouncer", "statement_cache_size", "socket_timeout"} {
					if q.Has(k) {
						t.Errorf("expected Prisma param %q removed, got URL %s", k, got)
					}
				}
			}
			if q.Get("search_path") != tc.wantSearch {
				t.Errorf("search_path = %q, want %q (url=%s)", q.Get("search_path"), tc.wantSearch, got)
			}
			if tc.wantSSL != "" && q.Get("sslmode") != tc.wantSSL {
				t.Errorf("sslmode = %q, want %q", q.Get("sslmode"), tc.wantSSL)
			}
		})
	}
}
