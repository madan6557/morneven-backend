package lorecontract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestrictedLoreRedactionAndSearch(t *testing.T) {
	sample := "Public [L3+]Secret alpha[/L3+] mid [L5+ track=field]Deep [L3+]Nested[/L3+] beta[/L5+] tail"
	guest := RedactRestricted(sample, 0)
	if strings.Contains(guest, "Secret alpha") || strings.Contains(guest, "Deep") || strings.Contains(guest, "beta") {
		t.Fatalf("guest leaked restricted text: %s", guest)
	}
	if !strings.Contains(guest, "[L3+]Clearance L3+ required.[/L3+]") || !strings.Contains(guest, "[L5+ track=field]Clearance L5+ required.[/L5+]") {
		t.Fatalf("missing lock markers for guest: %s", guest)
	}
	l3 := RedactRestricted(sample, 3)
	if !strings.Contains(l3, "Secret alpha") || strings.Contains(l3, "beta") {
		t.Fatalf("unexpected L3 redaction: %s", l3)
	}
	if strings.Contains(strings.ToLower(ReadableText(sample, 0)), "alpha") {
		t.Fatalf("search leaked locked word")
	}
	if !HasLockedNotice(guest) || HasLockedNotice(sample) {
		t.Fatalf("HasLockedNotice mismatch")
	}
	unclosed := "Intro [L4+]forever secret"
	if strings.Contains(RedactRestricted(unclosed, 1), "forever") {
		t.Fatalf("unclosed block leaked secret")
	}
}

func TestSeedLoreLockedBlocksWithheldFromGuest(t *testing.T) {
	seedsDir := filepath.Join("..", "..", "src", "seeds")
	files := []string{"characters.json", "places.json", "technology.json", "creatures.json", "events.json", "other.json", "projects.json"}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(seedsDir, f))
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		var rows []map[string]any
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		for _, row := range rows {
			fd, _ := row["fullDesc"].(string)
			if fd == "" {
				continue
			}
			redacted := RedactRestricted(fd, 0)
			if strings.Contains(fd, "[L") && redacted == fd {
				// Only fail when actual [L0+]..[L6+] marker exists
				if openMarkerRe.MatchString(fd) && !strings.Contains(fd, "[L0+]") {
					t.Fatalf("%s entry %v still unredacted for guest", f, row["id"])
				}
			}
		}
	}
}
