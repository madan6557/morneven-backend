package botmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
)

const (
	encryptedSecretFlag  = "__botManagerEncryptedSecret"
	publicSecretFlag     = "__botManagerSecret"
	runtimeSyncConfigKey = "__runtimeSync"
	telegramMainTopicID  = "main"
)

var (
	errNotConfigured     = errors.New("BOT_MANAGER_KEY or BOT_MANAGER_ENCRYPTION_KEY is not configured")
	errForbidden         = errors.New("credential verification failed")
	nonAlnumKeyRegexp    = regexp.MustCompile(`[^a-zA-Z0-9]+`)
	workspacePathRegexp  = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)
	secretDisplayRe      = regexp.MustCompile(`^(?i)(encrypted|configured):`)
	secretClearedRe      = regexp.MustCompile(`^(?i)(empty|cleared)$`)
	providers            = []string{"openai", "anthropic", "gemini", "groq", "openrouter", "opencode", "deepseek", "zhipu", "vllm", "custom"}
	runtimeModes         = []string{"single-active-personality", "multi-active-personality"}
	validFileKinds       = []string{"identity", "memory", "cron", "skill", "session", "tool", "user", "system", "other"}
	sensitiveConfigKeys  = map[string]bool{
		"token":             true,
		"apikey":            true,
		"bottoken":          true,
		"apptoken":          true,
		"signingsecret":     true,
		"appsecret":         true,
		"verificationtoken": true,
		"encryptkey":        true,
		"secret":            true,
		"webhookurl":        true,
	}
	channelFieldAliases = map[string]map[string]string{
		"telegram": {
			"bot_token":  "token",
			"allow_from": "allowFrom",
			"owner_ids":  "ownerIds",
			"owner_only": "ownerOnly",
		},
		"whatsapp": {
			"bridge_url": "bridgeUrl",
			"allow_from": "allowFrom",
			"owner_ids":  "ownerIds",
			"owner_only": "ownerOnly",
		},
		"discord": {
			"bot_token":      "token",
			"application_id": "applicationId",
			"guild_ids":      "guildIds",
			"channel_ids":    "channelIds",
			"owner_ids":      "ownerIds",
			"owner_only":     "ownerOnly",
		},
		"slack": {
			"bot_token":      "botToken",
			"app_token":      "appToken",
			"signing_secret": "signingSecret",
			"channel_ids":    "channelIds",
			"owner_ids":      "ownerIds",
			"owner_only":     "ownerOnly",
		},
		"feishu": {
			"app_id":             "appId",
			"app_secret":         "appSecret",
			"verification_token": "verificationToken",
			"encrypt_key":        "encryptKey",
			"allow_from":         "allowFrom",
			"owner_ids":          "ownerIds",
			"owner_only":         "ownerOnly",
		},
		"dingtalk": {
			"webhook_url": "webhookUrl",
			"allow_from":  "allowFrom",
			"owner_ids":   "ownerIds",
			"owner_only":  "ownerOnly",
		},
	}
	requiredChannelSecrets = map[string][]string{
		"telegram": {"token"},
		"discord":  {"token"},
		"slack":    {"botToken", "appToken", "signingSecret"},
		"feishu":   {"appSecret", "verificationToken", "encryptKey"},
		"dingtalk": {"webhookUrl", "secret"},
	}
	readOnlyWorkspacePaths = map[string]bool{
		"lore.md":              true,
		"memory/history.jsonl": true,
	}
	protectedWorkspacePaths = map[string]bool{
		"agents.md":            true,
		"soul.md":              true,
		"memory.md":            true,
		"tools.md":             true,
		"user.md":              true,
		"heartbeat.md":         true,
		"lore.md":              true,
		"memory/history.jsonl": true,
	}
)

func defaultGeneralConfig() map[string]any {
	return map[string]any{
		"runtimeMode":        "single-active-personality",
		"timezone":           "Asia/Singapore",
		"generalInformation": "",
		"globalRules":        "Follow Morneven website policy and active personality files.",
		"gateway": map[string]any{
			"restartAfterSync":   false,
			"allowRuntimeReload": true,
		},
	}
}

func defaultRuntimeSyncState() map[string]any {
	return map[string]any{
		"runtimeDirty":                 false,
		"runtimeDirtySince":            nil,
		"runtimeDirtyReason":           nil,
		"lastRuntimeSyncAt":            nil,
		"lastRuntimeSyncError":         nil,
		"lastRuntimePullAt":            nil,
		"lastRuntimePullChangedCount":  0,
		"lastRuntimePullConflictCount": 0,
	}
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok && m != nil {
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[k] = val
		}
		return out
	}
	return map[string]any{}
}

func asStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		if ss, ok2 := v.([]string); ok2 {
			out := make([]string, len(ss))
			copy(out, ss)
			return out
		}
		return []string{}
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func textVal(v any, fallback string) string {
	if s, ok := v.(string); ok {
		t := strings.TrimSpace(s)
		if t != "" {
			return t
		}
	}
	return fallback
}

