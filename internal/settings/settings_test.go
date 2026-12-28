package settings

import (
	"encoding/json"
	"testing"
	"time"

	"morneven.com/backend/internal/storage"
)

func TestExtractStorageObjectPath(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"direct", "projects/a.png", "projects/a.png"},
		{"local storage path", "/storage/gallery/photo.webp", "gallery/photo.webp"},
		{"proxy query path", "/api/files/object?path=lore%2Fhero.png", "lore/hero.png"},
		{"s3 storageapi url", "https://t3.storageapi.dev/my-bucket/projects/item.png", "projects/item.png"},
		{"data url ignored", "data:image/png;base64,AAAA", ""},
		{"app route ignored", "projects/proj-001", ""},
	}
	for _, tc := range cases {
		if got := ExtractStorageObjectPath(tc.in, "/storage"); got != tc.want {
			t.Errorf("%s: ExtractStorageObjectPath(%v) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestBuildCleanupReportSchema(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	entries := []storage.ObjectEntry{
		{ObjectPath: "gallery/keep.png", Size: 100, LastModified: &now},
		{ObjectPath: "gallery/orphan.png", Size: 250, LastModified: &now},
	}
	referenced := map[string]bool{"gallery/keep.png": true}

	report := buildCleanupReport(entries, referenced, 0, 0)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded StorageCleanupReport
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if decoded.TotalObjects != 2 || decoded.ReferencedObjects != 1 || decoded.OrphanedObjects != 1 {
		t.Fatalf("unexpected counts: %+v", decoded)
	}
	if decoded.TotalBytes != 350 || decoded.ReferencedBytes != 100 || decoded.OrphanedBytes != 250 {
		t.Fatalf("unexpected bytes: %+v", decoded)
	}
	if !decoded.AutomaticCleanup.Enabled || len(decoded.AutomaticCleanup.Scopes) == 0 {
		t.Fatalf("automaticCleanup missing: %+v", decoded.AutomaticCleanup)
	}
	if len(decoded.Folders) != 1 || decoded.Folders[0].Folder != "gallery" {
		t.Fatalf("unexpected folders: %+v", decoded.Folders)
	}
	if len(decoded.SampleOrphans) != 1 || decoded.SampleOrphans[0].ObjectPath != "gallery/orphan.png" {
		t.Fatalf("unexpected sample orphans: %+v", decoded.SampleOrphans)
	}
}

func TestBuildCleanupReportEmptySlices(t *testing.T) {
	report := buildCleanupReport(nil, map[string]bool{}, 0, 0)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if folders, ok := m["folders"].([]any); !ok || folders == nil {
		t.Fatalf("expected non-nil folders array, got %#v", m["folders"])
	}
	if orphans, ok := m["sampleOrphans"].([]any); !ok || orphans == nil {
		t.Fatalf("expected non-nil sampleOrphans array, got %#v", m["sampleOrphans"])
	}
}

func TestSerializeMigrationJob(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	meta := []byte(`{"status":"completed","targetUrl":"https://api.morneven.com","downloadName":"report.json","completedAt":"2026-12-28T12:05:00.000Z"}`)
	out := serializeMigrationJob("job-1", meta, now)
	if out["id"] != "job-1" || out["status"] != "completed" || out["targetUrl"] != "https://api.morneven.com" {
		t.Fatalf("unexpected migration job: %+v", out)
	}
	if out["downloadName"] != "report.json" || out["completedAt"] != "2026-12-28T12:05:00.000Z" {
		t.Fatalf("unexpected optional fields: %+v", out)
	}
	if out["progress"] == nil {
		t.Fatalf("expected default progress object")
	}
}
