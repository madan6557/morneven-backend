package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var proxyHTTPClient = &http.Client{
	Timeout: 8 * time.Second,
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	},
}

func ProxyHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
		},
	}
}

type TurnstileResult struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes,omitempty"`
}

func VerifyTurnstile(ctx context.Context, secret, token, remoteIP string) TurnstileResult {
	if secret == "" {
		return TurnstileResult{Success: true}
	}
	form := url.Values{}
	form.Set("secret", secret)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return TurnstileResult{Success: false, ErrorCodes: []string{"request-error"}}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := proxyHTTPClient.Do(req)
	if err != nil {
		return TurnstileResult{Success: false, ErrorCodes: []string{"network-timeout"}}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return TurnstileResult{Success: false, ErrorCodes: []string{"http-" + http.StatusText(resp.StatusCode)}}
	}
	var res TurnstileResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return TurnstileResult{Success: false, ErrorCodes: []string{"invalid-response"}}
	}
	return res
}

func ExtractTurnstileToken(r *http.Request, body map[string]any) string {
	if body != nil {
		if t, ok := body["turnstileToken"].(string); ok && strings.TrimSpace(t) != "" {
			return strings.TrimSpace(t)
		}
		if t, ok := body["cf-turnstile-response"].(string); ok && strings.TrimSpace(t) != "" {
			return strings.TrimSpace(t)
		}
	}
	return strings.TrimSpace(r.Header.Get("X-Turnstile-Token"))
}