func stringOrNil(v any) any {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return nil
}

func isValidProvider(p string) bool {
	return slices.Contains(providers, p)
}

func isBotFileKind(kind string) bool {
	return slices.Contains(validFileKinds, kind)
}

func normalizedConfigKey(key string) string {
	return strings.ToLower(nonAlnumKeyRegexp.ReplaceAllString(key, ""))
}

func isSensitiveConfigKey(key string) bool {
	return sensitiveConfigKeys[normalizedConfigKey(key)]
}

func isEmptyConfigValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return s == ""
	}
	if arr, ok := v.([]any); ok {
		return len(arr) == 0
	}
	if arr, ok := v.([]string); ok {
		return len(arr) == 0
	}
	return false
}

func isEncryptedSecretEnvelope(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	flag, _ := m[encryptedSecretFlag].(bool)
	ver, hasVer := m["version"].(float64)
	verInt, hasVerInt := m["version"].(int)
	_, hasVal := m["value"].(string)
	return flag && ((hasVer && ver == 1) || (hasVerInt && verInt == 1)) && hasVal
}

func isPublicSecretMarker(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	flag, _ := m[publicSecretFlag].(bool)
	return flag
}

func publicSecret(preview string, configured bool) map[string]any {
	return map[string]any{
		publicSecretFlag: true,
		"configured":     configured && preview != "",
		"preview":        preview,
	}
}

func isSecretDisplayPlaceholder(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return true
	}
	if secretDisplayRe.MatchString(t) || secretClearedRe.MatchString(t) {
		return true
	}
	return strings.HasSuffix(t, "***")
}

func makeEncryptedSecret(encKey, plain string) any {
	if encKey == "" {
		return plain
	}
	enc, err := EncryptJSON(encKey, plain)
	if err != nil {
		return plain
	}
	return map[string]any{
		encryptedSecretFlag: true,
		"version":           1,
		"value":             enc,
		"preview":           keyPreview(plain),
	}
}

func preservedEncryptedSecret(encKey string, existing any) any {
	if isEncryptedSecretEnvelope(existing) {
		return existing
	}
	if s, ok := existing.(string); ok && strings.TrimSpace(s) != "" {
		return makeEncryptedSecret(encKey, s)
	}
	return ""
}

func hasStoredSecretValue(v any) bool {
	if isEncryptedSecretEnvelope(v) {
		return true
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
		return true
	}
	return false
}

func normalizeSecretForStorage(encKey string, incoming, existing any) any {
	preserved := preservedEncryptedSecret(encKey, existing)
	if isPublicSecretMarker(incoming) || incoming == nil {
		return preserved
	}
	if isEncryptedSecretEnvelope(incoming) {
		if preserved != "" {
			return preserved
		}
		return incoming
	}
	if s, ok := incoming.(string); ok {
		t := strings.TrimSpace(s)
		if isSecretDisplayPlaceholder(t) {
			return preserved
		}
		return makeEncryptedSecret(encKey, t)
	}
	return preserved
}

func encryptSensitiveConfig(encKey string, incoming, existing any, currentKey string) any {
	if currentKey != "" && isSensitiveConfigKey(currentKey) {
		return normalizeSecretForStorage(encKey, incoming, existing)
	}
	if arr, ok := incoming.([]any); ok {
		exArr, _ := existing.([]any)
		out := make([]any, len(arr))
		for i, item := range arr {
			var ex any
			if i < len(exArr) {
				ex = exArr[i]
			}
			out[i] = encryptSensitiveConfig(encKey, item, ex, "")
		}
		return out
	}
	m, ok := incoming.(map[string]any)
	if !ok {
		return incoming
	}
	if isEncryptedSecretEnvelope(m) || isPublicSecretMarker(m) {
		return m
	}
	exMap, _ := existing.(map[string]any)
	out := make(map[string]any, len(m))
	for k, v := range m {
		var ex any
		if exMap != nil {
			ex = exMap[k]
		}
		out[k] = encryptSensitiveConfig(encKey, v, ex, k)
	}
	return out
}

func mergeSubmittedSecretsForStorage(encKey string, stored, submitted any, currentKey string) any {
	if currentKey != "" && isSensitiveConfigKey(currentKey) {
		return normalizeSecretForStorage(encKey, submitted, stored)
	}
	if _, ok := submitted.([]any); ok {
		return submitted
	}
	subMap, ok := submitted.(map[string]any)
	if !ok {
		if submitted == nil {
			return stored
		}
		return submitted
	}
	res := asMap(stored)
	for k, v := range subMap {
		res[k] = mergeSubmittedSecretsForStorage(encKey, res[k], v, k)
	}
	return res
}

