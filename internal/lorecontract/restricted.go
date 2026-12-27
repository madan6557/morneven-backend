package lorecontract

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	openMarkerRe  = regexp.MustCompile(`\[L([0-6])\+(?:\s+track=[a-zA-Z]+)?\]`)
	lockedBlockRe = regexp.MustCompile(`\[L([0-6])\+[^\]]*\]Clearance L([0-6])\+ required\.\[/L([0-6])\+\]`)
)

const LockedCopyMessage = "This copy is missing text above your earlier clearance. Reload it before saving."

func lockedNotice(level int) string {
	return "Clearance L" + strconv.Itoa(level) + "+ required."
}

func findClose(text string, bodyStart, level int) int {
	lvl := strconv.Itoa(level)
	re := regexp.MustCompile(`\[L` + lvl + `\+(?:\s+track=[a-zA-Z]+)?\]|\[/L` + lvl + `\+\]`)
	pos := bodyStart
	depth := 1
	for pos < len(text) {
		loc := re.FindStringIndex(text[pos:])
		if loc == nil {
			return -1
		}
		tok := text[pos+loc[0] : pos+loc[1]]
		if strings.HasPrefix(tok, "[/") {
			depth--
		} else {
			depth++
		}
		if depth == 0 {
			return pos + loc[0]
		}
		pos += loc[1]
	}
	return -1
}

func mapLocked(text string, readerLevel int, locked func(open string, level int, closeTok string) string) string {
	var b strings.Builder
	rest := text
	for {
		loc := openMarkerRe.FindStringSubmatchIndex(rest)
		if loc == nil {
			b.WriteString(rest)
			return b.String()
		}
		level, _ := strconv.Atoi(rest[loc[2]:loc[3]])
		openTok := rest[loc[0]:loc[1]]
		closeTok := "[/L" + strconv.Itoa(level) + "+]"
		bodyStart := loc[1]
		closeAt := findClose(rest, bodyStart, level)
		var body string
		if closeAt == -1 {
			body = rest[bodyStart:]
		} else {
			body = rest[bodyStart:closeAt]
		}
		b.WriteString(rest[:loc[0]])
		if readerLevel >= level {
			b.WriteString(openTok)
			b.WriteString(mapLocked(body, readerLevel, locked))
			if closeAt != -1 {
				b.WriteString(closeTok)
			}
		} else {
			b.WriteString(locked(openTok, level, closeTok))
		}
		if closeAt == -1 {
			return b.String()
		}
		rest = rest[closeAt+len(closeTok):]
	}
}

// RedactRestricted replaces blocks above readerLevel with the lock placeholder notice.
func RedactRestricted(text string, readerLevel int) string {
	return mapLocked(text, readerLevel, func(open string, level int, closeTok string) string {
		return open + lockedNotice(level) + closeTok
	})
}

// ReadableText strips restricted blocks above readerLevel so search never leaks locked words.
func ReadableText(text string, readerLevel int) string {
	return mapLocked(text, readerLevel, func(_ string, _ int, _ string) string {
		return "\n"
	})
}

// HasLockedNotice detects stale redacted copies before allowing writes.
func HasLockedNotice(text string) bool {
	matches := lockedBlockRe.FindAllStringSubmatch(text, -1)
	for _, m := range matches {
		if m[1] == m[2] && m[2] == m[3] {
			return true
		}
	}
	return false
}
