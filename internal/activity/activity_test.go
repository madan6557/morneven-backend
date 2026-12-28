package activity

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFloorSiteVisitBucket(t *testing.T) {
	in := time.Date(2026, 12, 28, 10, 45, 12, 0, time.UTC)
	got := floorSiteVisitBucket(in)
	want := time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("expected %s, got %s", want, got)
	}

	in2 := time.Date(2026, 12, 28, 23, 59, 59, 0, time.UTC)
	got2 := floorSiteVisitBucket(in2)
	want2 := time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC)
	if !got2.Equal(want2) {
		t.Fatalf("expected %s, got %s", want2, got2)
	}
}

func TestBuildVisitSeriesShapeAndBuckets(t *testing.T) {
	now := time.Date(2026, 12, 28, 14, 30, 0, 0, time.UTC)
	siteEvents := []siteVisitEvent{
		{UserID: "u1", VisitorKey: "session:s1", BucketStart: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC), Hits: 5, Username: "Miky", AccountStatus: "active"},
		{UserID: "u1", VisitorKey: "session:s2", BucketStart: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC), Hits: 2, Username: "Miky", AccountStatus: "active"},
		{UserID: "u2", VisitorKey: "user:u2", BucketStart: time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC), Hits: 1, Username: "Ghost", AccountStatus: "deleted"},
	}
	contentEvents := []contentViewEvent{
		{EntityType: "character", EntityID: "c1", BucketStart: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)},
		{EntityType: "character", EntityID: "c1", BucketStart: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)},
		{EntityType: "gallery", EntityID: "g1", BucketStart: time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)},
	}
	rows := []contentRow{
		{ID: "c1", EntityType: "character", Category: "Character", Title: "Aria", URL: "/lore/characters/c1"},
		{ID: "g1", EntityType: "gallery", Category: "Gallery", Title: "Harbor", URL: "/gallery/g1"},
	}

	series := buildVisitSeries(now, "1d", "all", siteEvents, contentEvents, rows)
	raw, err := json.Marshal(series)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded struct {
		Range          string       `json:"range"`
		Bucket         string       `json:"bucket"`
		Category       string       `json:"category"`
		TotalViews     int          `json:"totalViews"`
		TotalVisitors  int          `json:"totalVisitors"`
		TotalVisits    int          `json:"totalVisits"`
		UniqueVisitors int          `json:"uniqueVisitors"`
		Points         []visitPoint `json:"points"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if decoded.Range != "1d" || decoded.Bucket != "six_hour" || decoded.Category != "all" {
		t.Fatalf("unexpected header: %+v", decoded)
	}
	if len(decoded.Points) != 4 {
		t.Fatalf("expected 4 six-hour buckets, got %d", len(decoded.Points))
	}
	if decoded.TotalViews != 3 || decoded.TotalVisitors != 2 || decoded.TotalVisits != 3 {
		t.Fatalf("unexpected totals: %+v", decoded)
	}
	last := decoded.Points[3]
	if last.Views != 2 || last.Visitors != 1 || last.Visits != 2 {
		t.Fatalf("unexpected last bucket: %+v", last)
	}
	if last.BucketLabel != "12-28 12:00 UTC" {
		t.Fatalf("unexpected bucket label: %s", last.BucketLabel)
	}
	if len(last.TopContent) != 1 || last.TopContent[0].Title != "Aria" || last.TopContent[0].Views != 2 {
		t.Fatalf("unexpected top content: %+v", last.TopContent)
	}
	prev := decoded.Points[2]
	if len(prev.Viewers) != 1 || prev.Viewers[0].Label != "Deleted User" {
		t.Fatalf("expected Deleted User label, got %+v", prev.Viewers)
	}
}

func TestBuildVisitSeriesEmptyPointsNeverNil(t *testing.T) {
	series := buildVisitSeries(time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC), "7d", "all", nil, nil, nil)
	raw, err := json.Marshal(series)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded struct {
		Points []visitPoint `json:"points"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(decoded.Points) != 7 {
		t.Fatalf("expected 7 daily buckets, got %d", len(decoded.Points))
	}
	for i, pt := range decoded.Points {
		if pt.Viewers == nil || pt.TopContent == nil {
			t.Fatalf("bucket %d has nil slice: %+v", i, pt)
		}
	}
}

func TestContentURLAndSortNormalization(t *testing.T) {
	if got := contentURL("technology", "t1"); got != "/lore/tech/t1" {
		t.Fatalf("unexpected tech url: %s", got)
	}
	if got := contentURL("character", "c1"); got != "/lore/characters/c1" {
		t.Fatalf("unexpected character url: %s", got)
	}
	if got := parseSort("stars", "gallery"); got != "views" {
		t.Fatalf("expected stars on gallery to normalize to views, got %s", got)
	}
	if got := parseSort("likes", "character"); got != "views" {
		t.Fatalf("expected likes on character to normalize to views, got %s", got)
	}
}
