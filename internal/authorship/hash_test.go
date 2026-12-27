package authorship

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRevisionHashMatchesNodeCanonicalization(t *testing.T) {
	fixed := time.Date(2026, 12, 26, 14, 19, 50, 123000000, time.UTC)
	sample := []any{
		"user-1",
		map[string]any{
			"z":    "last <tag> & \"quote\"",
			"a":    "first",
			"date": fixed,
			"nested": map[string]any{
				"b": true,
				"a": float64(42),
			},
			"list": []any{
				map[string]any{"y": "2", "x": "1"},
			},
		},
		nil,
	}

	got, err := RevisionHash(sample)
	if err != nil {
		t.Fatalf("RevisionHash error: %v", err)
	}

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed for cross-runtime golden test")
	}
	script := `
const crypto = require('node:crypto');
function canonical(v) {
  if (v instanceof Date) return v.toISOString();
  if (Array.isArray(v)) return v.map(canonical);
  if (v && typeof v === 'object') {
    return Object.fromEntries(Object.entries(v).sort(([l],[r]) => l < r ? -1 : l > r ? 1 : 0).map(([k,f]) => [k, canonical(f)]));
  }
  return v;
}
const sample = ["user-1", { z: 'last <tag> & "quote"', a: "first", date: new Date("2026-12-26T14:19:50.123Z"), nested: { b: true, a: 42 }, list: [{ y: "2", x: "1" }] }, null];
console.log(crypto.createHash('sha256').update(JSON.stringify(canonical(sample))).digest('hex'));
`
	out, err := exec.Command("node", "-e", script).Output()
	if err != nil {
		t.Fatalf("node golden script failed: %v", err)
	}
	want := strings.TrimSpace(string(out))
	if got != want {
		t.Fatalf("SHA-256 mismatch!\nGo:   %s\nNode: %s", got, want)
	}
}
