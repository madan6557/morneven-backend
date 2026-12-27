package security

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

var (
	sqliPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bunion\b.{0,40}\bselect\b`),
		regexp.MustCompile(`(?i)\bor\b\s+['"]?\d+['"]?\s*=\s*['"]?\d+`),
		regexp.MustCompile(`(?i)\bdrop\s+table\b`),
		regexp.MustCompile(`(?i)\binformation_schema\b`),
	}
	xssPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)<\s*script\b`),
		regexp.MustCompile(`(?i)\bjavascript\s*:`),
		regexp.MustCompile(`(?i)\bon(?:error|load|mouseover|focus)\s*=`),
		regexp.MustCompile(`(?i)<\s*iframe\b`),
	}
	pathTraversalPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\.\.[/\\]`),
		regexp.MustCompile(`(?i)%2e%2e%2f`),
		regexp.MustCompile(`(?i)%2e%2e%5c`),
		regexp.MustCompile(`(?i)%252e%252e`),
	}
	commandPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i);\s*(?:cat|curl|wget|bash|sh|cmd|powershell)\b`),
		regexp.MustCompile("(?i)\\|\\s*(?:cat|curl|wget|bash|sh|cmd|powershell)\\b"),
		regexp.MustCompile("(?i)`[^`]*(?:curl|wget|bash|powershell)[^`]*`"),
	}
	percentHexRe   = regexp.MustCompile(`%([0-9a-fA-F]{2})`)
	sqlCommentRe   = regexp.MustCompile(`/\*[\s\S]{0,64}?\*/`)
	sensitiveRoute = regexp.MustCompile(`(?i)/(?:mgmt|management|settings|command-center|security|files/upload)`)
)

func matchAny(text string, patterns []*regexp.Regexp) bool {
	for _, p := range patterns {
		if p.MatchString(text) {
			return true
		}
	}
	return false
}

// NormalizeForInspection applies two-pass URL decode, Unicode NFKC, null-byte strip, and SQL inline comment removal.
func NormalizeForInspection(raw string) string {
	text := raw
	for pass := 0; pass < 2; pass++ {
		if !strings.Contains(text, "%") {
			break
		}
		if decoded, err := url.PathUnescape(text); err == nil {
			if decoded == text {
				break
			}
			text = decoded
		} else {
			partial := percentHexRe.ReplaceAllStringFunc(text, func(m string) string {
				v, e := strconv.ParseUint(m[1:], 16, 8)
				if e != nil {
					return m
				}
				return string(byte(v))
			})
			if partial == text {
				break
			}
			text = partial
		}
	}
	text = norm.NFKC.String(text)
	text = strings.ReplaceAll(text, "\x00", "")
	text = sqlCommentRe.ReplaceAllString(text, "")
	return text
}

func EvaluateRequestRisk(r *http.Request, bodyPreview string) (int, []Signal) {
	signals := []Signal{}
	rawURL := r.URL.RequestURI()
	query := r.URL.RawQuery
	if len(bodyPreview) > 12000 {
		bodyPreview = bodyPreview[:12000]
	}
	rawText := rawURL + "\n" + query + "\n" + bodyPreview
	scanText := rawText + "\n" + NormalizeForInspection(rawText)

	if matchAny(scanText, sqliPatterns) {
		signals = append(signals, Signal{Key: "injection.sql", Severity: "high", Score: 45, Detail: "SQL injection probe pattern"})
	}
	if matchAny(scanText, xssPatterns) {
		signals = append(signals, Signal{Key: "injection.xss", Severity: "high", Score: 45, Detail: "XSS probe pattern"})
	}
	if matchAny(scanText, pathTraversalPatterns) {
		signals = append(signals, Signal{Key: "path.traversal", Severity: "high", Score: 45, Detail: "Path traversal probe pattern"})
	}
	if matchAny(scanText, commandPatterns) {
		signals = append(signals, Signal{Key: "command.probe", Severity: "critical", Score: 70, Detail: "Command injection probe pattern"})
	}

	hasBearer := strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !hasBearer && sensitiveRoute.MatchString(rawURL) {
		signals = append(signals, Signal{Key: "anonymous.sensitive-route", Severity: "medium", Score: 20})
	}
	if r.ContentLength > 1024*1024 {
		signals = append(signals, Signal{Key: "request.large-body", Severity: "medium", Score: 20})
	}

	score := 0
	for _, s := range signals {
		score += s.Score
	}
	if score > 100 {
		score = 100
	}
	return score, signals
}
