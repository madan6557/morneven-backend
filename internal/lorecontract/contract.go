package lorecontract

import (
	"fmt"
	"math"
	"strings"
)

var (
	charCombatKeys = []string{"strength", "defense", "agility", "endurance", "adaptation"}
	charIntelKeys  = []string{"iq", "eq", "sq"}
	charCharKeys   = []string{"persuasion", "intimidation", "manipulation"}
	charStealthKey = []string{"presenceControl", "silence", "environmentControl", "visualMasking"}
	charPercKeys   = []string{"acuity", "focus", "intuition"}

	creaCombatKeys = []string{"strength", "defense", "agility", "endurance", "adaptation"}
	creaCogKeys    = []string{"problemSolving", "memory", "instinct"}
	creaPredKeys   = []string{"ambush", "camouflage", "quietude", "trapping"}
	creaSenseKeys  = []string{"tracking", "detection", "awareness"}
	creaFeroKeys   = []string{"intimidation", "dominance", "hostility"}

	dangerBaseline = map[int]int{1: 28, 2: 42, 3: 58, 4: 74, 5: 90}
)

func AsMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok && m != nil {
		return m
	}
	return map[string]any{}
}

func AsSlice(v any) []any {
	if s, ok := v.([]any); ok && s != nil {
		return s
	}
	return []any{}
}

func ClampStat(v any, fallback int) int {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case float32:
		f = float64(n)
	case int:
		f = float64(n)
	case int64:
		f = float64(n)
	default:
		return fallback
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fallback
	}
	r := int(math.Round(f))
	if r < 0 {
		return 0
	}
	if r > 100 {
		return 100
	}
	return r
}