func collectEnabledChannelMissingSecrets(channels any) []string {
	m, ok := channels.(map[string]any)
	if !ok {
		return nil
	}
	var missing []string
	for ch, keys := range requiredChannelSecrets {
		cc, ok := m[ch].(map[string]any)
		if !ok {
			continue
		}
		if enabled, _ := cc["enabled"].(bool); !enabled {
			continue
		}
		for _, k := range keys {
			if !hasStoredSecretValue(cc[k]) {
				missing = append(missing, "channels."+ch+"."+k)
			}
		}
	}
	return missing
}

func normalizeChannelConfigAliases(channels any) any {
	m, ok := channels.(map[string]any)
	if !ok {
		return channels
	}
	res := asMap(m)
	for ch, aliases := range channelFieldAliases {
		cc, ok := res[ch].(map[string]any)
		if !ok {
			continue
		}
		norm := asMap(cc)
		for alias, canonical := range aliases {
			val, exists := norm[alias]
			if !exists {
				continue
			}
			if isEmptyConfigValue(norm[canonical]) && !isEmptyConfigValue(val) {
				norm[canonical] = val
			}
			delete(norm, alias)
		}
		res[ch] = norm
	}
	return res
}

func sanitizeSensitiveConfig(v any, currentKey string) any {
	if isEncryptedSecretEnvelope(v) {
		m := v.(map[string]any)
		preview, _ := m["preview"].(string)
		return publicSecret(preview, true)
	}
	if isPublicSecretMarker(v) {
		m := v.(map[string]any)
		preview, _ := m["preview"].(string)
		cfgFlag := true
		if b, ok := m["configured"].(bool); ok {
			cfgFlag = b
		}
		return publicSecret(preview, cfgFlag)
	}
	if currentKey != "" && isSensitiveConfigKey(currentKey) {
		if s, ok := v.(string); ok {
			return publicSecret(keyPreview(s), s != "")
		}
	}
	if arr, ok := v.([]any); ok {
		out := make([]any, len(arr))
		for i, item := range arr {
			out[i] = sanitizeSensitiveConfig(item, "")
		}
		return out
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		out[k] = sanitizeSensitiveConfig(val, k)
	}
	return out
}

func decryptSensitiveConfig(encKey string, v any, currentKey string) (any, error) {
	if isEncryptedSecretEnvelope(v) {
		m := v.(map[string]any)
		rawVal, _ := m["value"].(string)
		var plain string
		if err := DecryptJSON(encKey, rawVal, &plain); err != nil {
			return nil, fmt.Errorf("failed to decrypt %s: %w", currentKey, err)
		}
		return plain, nil
	}
	if currentKey != "" && isSensitiveConfigKey(currentKey) {
		if isPublicSecretMarker(v) {
			return nil, nil
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s, nil
		}
		return nil, nil
	}
	if arr, ok := v.([]any); ok {
		out := make([]any, len(arr))
		for i, item := range arr {
			d, err := decryptSensitiveConfig(encKey, item, "")
			if err != nil {
				return nil, err
			}
			out[i] = d
		}
		return out, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v, nil
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		d, err := decryptSensitiveConfig(encKey, val, k)
		if err != nil {
			return nil, err
		}
		if d != nil {
			out[k] = d
		}
	}
	return out, nil
}

func normalizePeerMatchID(v string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(v), "@"))
}

func applyChannelOwnerOnlyForRuntime(channels any) any {
	normalized := normalizeChannelConfigAliases(channels)
	m, ok := normalized.(map[string]any)
	if !ok {
		return normalized
	}
	allowKeys := []string{"allowFrom", "allow_from", "allowedUserIds", "allowed_user_ids", "allowedUsers", "allowed_users"}
	res := asMap(m)
	for chName, rawCh := range res {
		cc, ok := rawCh.(map[string]any)
		if !ok {
			continue
		}
		ownerOnly := cc["ownerOnly"] == true || cc["owner_only"] == true
		if !ownerOnly {
			continue
		}
		ownerIDs := asStringSlice(cc["ownerIds"])
		if len(ownerIDs) == 0 {
			ownerIDs = asStringSlice(cc["owner_ids"])
		}
		ownerSet := make(map[string]bool, len(ownerIDs))
		for _, id := range ownerIDs {
			if n := normalizePeerMatchID(id); n != "" {
				ownerSet[n] = true
			}
		}
		currentAllow := asStringSlice(cc["allowFrom"])
		if len(currentAllow) == 0 {
			currentAllow = asStringSlice(cc["allow_from"])
		}
		var matched []string
		for _, id := range currentAllow {
			if ownerSet[normalizePeerMatchID(id)] {
				matched = append(matched, id)
			}
		}
		effective := ownerIDs
		if len(matched) > 0 {
			effective = matched
		}
		if effective == nil {
			effective = []string{}
		}
		nextCh := asMap(cc)
		for _, k := range allowKeys {
			delete(nextCh, k)
		}
		nextCh["allowFrom"] = effective
		nextCh["ownerOnly"] = true
		for subKey, subVal := range nextCh {
			subMap, ok := subVal.(map[string]any)
			if !ok {
				continue
			}
			hasAllow := false
			for _, k := range allowKeys {
				if _, exists := subMap[k]; exists {
					hasAllow = true
					break
				}
			}
			if hasAllow {
				nextSub := asMap(subMap)
				for _, k := range allowKeys {
					delete(nextSub, k)
				}
				nextSub["allowFrom"] = effective
				nextCh[subKey] = nextSub
			}
		}
		res[chName] = nextCh
	}
	return res
}

