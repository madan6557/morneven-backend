package mapmod

import "testing"

func TestPublicSurveyFiltersRestrictedAndDiplomacy(t *testing.T) {
	raw := map[string]any{
		"world_id":  "gemora-yar",
		"tick":      float64(100),
		"server_ms": float64(1000),
		"anchor_ms": float64(500),
		"proposals": []any{"secret"},
		"events": []any{
			map[string]any{"kind": "crossing_closed", "target": "lira", "date": "16 Halwen", "message": "Bridge closed"},
			map[string]any{"kind": "diplomacy_change", "target": "iron", "date": "16 Halwen", "message": "Treaty signed"},
			map[string]any{"kind": "food_watch", "target": "dune", "date": "16 Halwen", "message": "[L4+]Hidden shortage[/L4+]"},
		},
	}
	pub, ok := PublicSurvey(raw)
	if !ok {
		t.Fatalf("expected valid survey")
	}
	if _, has := pub["proposals"]; has {
		t.Fatalf("proposals must be stripped")
	}
	evs := pub["events"].([]any)
	if len(evs) != 1 {
		t.Fatalf("expected exactly 1 public event, got %d (%+v)", len(evs), evs)
	}
}

func TestClassifyPulseEventTierAndMarkers(t *testing.T) {
	if ClassifyPulseEventTier(PulseEvent{Kind: "planting", Severity: "info", Message: "Planting begins"}) != 1 {
		t.Fatalf("expected tier 1 for planting")
	}
	if ClassifyPulseEventTier(PulseEvent{Kind: "shock_drought", Severity: "high", Message: "Drought hit"}) != 2 {
		t.Fatalf("expected tier 2 for high drought")
	}
	if ClassifyPulseEventTier(PulseEvent{Kind: "shock_quake", Severity: "critical", Message: "Severe quake"}) != 3 {
		t.Fatalf("expected tier 3 for critical quake")
	}
	if ClassifyPulseEventTier(PulseEvent{Kind: "shock_quake", Severity: "critical", Message: "[L5+]Secret"}) != 1 {
		t.Fatalf("restricted event must stay tier 1")
	}
	arr, ok := ParseMarkersBody([]byte(`[{"name":"HQ","status":"safe","x":114.83,"y":-3.44,"description":"hq"}]`))
	if !ok || len(arr) != 1 {
		t.Fatalf("expected raw marker array accepted")
	}
	wrapped, ok := ParseMarkersBody([]byte(`{"markers":[{"name":"Iron","status":"danger","x":10.5,"y":40.2,"description":"front"}]}`))
	if !ok || len(wrapped) != 1 {
		t.Fatalf("expected wrapped markers accepted")
	}
	if _, ok := ParseMarkersBody([]byte(`[{"name":"Bad","status":"safe","x":999,"y":0}]`)); ok {
		t.Fatalf("expected out-of-range longitude rejected")
	}
	if len(RegionToPlace) != 35 {
		t.Fatalf("expected 35 region->place mappings, got %d", len(RegionToPlace))
	}
}
