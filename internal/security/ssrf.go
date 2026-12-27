package security

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

var blockedExactHosts = map[string]bool{
	"localhost":                 true,
	"localhost.localdomain":     true,
	"ip6-localhost":             true,
	"ip6-loopback":              true,
	"metadata.google.internal":  true,
	"metadata":                  true,
	"dokploy":                   true,
	"dokploy-postgres":          true,
	"dokploy-redis":             true,
	"dokploy-traefik":           true,
	"traefik":                   true,
	"postgres":                  true,
	"postgresql":                true,
	"redis":                     true,
	"morneven-opsd":             true,
	"morneven_opsd":             true,
	"filebrowser":               true,
	"morneven_filebrowser":      true,
	"cloudflared":               true,
	"morneven_cloudflared":      true,
	"zeroclaw":                  true,
	"host.docker.internal":      true,
	"gateway.docker.internal":   true,
}

var blockedSuffixes = []string{
	".localhost",
	".local",
	".localdomain",
	".internal",
	".home.arpa",
	".lan",
	".ts.net",
}

func IsPrivateOrReservedIP(rawIP string) bool {
	s := strings.TrimSpace(strings.ToLower(rawIP))
	s = strings.TrimPrefix(strings.TrimSuffix(s, "]"), "[")
	if idx := strings.IndexByte(s, '%'); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return true
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		a, b, c := v4[0], v4[1], v4[2]
		if a == 0 {
			return true
		}
		if a == 10 {
			return true
		}
		if a == 100 && b >= 64 && b <= 127 {
			return true
		}
		if a == 127 {
			return true
		}
		if a == 169 && b == 254 {
			return true
		}
		if a == 172 && b >= 16 && b <= 31 {
			return true
		}
		if a == 192 && b == 168 {
			return true
		}
		if a == 192 && b == 0 && (c == 0 || c == 2) {
			return true
		}
		if a == 198 && (b == 18 || b == 19) {
			return true
		}
		if a >= 224 {
			return true
		}
		return false
	}

	// IPv6
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	if ip[0]&0xfe == 0xfc { // fc00::/7 ULA
		return true
	}
	if strings.HasPrefix(s, "64:ff9b::") { // NAT64
		return true
	}
	return false
}

type OutboundURLOptions struct {
	AllowHTTP    bool
	AllowedHosts []string
	Timeout      time.Duration
}

func AssertSafeOutboundURL(ctx context.Context, rawURL string, opts OutboundURLOptions) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("blocked outbound request: invalid URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(opts.AllowHTTP && scheme == "http") {
		return nil, fmt.Errorf("blocked outbound request: unsupported protocol %s", scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("blocked outbound request: embedded credentials forbidden")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return nil, fmt.Errorf("blocked outbound request: missing host")
	}
	if blockedExactHosts[host] {
		return nil, fmt.Errorf("blocked outbound request: forbidden host %s", host)
	}
	for _, suf := range blockedSuffixes {
		if strings.HasSuffix(host, suf) {
			return nil, fmt.Errorf("blocked outbound request: forbidden domain %s", host)
		}
	}
	if len(opts.AllowedHosts) > 0 {
		allowed := false
		for _, a := range opts.AllowedHosts {
			ah := strings.ToLower(strings.TrimSpace(a))
			if ah != "" && (host == ah || strings.HasSuffix(host, "."+ah)) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("blocked outbound request: host not in allowlist")
		}
	}

	if ip := net.ParseIP(host); ip != nil {
		if IsPrivateOrReservedIP(host) {
			return nil, fmt.Errorf("blocked outbound request: private or reserved IP %s", host)
		}
		return u, nil
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("blocked outbound request: DNS resolution failed for %s", host)
	}
	for _, addr := range addrs {
		if IsPrivateOrReservedIP(addr.IP.String()) {
			return nil, fmt.Errorf("blocked outbound request: host resolves to private IP")
		}
	}
	return u, nil
}