func normalizeChatAccess(v any) map[string]any {
	def := map[string]any{
		"mode":                   "disabled",
		"allowedConversationIds": []string{},
		"allowBotToBot":          false,
		"maxTurns":               2,
		"maxTokensPerRun":        1200,
	}
	m, ok := v.(map[string]any)
	if !ok {
		return def
	}
	mode := textVal(m["mode"], "disabled")
	if mode != "disabled" && mode != "mention-only" && mode != "respond" {
		mode = "disabled"
	}
	allowed := asStringSlice(m["allowedConversationIds"])
	allowBot, _ := m["allowBotToBot"].(bool)
	maxTurns := 2
	if n, ok := toInt(m["maxTurns"]); ok && n >= 0 && n <= 6 {
		maxTurns = n
	}
	maxTokens := 1200
	if n, ok := toInt(m["maxTokensPerRun"]); ok && n >= 128 && n <= 4096 {
		maxTokens = n
	}
	return map[string]any{
		"mode":                   mode,
		"allowedConversationIds": allowed,
		"allowBotToBot":          allowBot,
		"maxTurns":               maxTurns,
		"maxTokensPerRun":        maxTokens,
	}
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	default:
		return 0, false
	}
}

func asMapSlice(v any) []map[string]any {
	switch arr := v.(type) {
	case []map[string]any:
		out := make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			if item != nil {
				out = append(out, asMap(item))
			}
		}
		return out
	case []any:
		out := make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok && m != nil {
				out = append(out, asMap(m))
			}
		}
		return out
	default:
		return []map[string]any{}
	}
}

func normalizeTelegramTopicID(v any) string {
	var text string
	switch t := v.(type) {
	case nil:
		return telegramMainTopicID
	case string:
		text = strings.TrimSpace(t)
	case float64:
		text = fmt.Sprintf("%.0f", t)
	case int:
		text = fmt.Sprintf("%d", t)
	case int64:
		text = fmt.Sprintf("%d", t)
	case json.Number:
		text = strings.TrimSpace(t.String())
	default:
		text = strings.TrimSpace(fmt.Sprint(v))
	}
	if text == "" || text == "0" || text == "1" || strings.EqualFold(text, telegramMainTopicID) {
		return telegramMainTopicID
	}
	return text
}

func normalizeTelegramTopicLock(v any) map[string]any {
	rec := asMap(v)
	rawGroups := asMapSlice(rec["groups"])
	now := httpapi.FormatISO(time.Now().UTC())
	groups := make([]map[string]any, 0, len(rawGroups))
	hasRules := false
	for _, gm := range rawGroups {
		chatID := textVal(gm["chatId"], textVal(gm["chat_id"], ""))
		if chatID == "" {
			continue
		}
		isForum := true
		if b, ok := gm["isForum"].(bool); ok {
			isForum = b
		}
		allowMain := true
		if b, ok := gm["allowMainTopic"].(bool); ok {
			allowMain = b
		}
		allowed := []string{}
		allowedSet := make(map[string]bool)
		appendAllowed := func(raw any) {
			tid := normalizeTelegramTopicID(raw)
			if tid == telegramMainTopicID || allowedSet[tid] {
				return
			}
			allowedSet[tid] = true
			allowed = append(allowed, tid)
		}
		switch rawAllowed := gm["allowedTopicIds"].(type) {
		case []string:
			for _, id := range rawAllowed {
				appendAllowed(id)
			}
		case []any:
			for _, id := range rawAllowed {
				appendAllowed(id)
			}
		}
		rawPrimaryVal := gm["primaryTopicId"]
		if rawPrimaryVal == nil {
			rawPrimaryVal = gm["primary_thread_id"]
		}
		if rawPrimaryVal == nil {
			rawPrimaryVal = gm["primaryTopic"]
		}
		rawPrimary := normalizeTelegramTopicID(rawPrimaryVal)
		primaryAllowed := false
		if rawPrimary == telegramMainTopicID {
			primaryAllowed = allowMain
		} else {
			primaryAllowed = allowedSet[rawPrimary]
		}
		primary := rawPrimary
		if !primaryAllowed {
			if len(allowed) > 0 {
				primary = allowed[0]
			} else if allowMain {
				primary = telegramMainTopicID
			} else {
				primary = ""
			}
		}
		if !allowMain || len(allowed) > 0 || (primary != "" && primary != telegramMainTopicID) {
			hasRules = true
		}
		groups = append(groups, map[string]any{
			"chatId":          chatID,
			"title":           textVal(gm["title"], ""),
			"isForum":         isForum,
			"allowedTopicIds": allowed,
			"allowMainTopic":  allowMain,
			"primaryTopicId":  primary,
			"updatedAt":       textVal(gm["updatedAt"], now),
		})
	}
	enabled := rec["enabled"] == true || hasRules
	return map[string]any{
		"enabled":       enabled,
		"defaultPolicy": "allow",
		"groups":        groups,
	}
}

