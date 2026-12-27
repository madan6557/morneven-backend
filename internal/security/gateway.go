package security

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"morneven.com/backend/internal/httpapi"
)

const maxURLLength = 4096

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func (sr *statusRecorder) Flush() {
	if fl, ok := sr.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func GatewayMiddleware(policy *Policy, defense *ActiveDefense, auditor *Auditor) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sc := NewRequestContext(policy, r)
			r = r.WithContext(WithRequestContext(r.Context(), sc))

			if !policy.Enabled {
				next.ServeHTTP(w, r)
				return
			}

			if block := defense.FindRequestBlock(sc); block != nil {
				auditor.Record(sc, EventInput{
					Action:   "active-defense.block.hit",
					Severity: "high",
					Decision: "deny",
					Metadata: map[string]any{"blockId": block.ID, "reason": block.Reason},
				})
				httpapi.Fail(w, http.StatusForbidden, "Request blocked by security policy", "SECURITY_BLOCKED")
				return
			}

			if len(r.URL.RequestURI()) > maxURLLength {
				defense.RecordStrike(sc.IPHash, "Oversized request URL", 2)
				httpapi.Fail(w, http.StatusRequestURITooLong, "Request URI too long", "URI_TOO_LONG")
				return
			}

			bodyPreview := ""
			ct := strings.ToLower(r.Header.Get("Content-Type"))
			if r.Body != nil && strings.Contains(ct, "application/json") && r.ContentLength >= 0 && r.ContentLength <= 32768 {
				raw, err := io.ReadAll(io.LimitReader(r.Body, 32768))
				if err == nil {
					bodyPreview = string(raw)
					r.Body = io.NopCloser(bytes.NewReader(raw))
				}
			}

			score, signals := EvaluateRequestRisk(r, bodyPreview)
			sc.RiskScore = score
			sc.Signals = signals

			if policy.Features.Audit && score >= 20 {
				sev := "medium"
				if score >= 70 {
					sev = "high"
				}
				auditor.Record(sc, EventInput{
					Action:   "request.risk.detected",
					Severity: sev,
					Decision: "audit",
				})
			}

			if score >= 45 && score < 70 && sc.IPHash != "" {
				defense.RecordStrike(sc.IPHash, "Repeated high-risk probe", 2)
			}

			if policy.Features.BlockHighRiskRequests && score >= 70 {
				if policy.Features.ActiveDefense && sc.IPHash != "" {
					defense.BanInMemory(SubjectIP, sc.IPHash, "High risk request pattern", "high", 0)
				}
				auditor.Record(sc, EventInput{
					Action:   "request.risk.blocked",
					Severity: "high",
					Decision: "deny",
				})
				httpapi.Fail(w, http.StatusForbidden, "Request blocked by security policy", "SECURITY_BLOCKED")
				return
			}

			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			if policy.Features.Audit && (rec.status == http.StatusUnauthorized || rec.status == http.StatusForbidden || rec.status == http.StatusTooManyRequests) {
				action := "request.unauthorized"
				sev := "low"
				if rec.status == http.StatusForbidden {
					action = "request.forbidden"
				} else if rec.status == http.StatusTooManyRequests {
					action = "request.rate-limited"
					sev = "medium"
				}
				auditor.Record(sc, EventInput{
					Action:   action,
					Severity: sev,
					Decision: "deny",
					Metadata: map[string]any{"status": rec.status},
				})
			}
		})
	}
}
