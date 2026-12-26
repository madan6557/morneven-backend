-- The ten staff pages and the Voidborn page were published with placeholder stats.
-- Give each one values that match its text. A page whose stats were edited since is
-- left alone: only flat stats (50 for characters, 74 for danger level 4) are replaced.
WITH next(id, stats) AS (VALUES
  ('char-015', '{"combat":26,"intelligence":77,"charisma":46,"stealth":31,"perception":84,"detail":{"combat":{"strength":18,"defense":20,"agility":16,"endurance":34,"adaptation":41},"intelligence":{"iq":84,"eq":66,"sq":82},"charisma":{"persuasion":62,"intimidation":48,"manipulation":28},"stealth":{"presenceControl":34,"silence":46,"environmentControl":30,"visualMasking":15},"perception":{"acuity":88,"focus":93,"intuition":70}}}'::jsonb),
  ('char-016', '{"combat":54,"intelligence":72,"charisma":36,"stealth":36,"perception":83,"detail":{"combat":{"strength":36,"defense":28,"agility":58,"endurance":72,"adaptation":78},"intelligence":{"iq":80,"eq":64,"sq":71},"charisma":{"persuasion":57,"intimidation":27,"manipulation":24},"stealth":{"presenceControl":30,"silence":38,"environmentControl":55,"visualMasking":22},"perception":{"acuity":92,"focus":81,"intuition":76}}}'::jsonb),
  ('char-017', '{"combat":43,"intelligence":64,"charisma":32,"stealth":53,"perception":82,"detail":{"combat":{"strength":42,"defense":38,"agility":28,"endurance":47,"adaptation":60},"intelligence":{"iq":91,"eq":58,"sq":44},"charisma":{"persuasion":40,"intimidation":31,"manipulation":26},"stealth":{"presenceControl":63,"silence":78,"environmentControl":42,"visualMasking":29},"perception":{"acuity":86,"focus":94,"intuition":67}}}'::jsonb),
  ('char-018', '{"combat":47,"intelligence":85,"charisma":32,"stealth":75,"perception":90,"detail":{"combat":{"strength":24,"defense":27,"agility":52,"endurance":57,"adaptation":74},"intelligence":{"iq":83,"eq":81,"sq":92},"charisma":{"persuasion":55,"intimidation":22,"manipulation":18},"stealth":{"presenceControl":84,"silence":90,"environmentControl":73,"visualMasking":51},"perception":{"acuity":93,"focus":88,"intuition":90}}}'::jsonb),
  ('char-019', '{"combat":47,"intelligence":70,"charisma":62,"stealth":20,"perception":82,"detail":{"combat":{"strength":52,"defense":41,"agility":27,"endurance":55,"adaptation":58},"intelligence":{"iq":70,"eq":77,"sq":63},"charisma":{"persuasion":68,"intimidation":72,"manipulation":45},"stealth":{"presenceControl":22,"silence":19,"environmentControl":26,"visualMasking":11},"perception":{"acuity":82,"focus":76,"intuition":88}}}'::jsonb),
  ('char-020', '{"combat":70,"intelligence":76,"charisma":62,"stealth":49,"perception":80,"detail":{"combat":{"strength":64,"defense":70,"agility":57,"endurance":76,"adaptation":81},"intelligence":{"iq":73,"eq":79,"sq":75},"charisma":{"persuasion":78,"intimidation":74,"manipulation":35},"stealth":{"presenceControl":47,"silence":50,"environmentControl":61,"visualMasking":38},"perception":{"acuity":80,"focus":84,"intuition":77}}}'::jsonb),
  ('char-021', '{"combat":61,"intelligence":71,"charisma":41,"stealth":54,"perception":84,"detail":{"combat":{"strength":51,"defense":55,"agility":60,"endurance":69,"adaptation":72},"intelligence":{"iq":66,"eq":70,"sq":78},"charisma":{"persuasion":59,"intimidation":41,"manipulation":22},"stealth":{"presenceControl":45,"silence":62,"environmentControl":70,"visualMasking":40},"perception":{"acuity":84,"focus":87,"intuition":82}}}'::jsonb),
  ('char-022', '{"combat":54,"intelligence":77,"charisma":41,"stealth":31,"perception":81,"detail":{"combat":{"strength":63,"defense":40,"agility":38,"endurance":61,"adaptation":66},"intelligence":{"iq":78,"eq":88,"sq":64},"charisma":{"persuasion":69,"intimidation":33,"manipulation":20},"stealth":{"presenceControl":35,"silence":44,"environmentControl":31,"visualMasking":14},"perception":{"acuity":79,"focus":83,"intuition":80}}}'::jsonb),
  ('char-023', '{"combat":33,"intelligence":77,"charisma":58,"stealth":25,"perception":80,"detail":{"combat":{"strength":17,"defense":19,"agility":31,"endurance":42,"adaptation":57},"intelligence":{"iq":72,"eq":90,"sq":68},"charisma":{"persuasion":86,"intimidation":38,"manipulation":49},"stealth":{"presenceControl":21,"silence":27,"environmentControl":18,"visualMasking":33},"perception":{"acuity":77,"focus":80,"intuition":84}}}'::jsonb),
  ('char-024', '{"combat":30,"intelligence":77,"charisma":45,"stealth":15,"perception":78,"detail":{"combat":{"strength":16,"defense":18,"agility":21,"endurance":46,"adaptation":49},"intelligence":{"iq":95,"eq":63,"sq":72},"charisma":{"persuasion":74,"intimidation":40,"manipulation":22},"stealth":{"presenceControl":14,"silence":16,"environmentControl":19,"visualMasking":10},"perception":{"acuity":71,"focus":89,"intuition":73}}}'::jsonb),
  ('crea-011', '{"combat":76,"cognition":58,"predation":80,"senses":86,"ferocity":62,"detail":{"combat":{"strength":68,"defense":82,"agility":46,"endurance":88,"adaptation":95},"cognition":{"problemSolving":38,"memory":44,"instinct":92},"predation":{"ambush":72,"camouflage":86,"quietude":96,"trapping":64},"senses":{"tracking":83,"detection":97,"awareness":79},"ferocity":{"intimidation":84,"dominance":62,"hostility":41}}}'::jsonb)
)
UPDATE "LoreItem" l
SET "metadata" = jsonb_set(l."metadata", '{stats}', next.stats), "updatedAt" = CURRENT_TIMESTAMP
FROM next
WHERE l."id" = next.id
  AND NOT EXISTS (
    SELECT 1 FROM jsonb_each(l."metadata"#>'{stats,detail}') AS grp, jsonb_each(grp.value) AS stat
    WHERE stat.value <> CASE WHEN l."category" = 'creature' THEN '74'::jsonb ELSE '50'::jsonb END
  );

-- Desktop clients get the characters from the next migration; this sends the Voidborn.
INSERT INTO "SyncChange" ("operationId", "entity", "entityId", "action", "record")
SELECT 'new-page-stats-20261226-' || l."id", 'lore', l."id", 'upsert', jsonb_set(c."record", '{stats}', l."metadata"->'stats')
FROM "LoreItem" l
CROSS JOIN LATERAL (
  SELECT s."record" FROM "SyncChange" s WHERE s."entity" = 'lore' AND s."entityId" = l."id" ORDER BY s."sequence" DESC LIMIT 1
) c
WHERE l."id" = 'crea-011' AND jsonb_typeof(c."record") = 'object'
ON CONFLICT ("operationId") DO NOTHING;
