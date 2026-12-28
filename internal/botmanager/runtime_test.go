package botmanager

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"morneven.com/backend/internal/config"
)

func TestIsInternalRuntimeHostAndProxyBypass(t *testing.T) {
	internal := []string{
		"http://zeroclaw:8080/api/morneven/status",
		"http://morneven-zeroclaw:8080/api/morneven/status",
		"http://zeroclaw.railway.internal:8080/api/morneven/status",
		"http://localhost:8080/api/morneven/status",
		"http://service.local:8080/api/morneven/status",
		"http://127.0.0.1:8080/api/morneven/status",
		"http://10.0.0.5:8080/api/morneven/status",
		"http://172.18.0.4:8080/api/morneven/status",
		"http://192.168.1.20:8080/api/morneven/status",
	}
	for _, raw := range internal {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("bad url %s: %v", raw, err)
		}
		if !isInternalRuntimeHost(req.URL.Hostname()) {
			t.Fatalf("expected %s to be treated as internal runtime host", raw)
		}
		proxyURL, err := runtimeProxyFunc(req)
		if err != nil || proxyURL != nil {
			t.Fatalf("expected nil proxy for internal url %s, got %v (err=%v)", raw, proxyURL, err)
		}
	}

	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:3128")
	extReq, _ := http.NewRequest(http.MethodGet, "https://api.openai.com/v1/models", nil)
	if isInternalRuntimeHost(extReq.URL.Hostname()) {
		t.Fatalf("expected api.openai.com to be external")
	}
	proxyURL, err := runtimeProxyFunc(extReq)
	if err != nil || proxyURL == nil || proxyURL.String() != "http://127.0.0.1:3128" {
		t.Fatalf("expected HTTPS_PROXY for external URL, got %v (err=%v)", proxyURL, err)
	}
}

func TestRuntimeBaseURLCandidates(t *testing.T) {
	cands := runtimeBaseURLCandidates("https://zeroclaw.railway.internal/")
	if len(cands) < 3 {
		t.Fatalf("expected railway internal candidates with http and :8080, got %v", cands)
	}
	if cands[0] != "https://zeroclaw.railway.internal" || cands[1] != "http://zeroclaw.railway.internal" || cands[2] != "http://zeroclaw.railway.internal:8080" {
		t.Fatalf("unexpected candidates: %v", cands)
	}
}

