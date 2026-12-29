package botmanager

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestNormalizeTelegramTopicID(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, "main"},
		{"", "main"},
		{"0", "main"},
		{"1", "main"},
		{"MAIN", "main"},
		{" main ", "main"},
		{0, "main"},
		{1, "main"},
		{float64(0), "main"},
		{float64(1), "main"},
		{14, "14"},
		{"14", "14"},
		{int64(6151), "6151"},
		{float64(6151), "6151"},
		{json.Number("227"), "227"},
	}
	for _, tc := range cases {
		if got := normalizeTelegramTopicID(tc.in); got != tc.want {
			t.Errorf("normalizeTelegramTopicID(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTelegramTopicLockIdempotentAcrossSerialize(t *testing.T) {
	rawLock := map[string]any{
		"enabled": true,
		"groups": []any{
			map[string]any{
				"chatId":          "-1003602779585",
				"title":           "Federasi INF",
				"isForum":         true,
				"allowMainTopic":  false,
				"allowedTopicIds": []any{"14", "main", "14", "6151", "0"},
				"primaryTopicId":  "6151",
				"updatedAt":       "2026-12-29T03:14:45.470Z",
			},
		},
	}

	// Simulate PUT /identities/{id}/telegram/topic-lock followed by serializeTelegramTopics.
	tg := map[string]any{
		"topicLock": normalizeTelegramTopicLock(rawLock),
	}
	channels := map[string]any{"telegram": tg}
	resp := serializeTelegramTopics("id-1", channels)

	lock := resp["topicLock"].(map[string]any)
	if lock["enabled"] != true {
		t.Fatalf("expected enabled=true, got %#v", lock["enabled"])
	}
	groups := lock["groups"].([]map[string]any)
	if len(groups) != 1 {
		t.Fatalf("expected 1 group after serializeTelegramTopics, got %d (%#v)", len(groups), groups)
	}
	g := groups[0]
	if g["chatId"] != "-1003602779585" || g["allowMainTopic"] != false || g["primaryTopicId"] != "6151" {
		t.Fatalf("unexpected group fields: %#v", g)
	}
	wantAllowed := []string{"14", "6151"}
	if got := g["allowedTopicIds"].([]string); !reflect.DeepEqual(got, wantAllowed) {
		t.Fatalf("expected allowedTopicIds=%v, got %v", wantAllowed, got)
	}
}

func TestTelegramTopicLockPrimaryFallback(t *testing.T) {
	// Primary topic not in allowedTopicIds with allowMainTopic=false -> fallback to first allowed topic.
	lock1 := normalizeTelegramTopicLock(map[string]any{
		"groups": []any{
			map[string]any{
				"chatId":          "-1001",
				"allowMainTopic":  false,
				"allowedTopicIds": []any{"14", "159"},
				"primaryTopicId":  "main",
			},
		},
	})
	g1 := lock1["groups"].([]map[string]any)[0]
	if g1["primaryTopicId"] != "14" {
		t.Fatalf("expected fallback primary=14, got %#v", g1["primaryTopicId"])
	}

	// No allowed topics and allowMainTopic=false -> primary becomes "".
	lock2 := normalizeTelegramTopicLock(map[string]any{
		"groups": []any{
			map[string]any{
				"chatId":          "-1001",
				"allowMainTopic":  false,
				"allowedTopicIds": []any{},
				"primaryTopicId":  "14",
			},
		},
	})
	g2 := lock2["groups"].([]map[string]any)[0]
	if g2["primaryTopicId"] != "" {
		t.Fatalf("expected fallback primary=\"\", got %#v", g2["primaryTopicId"])
	}
	if lock2["enabled"] != true {
		t.Fatalf("expected enabled=true when allowMainTopic=false")
	}
}

func TestMergeTelegramTopicRegistryIdempotentAcrossSerialize(t *testing.T) {
	existing := map[string]any{
		"groups": []any{
			map[string]any{
				"chatId":     "-1003950002621",
				"title":      "Morneven Playground",
				"isForum":    true,
				"source":     "observed",
				"lastSeenAt": "2026-12-20T00:00:00.000Z",
				"topics": []any{
					map[string]any{
						"messageThreadId": "2",
						"title":           "Topic 2",
						"source":          "observed",
						"lastSeenAt":      "2026-12-20T00:00:00.000Z",
					},
				},
			},
		},
	}
	incoming := map[string]any{
		"groups": []any{
			map[string]any{
				"chatId":     "-1003950002621",
				"title":      "Morneven Playground",
				"isForum":    true,
				"source":     "manual",
				"lastSeenAt": "2026-12-29T03:00:00.000Z",
				"topics": []any{
					map[string]any{
						"messageThreadId": "2",
						"title":           "Training Ground",
						"source":          "manual",
						"lastSeenAt":      "2026-12-29T03:00:00.000Z",
					},
				},
			},
		},
	}

	merged := mergeTelegramTopicRegistry(existing, incoming)
	resp := serializeTelegramTopics("id-1", map[string]any{
		"telegram": map[string]any{
			"topicRegistry": merged,
			"topicLock":     normalizeTelegramTopicLock(map[string]any{}),
		},
	})
	reg := resp["topicRegistry"].(map[string]any)
	groups := reg["groups"].([]map[string]any)
	if len(groups) != 1 {
		t.Fatalf("expected 1 registry group after serializeTelegramTopics, got %d", len(groups))
	}
	topics := groups[0]["topics"].([]map[string]any)
	if len(topics) != 1 || topics[0]["title"] != "Training Ground" || topics[0]["source"] != "manual" {
		t.Fatalf("unexpected topics after roundtrip: %#v", topics)
	}
}
