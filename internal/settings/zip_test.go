package settings

import (
	"bytes"
	"testing"
)

func TestZipRoundTripAndSecurityLimits(t *testing.T) {
	raw, err := WriteZip([]ZipEntry{
		{Name: "manifest.json", Content: []byte(`{"version":1}`)},
		{Name: "empty.txt", Content: []byte{}},
	})
	if err != nil {
		t.Fatalf("WriteZip: %v", err)
	}
	entries, err := ReadZip(raw, ReadZipOptions{})
	if err != nil || len(entries) != 2 {
		t.Fatalf("ReadZip: err=%v len=%d", err, len(entries))
	}
	if !bytes.Equal(entries[0].Content, []byte(`{"version":1}`)) {
		t.Fatalf("content mismatch")
	}
	if _, err := WriteZip([]ZipEntry{{Name: "../evil.txt", Content: []byte("x")}}); err == nil {
		t.Fatalf("expected traversal rejected")
	}
	if _, err := WriteZip([]ZipEntry{{Name: "a.txt", Content: []byte("1")}, {Name: "a.txt", Content: []byte("2")}}); err == nil {
		t.Fatalf("expected duplicate rejected")
	}
	if _, err := ReadZip(raw, ReadZipOptions{MaxEntries: 1}); err == nil {
		t.Fatalf("expected entry limit enforced")
	}
}