func TestCallRuntimeServiceAndStatusCache(t *testing.T) {
	var hits int
	var gotHeader string
	var gotPath string
	var gotMethod string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		gotHeader = r.Header.Get(mornevenReloadTokenHeader)
		gotPath = r.URL.Path
		gotMethod = r.Method
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		if r.URL.Path == "/api/morneven/status" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"gateway": map[string]any{
					"state":  "running",
					"uptime": 42,
				},
			})
			return
		}
		if r.URL.Path == "/api/morneven/runtimes/id-sola/gateway/stop" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"action": "stop",
				"gateway": map[string]any{
					"state": "stopped",
				},
			})
			return
		}
		if r.URL.Path == "/api/morneven/missing" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()

	cfg := &config.Config{
		ZeroClawBaseURL:     srv.URL,
		ZeroClawReloadToken: "test-reload-token-123456",
	}
	rc := newRuntimeController(cfg, nil)

	// First status fetch hits server
	st, err := rc.getRuntimeStatus(context.Background(), false)
	if err != nil {
		t.Fatalf("getRuntimeStatus failed: %v", err)
	}
	if gotHeader != cfg.ZeroClawReloadToken {
		t.Fatalf("expected %s header, got %q", mornevenReloadTokenHeader, gotHeader)
	}
	if gotPath != "/api/morneven/status" || gotMethod != http.MethodGet {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	stMap := asMap(st)
	if asMap(stMap["gateway"])["state"] != "running" {
		t.Fatalf("unexpected status payload: %+v", st)
	}

	// Second call hits cache
	_, err = rc.getRuntimeStatus(context.Background(), false)
	if err != nil || hits != 1 {
		t.Fatalf("expected cached status hit (hits=1), got hits=%d err=%v", hits, err)
	}

	// Force bypasses cache
	_, err = rc.getRuntimeStatus(context.Background(), true)
	if err != nil || hits != 2 {
		t.Fatalf("expected forced refresh (hits=2), got hits=%d err=%v", hits, err)
	}

	// allowNotFound returns 404 without error
	_, status, err := rc.callRuntimeService(context.Background(), http.MethodGet, "/api/morneven/missing", nil, true)
	if err != nil || status != http.StatusNotFound {
		t.Fatalf("expected 404 allowed, got status=%d err=%v", status, err)
	}

	// Non-2xx returns parsed error message
	_, _, err = rc.callRuntimeService(context.Background(), http.MethodGet, "/api/morneven/fail", nil, false)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected error containing 'boom', got %v", err)
	}

	// Stop action hits /api/morneven/runtimes/{id}/gateway/stop (no DB check needed for stop)
	// Note: writeBotAudit uses rc.pool so we only test callRuntimeService directly here when pool==nil.
	resp, status, err := rc.callRuntimeService(context.Background(), http.MethodPost, "/api/morneven/runtimes/id-sola/gateway/stop", map[string]any{
		"requestedBy": "Miky",
		"source":      "manual",
	}, false)
	if err != nil || status != http.StatusOK {
		t.Fatalf("stop call failed: status=%d err=%v", status, err)
	}
	if gotPath != "/api/morneven/runtimes/id-sola/gateway/stop" || gotMethod != http.MethodPost {
		t.Fatalf("unexpected stop path/method: %s %s", gotMethod, gotPath)
	}
	if gotBody["requestedBy"] != "Miky" || gotBody["source"] != "manual" {
		t.Fatalf("unexpected stop body: %+v", gotBody)
	}
	if asMap(asMap(resp)["gateway"])["state"] != "stopped" {
		t.Fatalf("unexpected stop response: %+v", resp)
	}
	_ = url.URL{}
}

func TestSecretHandlingAndOwnerOnlyChannels(t *testing.T) {
	encKey := "test-bot-manager-encryption-key-32-chars-min"
	rawChannels := map[string]any{
		"telegram": map[string]any{
			"enabled":    true,
			"bot_token":  "123456789:ABCdefGHIjklMNOpqrsTUVwxyz",
			"owner_ids":  []any{"42001"},
			"owner_only": true,
			"allow_from": []any{"99999", "42001"},
		},
	}
	norm := normalizeChannelConfigAliases(rawChannels)
	enc := encryptSensitiveConfig(encKey, norm, map[string]any{}, "")

	// Sanitized view must never leak token plaintext
	sanitized := sanitizeSensitiveConfig(enc, "")
	sanJSON, _ := json.Marshal(sanitized)
	if strings.Contains(string(sanJSON), "ABCdefGHIjklMNO") {
		t.Fatalf("sanitized config leaked plaintext token: %s", string(sanJSON))
	}
	tgSan := asMap(asMap(sanitized)["telegram"])
	tokMarker := asMap(tgSan["token"])
	if tokMarker[publicSecretFlag] != true || tokMarker["configured"] != true {
		t.Fatalf("expected public secret marker, got %+v", tokMarker)
	}

	// Merging UI submission containing public marker must preserve encrypted envelope
	submitted := map[string]any{
		"telegram": map[string]any{
			"enabled": true,
			"token":   tokMarker,
		},
	}
	merged := mergeSubmittedSecretsForStorage(encKey, enc, submitted, "")
	mergedTG := asMap(asMap(merged)["telegram"])
	if !isEncryptedSecretEnvelope(mergedTG["token"]) {
		t.Fatalf("expected encrypted envelope preserved, got %+v", mergedTG["token"])
	}

	// Decryption restores original token and ownerOnly restricts allowFrom to ownerIds
	dec, err := decryptSensitiveConfig(encKey, merged, "")
	if err != nil {
		t.Fatalf("decryptSensitiveConfig failed: %v", err)
	}
	rtChannels := asMap(applyChannelOwnerOnlyForRuntime(dec))
	rtTG := asMap(rtChannels["telegram"])
	if rtTG["token"] != "123456789:ABCdefGHIjklMNOpqrsTUVwxyz" {
		t.Fatalf("unexpected decrypted token: %v", rtTG["token"])
	}
	allowFrom := asStringSlice(rtTG["allowFrom"])
	if len(allowFrom) != 1 || allowFrom[0] != "42001" {
		t.Fatalf("expected ownerOnly allowFrom=[42001], got %v", allowFrom)
	}
}