func normalizeTelegramTopicRegistry(v any) map[string]any {
	rec := asMap(v)
	rawGroups := asMapSlice(rec["groups"])
	now := httpapi.FormatISO(time.Now().UTC())
	groups := make([]map[string]any, 0, len(rawGroups))
	for _, gm := range rawGroups {
		chatID := textVal(gm["chatId"], textVal(gm["chat_id"], ""))
		if chatID == "" {
			continue
		}
		isForum := true
		if b, ok := gm["isForum"].(bool); ok {
			isForum = b
		}
		source := "observed"
		if textVal(gm["source"], "") == "manual" {
			source = "manual"
		}
		lastSeen := textVal(gm["lastSeenAt"], now)
		rawTopics := asMapSlice(gm["topics"])
		topics := make([]map[string]any, 0, len(rawTopics))
		for _, tm := range rawTopics {
			tid := tm["messageThreadId"]
			if tid == nil {
				tid = tm["message_thread_id"]
			}
			tsrc := "observed"
			if textVal(tm["source"], "") == "manual" {
				tsrc = "manual"
			}
			topics = append(topics, map[string]any{
				"messageThreadId": normalizeTelegramTopicID(tid),
				"title":           textVal(tm["title"], ""),
				"lastSeenAt":      textVal(tm["lastSeenAt"], now),
				"source":          tsrc,
			})
		}
		if len(topics) == 0 {
			topics = append(topics, map[string]any{
				"messageThreadId": telegramMainTopicID,
				"title":           "Main topic",
				"lastSeenAt":      lastSeen,
				"source":          source,
			})
		}
		groups = append(groups, map[string]any{
			"chatId":     chatID,
			"title":      textVal(gm["title"], ""),
			"isForum":    isForum,
			"lastSeenAt": lastSeen,
			"source":     source,
			"topics":     topics,
		})
	}
	return map[string]any{"groups": groups}
}

func mergeTelegramTopicRegistry(existing, incoming any) map[string]any {
	cur := normalizeTelegramTopicRegistry(existing)
	next := normalizeTelegramTopicRegistry(incoming)
	curGroups, _ := cur["groups"].([]map[string]any)
	nextGroups, _ := next["groups"].([]map[string]any)
	byChat := make(map[string]map[string]any, len(curGroups))
	order := make([]string, 0, len(curGroups)+len(nextGroups))
	for _, g := range curGroups {
		cid := textVal(g["chatId"], "")
		byChat[cid] = g
		order = append(order, cid)
	}
	for _, g := range nextGroups {
		cid := textVal(g["chatId"], "")
		cg, exists := byChat[cid]
		if !exists {
			byChat[cid] = g
			order = append(order, cid)
			continue
		}
		gSrc := textVal(g["source"], "observed")
		cSrc := textVal(cg["source"], "observed")
		if gSrc == "manual" || cSrc != "manual" {
			if t := textVal(g["title"], ""); t != "" {
				cg["title"] = t
			}
		}
		cg["isForum"] = g["isForum"]
		if ls := textVal(g["lastSeenAt"], ""); ls != "" {
			cg["lastSeenAt"] = ls
		}
		if gSrc == "manual" || cSrc == "manual" {
			cg["source"] = "manual"
		}
		cTopics, _ := cg["topics"].([]map[string]any)
		nTopics, _ := g["topics"].([]map[string]any)
		byTID := make(map[string]map[string]any, len(cTopics))
		for _, t := range cTopics {
			byTID[textVal(t["messageThreadId"], "")] = t
		}
		for _, t := range nTopics {
			tid := textVal(t["messageThreadId"], "")
			ct, ok := byTID[tid]
			if !ok {
				cTopics = append(cTopics, t)
				byTID[tid] = t
				continue
			}
			tsrc := textVal(t["source"], "observed")
			ctsrc := textVal(ct["source"], "observed")
			if tsrc == "manual" || ctsrc != "manual" {
				if title := textVal(t["title"], ""); title != "" {
					ct["title"] = title
				}
			}
			if ls := textVal(t["lastSeenAt"], ""); ls != "" {
				ct["lastSeenAt"] = ls
			}
			if tsrc == "manual" || ctsrc == "manual" {
				ct["source"] = "manual"
			}
		}
		cg["topics"] = cTopics
	}
	out := make([]map[string]any, 0, len(order))
	for _, cid := range order {
		out = append(out, byChat[cid])
	}
	return map[string]any{"groups": out}
}