func avgInts(vals []int) int {
	if len(vals) == 0 {
		return 0
	}
	sum := 0
	for _, v := range vals {
		sum += v
	}
	return int(math.Round(float64(sum) / float64(len(vals))))
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func multilineStr(v any) string {
	if v == nil {
		return ""
	}
	return strings.ReplaceAll(fmt.Sprint(v), "\r\n", "\n")
}

func firstNonEmpty(vals ...any) string {
	for _, v := range vals {
		if s := str(v); s != "" {
			return s
		}
	}
	return ""
}

func stringSlice(v any) []string {
	out := []string{}
	for _, item := range AsSlice(v) {
		if s := str(item); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func normalizeMetricGroup(raw any, keys []string, fallback int) (map[string]int, int) {
	src := AsMap(raw)
	provided := make([]int, 0, len(keys))
	for _, k := range keys {
		if v, ok := src[k]; ok && v != nil && fmt.Sprint(v) != "" {
			provided = append(provided, ClampStat(v, fallback))
		}
	}
	fill := fallback
	if len(provided) > 0 {
		fill = avgInts(provided)
	}
	group := make(map[string]int, len(keys))
	vals := make([]int, 0, len(keys))
	for _, k := range keys {
		val := ClampStat(src[k], fill)
		group[k] = val
		vals = append(vals, val)
	}
	return group, avgInts(vals)
}

func NormalizeCharacterStats(raw any) map[string]any {
	src := AsMap(raw)
	detail := AsMap(src["detail"])
	combat, cAvg := normalizeMetricGroup(detail["combat"], charCombatKeys, ClampStat(src["combat"], 50))
	intel, iAvg := normalizeMetricGroup(detail["intelligence"], charIntelKeys, ClampStat(src["intelligence"], 50))
	charisma, chAvg := normalizeMetricGroup(detail["charisma"], charCharKeys, ClampStat(src["charisma"], 50))
	stealth, stAvg := normalizeMetricGroup(detail["stealth"], charStealthKey, ClampStat(src["stealth"], 50))
	percFallback := src["perception"]
	if percFallback == nil {
		percFallback = src["endurance"]
	}
	perc, pAvg := normalizeMetricGroup(detail["perception"], charPercKeys, ClampStat(percFallback, 50))
	return map[string]any{
		"combat":       cAvg,
		"intelligence": iAvg,
		"charisma":     chAvg,
		"stealth":      stAvg,
		"perception":   pAvg,
		"detail": map[string]any{
			"combat":       combat,
			"intelligence": intel,
			"charisma":     charisma,
			"stealth":      stealth,
			"perception":   perc,
		},
	}
}

func NormalizeCreatureStats(raw any, dangerLevel any) map[string]any {
	src := AsMap(raw)
	detail := AsMap(src["detail"])
	base := dangerBaseline[ClampStat(dangerLevel, 0)]
	if base == 0 {
		base = 50
	}
	combat, cAvg := normalizeMetricGroup(detail["combat"], creaCombatKeys, ClampStat(src["combat"], base))
	cogFB := src["cognition"]
	if cogFB == nil {
		cogFB = src["intelligence"]
	}
	cog, cogAvg := normalizeMetricGroup(detail["cognition"], creaCogKeys, ClampStat(cogFB, base))
	predFB := src["predation"]
	if predFB == nil {
		predFB = src["stealth"]
	}
	pred, predAvg := normalizeMetricGroup(detail["predation"], creaPredKeys, ClampStat(predFB, base))
	senseFB := src["senses"]
	if senseFB == nil {
		senseFB = src["endurance"]
	}
	senses, sAvg := normalizeMetricGroup(detail["senses"], creaSenseKeys, ClampStat(senseFB, base))
	fero, fAvg := normalizeMetricGroup(detail["ferocity"], creaFeroKeys, ClampStat(src["ferocity"], base))
	return map[string]any{
		"combat":    cAvg,
		"cognition": cogAvg,
		"predation": predAvg,
		"senses":    sAvg,
		"ferocity":  fAvg,
		"detail": map[string]any{
			"combat":    combat,
			"cognition": cog,
			"predation": pred,
			"senses":    senses,
			"ferocity":  fero,
		},
	}
}

func normalizeRestriction(raw any, fallback any) map[string]string {
	src := AsMap(raw)
	k, v := str(src["key"]), str(src["value"])
	if k != "" || v != "" {
		if k == "" {
			k = "Restriction"
		}
		return map[string]string{"key": k, "value": v}
	}
	if fb := str(fallback); fb != "" {
		return map[string]string{"key": "Cooldown", "value": fb}
	}
	return nil
}

func NormalizeLoreEntries(v any, prefix string) []map[string]any {
	out := []map[string]any{}
	for idx, item := range AsSlice(v) {
		raw := AsMap(item)
		title := str(raw["title"])
		body := multilineStr(raw["body"])
		if body == "" {
			body = multilineStr(raw["text"])
		}
		if body == "" {
			body = multilineStr(raw["description"])
		}
		date := str(raw["date"])
		if title == "" && body == "" && date == "" {
			continue
		}
		id := str(raw["id"])
		if id == "" {
			id = fmt.Sprintf("%s-%d", prefix, idx+1)
		}
		if title == "" {
			title = fmt.Sprintf("Entry %d", idx+1)
		}
		entry := map[string]any{"id": id, "title": title, "body": body}
		if date != "" {
			entry["date"] = date
		}
		out = append(out, entry)
	}
	return out
}

func NormalizeSkillItems(v any) []map[string]any {
	out := []map[string]any{}
	for idx, item := range AsSlice(v) {
		raw := AsMap(item)
		legacy := firstNonEmpty(raw["cooldown"], raw["cd"], raw["recovery"], raw["level"])
		restriction := normalizeRestriction(raw["restriction"], legacy)
		desc := multilineStr(raw["description"])
		if desc == "" {
			desc = multilineStr(raw["details"])
		}
		if desc == "" {
			desc = multilineStr(raw["summary"])
		}
		if immune, ok := raw["immune"].(bool); ok && immune && !strings.Contains(desc, "[[attr:immune") {
			if desc != "" && !strings.HasSuffix(desc, " ") {
				desc += " "
			}
			desc += "[[attr:immune]]"
		}
		id := str(raw["id"])
		if id == "" {
			id = fmt.Sprintf("skill-%d", idx+1)
		}
		name := firstNonEmpty(raw["name"], raw["title"])
		if name == "" {
			name = fmt.Sprintf("Skill %d", idx+1)
		}
		cat := str(raw["category"])
		if cat == "" {
			cat = "general"
		}
		entry := map[string]any{"id": id, "name": name, "category": cat, "description": desc}
		if restriction != nil {
			entry["restriction"] = restriction
		}
		if ic := str(raw["icon"]); ic != "" {
			entry["icon"] = ic
		}
		if col := firstNonEmpty(raw["color"], raw["accentColor"]); col != "" {
			entry["color"] = col
		}
		out = append(out, entry)
	}
	return out
}

func NormalizeFeatureItems(v any) []map[string]any {
	out := []map[string]any{}
	for idx, item := range AsSlice(v) {
		raw := AsMap(item)
		legacy := firstNonEmpty(raw["cooldown"], raw["cd"], raw["recovery"], raw["level"])
		restriction := normalizeRestriction(raw["restriction"], legacy)
		id := str(raw["id"])
		if id == "" {
			id = fmt.Sprintf("feature-%d", idx+1)
		}
		title := firstNonEmpty(raw["title"], raw["name"])
		if title == "" {
			title = fmt.Sprintf("Feature %d", idx+1)
		}
		summary := firstNonEmpty(raw["summary"], raw["tagline"], raw["description"])
		entry := map[string]any{"id": id, "title": title, "summary": summary}
		if d := str(raw["details"]); d != "" {
			entry["details"] = d
		}
		if restriction != nil {
			entry["restriction"] = restriction
		}
		if ic := str(raw["icon"]); ic != "" {
			entry["icon"] = ic
		}
		if col := firstNonEmpty(raw["color"], raw["accentColor"]); col != "" {
			entry["color"] = col
		}
		if tags := stringSlice(raw["tags"]); len(tags) > 0 {
			entry["tags"] = tags
		}
		out = append(out, entry)
	}
	return out
}

var strippedLoreTopKeys = map[string]bool{
	"docs": true, "discussions": true, "name": true, "title": true,
	"type": true, "category": true, "classification": true,
	"thumbnail": true, "shortDesc": true, "fullDesc": true,
}

func NormalizeLoreMetadata(entityType string, body, existing map[string]any) map[string]any {
	merged := map[string]any{}
	for k, v := range existing {
		if !strippedLoreTopKeys[k] {
			merged[k] = v
		}
	}
	for k, v := range body {
		if !strippedLoreTopKeys[k] {
			merged[k] = v
		}
	}
	fn := body["fieldNotes"]
	if fn == nil {
		fn = existing["fieldNotes"]
	}
	merged["fieldNotes"] = NormalizeLoreEntries(fn, "field-note")
	obs := body["observations"]
	if obs == nil {
		obs = existing["observations"]
	}
	merged["observations"] = NormalizeLoreEntries(obs, "observation")

	switch entityType {
	case "character":
		if _, ok := body["profileImage"]; ok {
			merged["profileImage"] = str(body["profileImage"])
		}
		st := body["stats"]
		if st == nil {
			st = existing["stats"]
		}
		merged["stats"] = NormalizeCharacterStats(st)
		sk := body["skills"]
		if sk == nil {
			sk = existing["skills"]
		}
		merged["skills"] = NormalizeSkillItems(sk)
		an := body["anecdotes"]
		if an == nil {
			an = existing["anecdotes"]
		}
		merged["anecdotes"] = NormalizeLoreEntries(an, "anecdote")
	case "creature":
		dl := body["dangerLevel"]
		if dl == nil {
			dl = existing["dangerLevel"]
		}
		st := body["stats"]
		if st == nil {
			st = existing["stats"]
		}
		merged["stats"] = NormalizeCreatureStats(st, dl)
		sk := body["skills"]
		if sk == nil {
			sk = existing["skills"]
		}
		merged["skills"] = NormalizeSkillItems(sk)
	case "place", "technology", "other", "event":
		ft := body["features"]
		if ft == nil {
			ft = existing["features"]
		}
		merged["features"] = NormalizeFeatureItems(ft)
	}
	return merged
}

func NormalizeProjectMeta(meta, features, headerImage any, existing map[string]any) map[string]any {
	merged := map[string]any{}
	for k, v := range existing {
		merged[k] = v
	}
	for k, v := range AsMap(meta) {
		merged[k] = v
	}
	if headerImage != nil {
		merged["headerImage"] = str(headerImage)
	}
	if meta != nil || features != nil {
		ft := features
		if ft == nil {
			ft = merged["features"]
		}
		merged["features"] = NormalizeFeatureItems(ft)
	}
	return merged
}
