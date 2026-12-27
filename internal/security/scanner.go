package security

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
)

type FileScanVerdict string

const (
	VerdictClean       FileScanVerdict = "clean"
	VerdictBlocked     FileScanVerdict = "blocked"
	VerdictQuarantined FileScanVerdict = "quarantined"
	VerdictSkipped     FileScanVerdict = "skipped"
)

type FileScanResult struct {
	Verdict FileScanVerdict `json:"verdict"`
	SHA256  string          `json:"sha256"`
	MIME    string          `json:"mime"`
	Size    int             `json:"size"`
	Reason  string          `json:"reason,omitempty"`
}

var allowedMIME = map[string]bool{
	"image/png":        true,
	"image/jpeg":       true,
	"image/webp":       true,
	"image/gif":        true,
	"video/mp4":        true,
	"video/webm":       true,
	"video/quicktime":  true,
	"application/pdf":  true,
	"application/json": true,
	"text/plain":       true,
	"text/markdown":    true,
}

var blockedMIME = map[string]bool{
	"image/svg+xml":                true,
	"text/html":                    true,
	"application/xhtml+xml":        true,
	"application/xml":              true,
	"text/xml":                     true,
	"text/javascript":              true,
	"application/javascript":       true,
	"application/ecmascript":       true,
	"text/css":                     true,
	"application/x-msdownload":     true,
	"application/x-msdos-program":  true,
	"application/x-sh":             true,
	"application/x-bat":            true,
	"application/zip":              true,
	"application/x-7z-compressed":  true,
	"application/x-rar-compressed": true,
}

var blockedExt = map[string]bool{
	".svg": true, ".svgz": true, ".html": true, ".htm": true, ".xhtml": true,
	".xml": true, ".xsl": true, ".js": true, ".mjs": true, ".cjs": true,
	".css": true, ".wasm": true, ".php": true, ".phtml": true, ".shtml": true,
	".exe": true, ".dll": true, ".bat": true, ".cmd": true, ".ps1": true,
	".sh": true, ".jar": true, ".zip": true, ".7z": true, ".rar": true,
}

func detectMagicMIME(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0x4d, 0x5a}):
		return "application/x-msdownload"
	case bytes.HasPrefix(b, []byte{0x7f, 0x45, 0x4c, 0x46}):
		return "application/x-executable"
	case bytes.HasPrefix(b, []byte{0x23, 0x21}):
		return "application/x-sh"
	case bytes.HasPrefix(b, []byte{0x50, 0x4b, 0x03, 0x04}):
		return "application/zip"
	case bytes.HasPrefix(b, []byte{0x89, 0x50, 0x4e, 0x47}):
		return "image/png"
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	case bytes.HasPrefix(b, []byte("GIF")):
		return "image/gif"
	case bytes.HasPrefix(b, []byte("%PDF")):
		return "application/pdf"
	case len(b) >= 8 && string(b[4:8]) == "ftyp":
		return "video/mp4"
	case bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return "video/webm"
	default:
		return ""
	}
}

func looksText(b []byte) bool {
	sample := b
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	for _, c := range sample {
		if c == 0 {
			return false
		}
		if c != 9 && c != 10 && c != 13 && (c < 32 || (c > 126 && c < 128)) {
			return false
		}
	}
	return true
}

func looksLikeActiveWebContent(b []byte) bool {
	sample := b
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	low := strings.ToLower(string(sample))
	markers := []string{
		"<script", "<iframe", "<object", "<embed", "<svg", "<!doctype html",
		"<html", "javascript:", "onerror=", "onload=", "<?php",
	}
	for _, m := range markers {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

func InspectFileBytes(objectPath, declaredMIME string, data []byte) FileScanResult {
	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])
	declared := strings.ToLower(strings.TrimSpace(strings.Split(declaredMIME, ";")[0]))
	ext := strings.ToLower(path.Ext(objectPath))
	magic := detectMagicMIME(data)

	res := FileScanResult{
		SHA256: shaHex,
		MIME:   declared,
		Size:   len(data),
	}
	if magic != "" {
		res.MIME = magic
	}

	if blockedExt[ext] {
		res.Verdict = VerdictBlocked
		res.Reason = "Blocked file extension: " + ext
		return res
	}
	if blockedMIME[declared] || blockedMIME[magic] || magic == "application/x-executable" {
		res.Verdict = VerdictBlocked
		res.Reason = "Blocked file type"
		return res
	}
	if magic == "" && looksLikeActiveWebContent(data) {
		res.Verdict = VerdictBlocked
		res.Reason = "Active web content detected"
		return res
	}
	if declared != "" && !allowedMIME[declared] && declared != "application/octet-stream" {
		res.Verdict = VerdictBlocked
		res.Reason = "Unsupported MIME type"
		return res
	}
	if magic != "" {
		if !allowedMIME[magic] {
			res.Verdict = VerdictBlocked
			res.Reason = "Unsupported detected file signature"
			return res
		}
		if declared != "" && declared != magic && !(declared == "video/quicktime" && magic == "video/mp4") && declared != "application/octet-stream" {
			res.Verdict = VerdictBlocked
			res.Reason = "Declared MIME does not match file signature"
			return res
		}
		res.Verdict = VerdictClean
		return res
	}
	if (strings.HasPrefix(declared, "text/") || declared == "application/json") && looksText(data) {
		res.Verdict = VerdictClean
		return res
	}
	res.Verdict = VerdictBlocked
	res.Reason = "Unrecognized file signature"
	return res
}
