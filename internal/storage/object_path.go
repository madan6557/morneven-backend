package storage

import (
	"net/url"
	"strings"
)

var allowedFolders = map[string]bool{
	"gallery":     true,
	"lore":        true,
	"projects":    true,
	"news":        true,
	"map":         true,
	"chat":        true,
	"bot-manager": true,
	"exports":     true,
	"uploads":     true,
}

var publicPrefixes = []string{
	"gallery/",
	"lore/",
	"projects/",
	"news/",
	"map/",
	"bot-manager/profiles/",
}

var archivePrefixes = []string{
	"backups/",
	"bot-manager/backups/",
	"exports/",
	"migrations/",
	"tmp/",
}

func NormalizeObjectPath(v string) string {
	return strings.TrimLeft(strings.TrimSpace(v), "/")
}

func IsSafeObjectPath(v string) bool {
	if v == "" || len(v) > 2048 || strings.Contains(v, "\\") {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	for _, seg := range strings.Split(v, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func IsAllowedObjectPath(v string) bool {
	root := strings.SplitN(v, "/", 2)[0]
	return allowedFolders[root]
}

func IsReadableObjectPath(v string) bool {
	n := NormalizeObjectPath(v)
	return IsSafeObjectPath(n) && IsAllowedObjectPath(n)
}

func IsPublicObjectPath(v string) bool {
	n := strings.ToLower(NormalizeObjectPath(v))
	if !IsSafeObjectPath(n) {
		return false
	}
	for _, p := range publicPrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

func IsArchiveObjectPath(v string) bool {
	n := strings.ToLower(NormalizeObjectPath(v))
	for _, p := range archivePrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

func IsBotWorkspaceObjectPath(v string) bool {
	return strings.HasPrefix(strings.ToLower(NormalizeObjectPath(v)), "bot-manager/workspace/")
}

func BuildObjectProxyURL(objectPath, apiBasePath string) string {
	if apiBasePath == "" {
		apiBasePath = "/api/files/object"
	}
	return apiBasePath + "?path=" + url.QueryEscape(NormalizeObjectPath(objectPath))
}