func serializeTelegramTopics(identityID string, channels any) map[string]any {
	norm := asMap(normalizeChannelConfigAliases(channels))
	tg := asMap(norm["telegram"])
	return map[string]any{
		"identityId":    identityID,
		"topicLock":     normalizeTelegramTopicLock(tg["topicLock"]),
		"topicRegistry": normalizeTelegramTopicRegistry(tg["topicRegistry"]),
	}
}

func ensureGeneralConfig(ctx context.Context, pool *pgxpool.Pool) (map[string]any, error) {
	var raw []byte
	err := pool.QueryRow(ctx, `SELECT "config" FROM "BotManagerGeneralConfig" WHERE "id"='default'`).Scan(&raw)
	if err != nil {
		cfg := attachRuntimeSyncState(defaultGeneralConfig(), defaultRuntimeSyncState())
		b, _ := json.Marshal(cfg)
		_, _ = pool.Exec(ctx, `INSERT INTO "BotManagerGeneralConfig" ("id","config","createdAt","updatedAt") VALUES ('default',$1,now(),now()) ON CONFLICT ("id") DO NOTHING`, b)
		if err2 := pool.QueryRow(ctx, `SELECT "config" FROM "BotManagerGeneralConfig" WHERE "id"='default'`).Scan(&raw); err2 != nil {
			return cfg, nil
		}
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed == nil {
		parsed = attachRuntimeSyncState(defaultGeneralConfig(), defaultRuntimeSyncState())
	}
	return parsed, nil
}

func getRuntimeSyncState(cfgMap map[string]any) map[string]any {
	raw := asMap(cfgMap[runtimeSyncConfigKey])
	def := defaultRuntimeSyncState()
	dirty, hasDirty := raw["runtimeDirty"].(bool)
	if !hasDirty {
		dirty = def["runtimeDirty"].(bool)
	}
	changedCount := 0
	if n, ok := toInt(raw["lastRuntimePullChangedCount"]); ok {
		changedCount = n
	}
	conflictCount := 0
	if n, ok := toInt(raw["lastRuntimePullConflictCount"]); ok {
		conflictCount = n
	}
	return map[string]any{
		"runtimeDirty":                 dirty,
		"runtimeDirtySince":            stringOrNil(raw["runtimeDirtySince"]),
		"runtimeDirtyReason":           stringOrNil(raw["runtimeDirtyReason"]),
		"lastRuntimeSyncAt":            stringOrNil(raw["lastRuntimeSyncAt"]),
		"lastRuntimeSyncError":         stringOrNil(raw["lastRuntimeSyncError"]),
		"lastRuntimePullAt":            stringOrNil(raw["lastRuntimePullAt"]),
		"lastRuntimePullChangedCount":  changedCount,
		"lastRuntimePullConflictCount": conflictCount,
	}
}

func stripInternalGeneralConfig(cfgMap map[string]any) map[string]any {
	out := asMap(cfgMap)
	delete(out, runtimeSyncConfigKey)
	return out
}

func attachRuntimeSyncState(cfgMap, syncState map[string]any) map[string]any {
	out := stripInternalGeneralConfig(cfgMap)
	out[runtimeSyncConfigKey] = syncState
	return out
}

func runtimeModeFromConfig(cfgMap map[string]any) string {
	mode, _ := cfgMap["runtimeMode"].(string)
	if slices.Contains(runtimeModes, mode) {
		return mode
	}
	return "single-active-personality"
}

func allowRuntimeReload(cfgMap map[string]any) bool {
	gw := asMap(cfgMap["gateway"])
	if b, ok := gw["allowRuntimeReload"].(bool); ok {
		return b
	}
	return true
}

func restartAfterSync(cfgMap, settingsMap map[string]any) bool {
	gw := asMap(cfgMap["gateway"])
	if b, ok := gw["restartAfterSync"].(bool); ok {
		return b
	}
	sgw := asMap(settingsMap["gateway"])
	if b, ok := sgw["restartAfterSync"].(bool); ok {
		return b
	}
	return false
}

func createDirtyRuntimeSyncState(previous map[string]any, reason string) map[string]any {
	now := httpapi.FormatISO(time.Now().UTC())
	out := asMap(previous)
	dirtySince := any(now)
	if previous["runtimeDirty"] == true && previous["runtimeDirtySince"] != nil {
		dirtySince = previous["runtimeDirtySince"]
	}
	out["runtimeDirty"] = true
	out["runtimeDirtySince"] = dirtySince
	out["runtimeDirtyReason"] = reason
	out["lastRuntimeSyncError"] = nil
	return out
}

func saveGeneralConfig(ctx context.Context, pool *pgxpool.Pool, actor string, cfgMap map[string]any) error {
	b, err := json.Marshal(cfgMap)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO "BotManagerGeneralConfig" ("id","config","updatedBy","createdAt","updatedAt")
		VALUES ('default',$1,$2,now(),now())
		ON CONFLICT ("id") DO UPDATE SET "config"=$1,"updatedBy"=$2,"updatedAt"=now()`,
		b, actor)
	return err
}

func markRuntimeDirty(ctx context.Context, pool *pgxpool.Pool, actor, reason string) map[string]any {
	cur, _ := ensureGeneralConfig(ctx, pool)
	syncState := createDirtyRuntimeSyncState(getRuntimeSyncState(cur), reason)
	_ = saveGeneralConfig(ctx, pool, actor, attachRuntimeSyncState(cur, syncState))
	return syncState
}

func markRuntimeSynced(ctx context.Context, pool *pgxpool.Pool, actor string) map[string]any {
	cur, _ := ensureGeneralConfig(ctx, pool)
	syncState := getRuntimeSyncState(cur)
	syncState["runtimeDirty"] = false
	syncState["runtimeDirtySince"] = nil
	syncState["runtimeDirtyReason"] = nil
	syncState["lastRuntimeSyncAt"] = httpapi.FormatISO(time.Now().UTC())
	syncState["lastRuntimeSyncError"] = nil
	_ = saveGeneralConfig(ctx, pool, actor, attachRuntimeSyncState(cur, syncState))
	return syncState
}

func markRuntimeSyncFailed(ctx context.Context, pool *pgxpool.Pool, actor, msg string) map[string]any {
	cur, _ := ensureGeneralConfig(ctx, pool)
	prev := getRuntimeSyncState(cur)
	now := httpapi.FormatISO(time.Now().UTC())
	dirtySince := prev["runtimeDirtySince"]
	if dirtySince == nil {
		dirtySince = now
	}
	dirtyReason := prev["runtimeDirtyReason"]
	if dirtyReason == nil {
		dirtyReason = "Runtime sync failed"
	}
	syncState := asMap(prev)
	syncState["runtimeDirty"] = true
	syncState["runtimeDirtySince"] = dirtySince
	syncState["runtimeDirtyReason"] = dirtyReason
	syncState["lastRuntimeSyncError"] = msg
	_ = saveGeneralConfig(ctx, pool, actor, attachRuntimeSyncState(cur, syncState))
	return syncState
}

func markRuntimePullResult(ctx context.Context, pool *pgxpool.Pool, actor string, pull RuntimeWorkspacePull) map[string]any {
	cur, _ := ensureGeneralConfig(ctx, pool)
	prev := getRuntimeSyncState(cur)
	now := httpapi.FormatISO(time.Now().UTC())
	hasWriteback := len(pull.AppliedPaths) > 0 || len(pull.ConflictPaths) > 0
	dirty := prev["runtimeDirty"] == true || hasWriteback
	dirtySince := prev["runtimeDirtySince"]
	if hasWriteback && dirtySince == nil {
		dirtySince = now
	}
	dirtyReason := prev["runtimeDirtyReason"]
	if len(pull.ConflictPaths) > 0 {
		dirtyReason = "Runtime pull created conflict copies"
	} else if hasWriteback {
		dirtyReason = "Runtime pull applied workspace changes"
	}
	syncState := asMap(prev)
	syncState["runtimeDirty"] = dirty
	syncState["runtimeDirtySince"] = dirtySince
	syncState["runtimeDirtyReason"] = dirtyReason
	syncState["lastRuntimeSyncError"] = nil
	syncState["lastRuntimePullAt"] = now
	syncState["lastRuntimePullChangedCount"] = pull.PulledCount
	syncState["lastRuntimePullConflictCount"] = len(pull.ConflictPaths)
	_ = saveGeneralConfig(ctx, pool, actor, attachRuntimeSyncState(cur, syncState))
	return syncState
}

func setRuntimeProviderConfig(ctx context.Context, pool *pgxpool.Pool, actor, provider, accountID, openRouterProfileID string) (map[string]any, map[string]any) {
	cur, _ := ensureGeneralConfig(ctx, pool)
	pub := stripInternalGeneralConfig(cur)
	pub["activeProvider"] = provider
	if accountID != "" {
		pub["activeProviderAccountId"] = accountID
	} else if openRouterProfileID != "" {
		pub["activeProviderAccountId"] = openRouterProfileID
	} else {
		pub["activeProviderAccountId"] = nil
	}
	if openRouterProfileID != "" {
		pub["activeOpenRouterProfileId"] = openRouterProfileID
	} else {
		pub["activeOpenRouterProfileId"] = nil
	}
	reason := "Provider activated: " + provider
	if provider == "openrouter" {
		reason = "OpenRouter account activated"
	}
	syncState := createDirtyRuntimeSyncState(getRuntimeSyncState(cur), reason)
	_ = saveGeneralConfig(ctx, pool, actor, attachRuntimeSyncState(pub, syncState))
	return pub, syncState
}

func resolveEffectiveRuntimeProvider(publicConfig map[string]any, mainIdentity map[string]any, providerAccounts []map[string]any) map[string]any {
	fallbackProvider, _ := publicConfig["activeProvider"].(string)
	if fallbackProvider == "" && len(providerAccounts) > 0 {
		fallbackProvider, _ = providerAccounts[0]["provider"].(string)
	}
	fallbackAccountID, _ := publicConfig["activeProviderAccountId"].(string)
	if fallbackAccountID == "" {
		fallbackAccountID, _ = publicConfig["activeOpenRouterProfileId"].(string)
	}
	mainRP, _ := mainIdentity["runtimeProvider"].(string)
	mainRPA, _ := mainIdentity["runtimeProviderAccountId"].(string)
	mainRORP, _ := mainIdentity["runtimeOpenRouterProfileId"].(string)

	activeProvider := fallbackProvider
	requestedAccountID := fallbackAccountID
	if mainRP != "" {
		activeProvider = mainRP
		if mainRPA != "" {
			requestedAccountID = mainRPA
		} else if activeProvider == "openrouter" && mainRORP != "" {
			requestedAccountID = mainRORP
		} else {
			requestedAccountID = ""
		}
	}

	var activeAccountID string
	if activeProvider != "" {
		if requestedAccountID != "" {
			for _, acc := range providerAccounts {
				if acc["id"] == requestedAccountID && acc["provider"] == activeProvider {
					activeAccountID, _ = acc["id"].(string)
					break
				}
			}
		}
		if activeAccountID == "" {
			for _, acc := range providerAccounts {
				if acc["provider"] == activeProvider && acc["isActive"] == true {
					activeAccountID, _ = acc["id"].(string)
					break
				}
			}
		}
		if activeAccountID == "" {
			for _, acc := range providerAccounts {
				if acc["provider"] == activeProvider {
					activeAccountID, _ = acc["id"].(string)
					break
				}
			}
		}
	}
	effectiveAccountID := activeAccountID
	if effectiveAccountID == "" {
		effectiveAccountID = requestedAccountID
	}
	var outProvider, outAccountID, outORID any
	if activeProvider != "" {
		outProvider = activeProvider
	}
	if effectiveAccountID != "" {
		outAccountID = effectiveAccountID
	}
	if activeProvider == "openrouter" {
		outORID = outAccountID
	} else {
		outORID = stringOrNil(publicConfig["activeOpenRouterProfileId"])
	}
	return map[string]any{
		"activeProvider":            outProvider,
		"activeProviderAccountId":   outAccountID,
		"activeOpenRouterProfileId": outORID,
	}
}

func verifyCredentialGate(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, userID, password, botManagerKey, confirmText string) error {
	if confirmText != "CREDENTIALS" {
		return fmt.Errorf("%w: confirmation text must be CREDENTIALS", errForbidden)
	}
	if cfg.BotManagerKey == "" || cfg.BotManagerEncKey == "" {
		return errNotConfigured
	}
	if !safeEq(botManagerKey, cfg.BotManagerKey) {
		return fmt.Errorf("%w: bot manager key is invalid", errForbidden)
	}
	var passwordHash string
	if err := pool.QueryRow(ctx, `SELECT "passwordHash" FROM "User" WHERE "id"=$1`, userID).Scan(&passwordHash); err != nil {
		return fmt.Errorf("%w: invalid user", errForbidden)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)); err != nil {
		return fmt.Errorf("%w: password confirmation failed", errForbidden)
	}
	return nil
}

func normalizeWorkspacePath(value string) string {
	normalized := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/"), "/")
	normalized = strings.TrimLeft(normalized, "/")
	if normalized == "" || len(normalized) > 240 {
		return ""
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ""
		}
	}
	if !workspacePathRegexp.MatchString(normalized) {
		return ""
	}
	return normalized
}

func isReadOnlyWorkspacePath(p string) bool {
	return readOnlyWorkspacePaths[strings.ToLower(p)]
}

func isProtectedWorkspacePath(p string) bool {
	return protectedWorkspacePaths[strings.ToLower(p)]
}

func decryptRecordOrEmpty(encKey, encoded string) map[string]any {
	if strings.TrimSpace(encoded) == "" {
		return map[string]any{}
	}
	if strings.HasPrefix(encoded, "v1:") {
		var out map[string]any
		if encKey != "" && DecryptJSON(encKey, encoded, &out) == nil && out != nil {
			return out
		}
		return map[string]any{}
	}
	var plain map[string]any
	if json.Unmarshal([]byte(encoded), &plain) == nil && plain != nil {
		return plain
	}
	return map[string]any{}
}

func writeBotAudit(ctx context.Context, pool *pgxpool.Pool, actor, action, entity, entityID string, metadata map[string]any) {
	metaJSON, _ := json.Marshal(metadata)
	if len(metaJSON) == 0 || string(metaJSON) == "null" {
		metaJSON = []byte("{}")
	}
	_, _ = pool.Exec(ctx, `
		INSERT INTO "AuditLog" ("id","actor","action","entity","entityId","metadata","createdAt")
		VALUES (gen_random_uuid()::text,$1,$2,$3,$4,$5,now())`,
		actor, action, entity, entityID, metaJSON)
}
