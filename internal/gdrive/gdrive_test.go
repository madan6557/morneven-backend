package gdrive

import "testing"

func TestSanitizeFolderName(t *testing.T) {
	got := SanitizeFolderName(`Project: A/B*C?  "Test"`)
	if got != `Project- A-B-C- -Test-` {
		t.Fatalf("unexpected sanitized name: %q", got)
	}
	if SanitizeFolderName("   ") != "Untitled-Project" {
		t.Fatalf("expected Untitled-Project fallback")
	}
}

func TestExtractProjectDriveMeta(t *testing.T) {
	if ExtractProjectDriveMeta(nil) != nil {
		t.Fatalf("expected nil for nil meta")
	}
	meta := map[string]any{
		"drive": map[string]any{
			"folderId":   "abc123",
			"folderName": "My Project",
			"url":        "https://drive.google.com/drive/folders/abc123",
		},
	}
	got := ExtractProjectDriveMeta(meta)
	if got == nil || got.FolderID != "abc123" || got.Provider != "google-drive" {
		t.Fatalf("unexpected drive meta: %+v", got)
	}
}
