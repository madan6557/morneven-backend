package security

import (
	"context"
	"net/http/httptest"
	"testing"

	"morneven.com/backend/internal/config"
)

func testPolicy() *Policy {
	return NewPolicy(&config.Config{
		SecurityLevel:      5,
		SecurityHashPepper: "test-pepper-at-least-16-chars",
		SecurityBlockTTLMs: 900000,
		TrustCloudflare:    true,
		FileScanProvider:   "mock",
	})
}

func TestGetRequestIPTrustsCFConnectingIP(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("CF-Connecting-IP", "203.0.113.9")
	req.Header.Set("X-Forwarded-For", "198.51.100.7, 10.0.0.1")

	got := GetRequestIP(req, true)
	if got != "203.0.113.9" {
		t.Fatalf("expected 203.0.113.9, got %s", got)
	}
}

func TestGetRequestIPIgnoresSpoofedXFFWithoutCF(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.RemoteAddr = "10.0.0.5:9999"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")

	got := GetRequestIP(req, true)
	if got != "10.0.0.5" {
		t.Fatalf("expected 10.0.0.5, got %s", got)
	}
}

func TestActiveDefenseAutoBanAfterStrikes(t *testing.T) {
	p := testPolicy()
	ad := NewActiveDefense(p, nil)
	ipHash := HashValue(p.Cfg.SecurityHashPepper, "203.0.113.42")
	for i := 0; i < 4; i++ {
		if ad.RecordStrike(ipHash, "probe", 1) {
			t.Fatalf("banned too early at strike %d", i+1)
		}
	}
	if !ad.RecordStrike(ipHash, "probe", 1) {
		t.Fatalf("expected auto-ban on 5th strike")
	}
	if ad.FindBlockInMemory(SubjectIP, ipHash) == nil {
		t.Fatalf("expected active block in memory")
	}
}

func TestEvaluateRequestRiskCatchesObfuscatedAttacks(t *testing.T) {
	cases := []struct {
		name string
		url  string
		body string
		want string
	}{
		{"double-encoded sqli", "/api/lore?q=%2527%20UNION%20SELECT%20password", "", "injection.sql"},
		{"comment sqli", "/api/lore?q=UNION/**/SELECT%201", "", "injection.sql"},
		{"fullwidth xss", "/api/lore", "{\"text\":\"\uff1cscript\uff1ealert(1)\uff1c/script\uff1e\"}", "injection.xss"},
		{"path traversal", "/api/files?p=%252e%252e%252fetc/passwd", "", "path.traversal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", tc.url, nil)
			score, sigs := EvaluateRequestRisk(req, tc.body)
			if score < 45 {
				t.Fatalf("expected risk score >= 45, got %d (%v)", score, sigs)
			}
			found := false
			for _, s := range sigs {
				if s.Key == tc.want {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected signal %s, got %v", tc.want, sigs)
			}
		})
	}
}

func TestSSRFGuard(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "172.16.5.4", "192.168.1.1", "100.64.0.1", "169.254.169.254", "::1", "fc00::1"} {
		if !IsPrivateOrReservedIP(ip) {
			t.Fatalf("expected %s to be private/reserved", ip)
		}
	}
	if IsPrivateOrReservedIP("1.1.1.1") {
		t.Fatalf("expected 1.1.1.1 to be public")
	}
	ctx := context.Background()
	for _, bad := range []string{
		"http://example.com/",
		"https://postgres:5432/",
		"https://127.0.0.1/",
		"https://user:pass@1.1.1.1/",
	} {
		if _, err := AssertSafeOutboundURL(ctx, bad, OutboundURLOptions{}); err == nil {
			t.Fatalf("expected %s to be blocked", bad)
		}
	}
	if _, err := AssertSafeOutboundURL(ctx, "https://1.1.1.1/", OutboundURLOptions{}); err != nil {
		t.Fatalf("expected public HTTPS IP literal to be allowed, got %v", err)
	}
}

func TestFileScanner(t *testing.T) {
	if res := InspectFileBytes("evil.exe", "application/octet-stream", []byte{0x4d, 0x5a, 0x90, 0x00}); res.Verdict != VerdictBlocked {
		t.Fatalf("expected exe blocked, got %+v", res)
	}
	if res := InspectFileBytes("note.txt", "text/plain", []byte("<script>alert(1)</script>")); res.Verdict != VerdictBlocked {
		t.Fatalf("expected active web content blocked, got %+v", res)
	}
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00}
	if res := InspectFileBytes("ok.png", "image/png", png); res.Verdict != VerdictClean {
		t.Fatalf("expected png clean, got %+v", res)
	}
}

func TestToSafeMetadataRedactsSecrets(t *testing.T) {
	safe := ToSafeMetadata(map[string]any{
		"password": "secret",
		"nested":   map[string]any{"refreshToken": "tok", "note": "keep"},
	})
	if safe["password"] != "[redacted]" {
		t.Fatalf("expected password redacted")
	}
	nested := safe["nested"].(map[string]any)
	if nested["refreshToken"] != "[redacted]" || nested["note"] != "keep" {
		t.Fatalf("unexpected nested metadata: %+v", nested)
	}
}