func TestBuildZeroClawTranslationAndSummary(t *testing.T) {
	prov := "openrouter"
	ident := dbIdentity{
		ID:              "ident-1",
		Slug:            "sola",
		Name:            "Sola",
		RoleTitle:       "Operator",
		Description:     "Primary assistant",
		IsActive:        true,
		IsMain:          true,
		RuntimeProvider: &prov,
		Channels: map[string]any{
			"telegram": map[string]any{
				"enabled":   true,
				"ownerIds":  []any{"42001"},
				"ownerOnly": true,
			},
		},
		Settings: map[string]any{},
	}
	files := []runtimeFilePayload{
		{
			ID:          "f1",
			Path:        "cron/morning.json",
			Kind:        "cron",
			ContentType: "application/json",
			Content:     `{"id":"Morning Check","schedule":{"expr":"0 8 * * *","tz":"Asia/Singapore"},"prompt":"Check status","channel":"telegram","to":"-100123"}`,
		},
		{
			ID:          "f2",
			Path:        "memory/notes.md",
			Kind:        "memory",
			ContentType: "text/markdown",
			Content:     "Remember this.",
		},
	}
	tr := buildZeroClawTranslation(
		ident,
		&dbProviderAccount{ID: "acc-1", Name: "main-or"},
		map[string]any{"openrouter": map[string]any{"apiKey": "sk-test", "modelId": "anthropic/claude-sonnet-4"}},
		ident.Channels,
		ident.Settings,
		files,
		defaultGeneralConfig(),
	)
	audit := asMap(tr["audit"])
	if audit["canonicalFileCount"] != len(zeroClawRequiredRoots) {
		t.Fatalf("expected %d canonical files, got %v", len(zeroClawRequiredRoots), audit["canonicalFileCount"])
	}
	if audit["cronJobCount"] != 1 || audit["memoryReferenceCount"] != 1 {
		t.Fatalf("unexpected audit counts: %+v", audit)
	}
	canonFiles := tr["canonicalFiles"].([]runtimeFilePayload)
	var agentsContent string
	for _, f := range canonFiles {
		if f.Path == "AGENTS.md" {
			agentsContent = f.Content
		}
	}
	if !strings.Contains(agentsContent, zeroClawReasoningGuardStart) {
		t.Fatalf("expected AGENTS.md to include ZeroClaw reasoning guard")
	}

	bundle := map[string]any{
		"version":        3,
		"generatedAt":    "2026-12-28T00:00:00.000Z",
		"mode":           "single-active-personality",
		"activeIdentity": serializeDBIdentity(ident),
		"identities":     []map[string]any{{"identity": serializeDBIdentity(ident)}},
		"credentials":    map[string]any{"openrouter": map[string]any{}},
		"files":          files,
		"zeroclaw": map[string]any{
			"translationVersion": 1,
			"identityCount":      1,
			"identities":         []map[string]any{{"identityId": "ident-1"}},
		},
	}
	sum := summarizeRuntimeBundle(bundle)
	if sum["version"] != 3 || sum["fileCount"] != 2 || sum["identityCount"] != 1 {
		t.Fatalf("unexpected bundle summary: %+v", sum)
	}
	if asMap(sum["activeIdentity"])["name"] != "Sola" {
		t.Fatalf("expected activeIdentity.name=Sola, got %+v", sum["activeIdentity"])
	}
}
