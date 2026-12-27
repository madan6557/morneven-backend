package scheduler

import (
	"testing"
	"time"
)

func TestNextRunAt(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	if got := NextRunAt("once", "", &past, now); got != nil {
		t.Fatalf("expected nil for past one-time schedule, got %v", got)
	}
	future := now.Add(2 * time.Hour)
	if got := NextRunAt("once", "", &future, now); got == nil || !got.Equal(future) {
		t.Fatalf("expected %v, got %v", future, got)
	}
	next := NextRunAt("cron", "0 12 * * 1", nil, now)
	if next == nil || !next.After(now) {
		t.Fatalf("expected future weekly occurrence, got %v", next)
	}
}
