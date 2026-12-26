-- The sync used to drop the likes and dislikes of characters, so desktop copies lack
-- them. Send each character that has either list again, with the lists included.
-- Same record shape as readRecord in the sync service.
INSERT INTO "SyncChange" ("operationId", "entity", "entityId", "action", "record")
SELECT 'character-lists-20261226-' || l."id", 'lore', l."id", 'upsert',
  (l."metadata" - ARRAY['discussions', 'views', 'stars', 'viewerReaction', 'viewerStarred'])
  || jsonb_build_object('id', l."id", 'thumbnail', coalesce(l."thumbnail", ''), 'shortDesc', l."shortDesc", 'fullDesc', l."fullDesc",
    'docs', d.docs, 'name', l."name", 'type', coalesce(l."type", l."metadata"->>'type', ''), 'loreCategory', 'characters')
FROM "LoreItem" l
CROSS JOIN LATERAL (
  SELECT coalesce(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
    'type', e."type",
    'url', coalesce(nullif(trim(e."url"), ''), CASE WHEN e."type" = 'image' THEN trim(e."thumbnail") END, ''),
    'thumbnail', coalesce(nullif(trim(e."thumbnail"), ''), CASE WHEN e."type" = 'image' THEN trim(e."url") END, ''),
    'caption', coalesce(e."caption", ''),
    'date', nullif(e."date", '')
  )) ORDER BY e."date" DESC NULLS LAST), '[]'::jsonb) AS docs
  FROM "EntityDoc" e WHERE e."entityType" = l."category" AND e."entityId" = l."id"
) d
WHERE l."category" = 'character'
  AND (jsonb_typeof(l."metadata"->'likes') = 'array' OR jsonb_typeof(l."metadata"->'dislikes') = 'array')
ON CONFLICT ("operationId") DO NOTHING;
