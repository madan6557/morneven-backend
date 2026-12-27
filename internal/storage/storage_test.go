package storage

import (
	"testing"

	"morneven.com/backend/internal/config"
)

func TestObjectPathSafetyAndPublicRules(t *testing.T) {
	if !IsReadableObjectPath("gallery/a/b.png") {
		t.Fatalf("expected gallery path readable")
	}
	if IsReadableObjectPath("../etc/passwd") || IsReadableObjectPath("gallery/../secret") || IsReadableObjectPath("unknown/a.png") {
		t.Fatalf("expected traversal/unknown paths rejected")
	}
	if !IsPublicObjectPath("gallery/test.png") || !IsPublicObjectPath("bot-manager/profiles/a.png") {
		t.Fatalf("expected public prefixes allowed")
	}
	if IsPublicObjectPath("bot-manager/backups/a.zip") || IsPublicObjectPath("chat/private.png") {
		t.Fatalf("expected private prefixes denied")
	}
}

func TestStorageTargetRouting(t *testing.T) {
	s := NewService(&config.Config{
		StorageDriver:      "local",
		ArchiveS3Bucket:    "arc",
		ArchiveS3AccessKey: "ak",
		ArchiveS3SecretKey: "sk",
	})
	if s.ResolveTarget("backups/x.zip") != "archive-s3" {
		t.Fatalf("expected archive-s3 routing for backups/")
	}
	if s.ResolveTarget("bot-manager/workspace/a.md") != "local" {
		t.Fatalf("expected local routing for bot workspace")
	}
	if s.ResolveTarget("gallery/a.png") != "local" {
		t.Fatalf("expected fallback to driver")
	}
}
