-- Canon review of 2026-12-26, approved by the owner: 18 corrections, 31 place pages,
-- 10 staff pages, a page for the Voidborn, and notes written for each entry in place
-- of the three sentences that 67 entries shared.
--
-- Existing text is changed with replace() on the exact old wording, so an entry that was
-- edited since keeps its edit. Nothing here raises: a skipped line must not stop a deploy.
-- Each touched row gets "updatedAt" = CURRENT_TIMESTAMP, which is constant within this
-- transaction. The last section uses that to queue the changes for desktop sync.

BEGIN;

-- 1. Wording of existing lore

UPDATE "LoreItem" SET "shortDesc" = replace("shortDesc", $t$Morneven Institute's primary headquarters, built into the remains of an ancient megastructure.$t$, $t$Morneven Institute's frontline fortress facing Forbidden Sector 7, built into the remains of an ancient megastructure.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'place-001' AND position($t$Morneven Institute's primary headquarters, built into the remains of an ancient megastructure.$t$ IN "shortDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$It serves as the primary headquarters for Morneven Institute and houses over 50,000 residents including researchers, soldiers, and civilians.$t$, $t$It anchors the forward watch on Forbidden Sector 7 and houses over 50,000 residents, including soldiers, researchers, and civilians. Headquarters lies far to the south, on Lirang Isle.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'place-001' AND position($t$It serves as the primary headquarters for Morneven Institute and houses over 50,000 residents including researchers, soldiers, and civilians.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$is Morneven Central's primary cold-storage and distribution facility. It services every Citadel mess hall and every outpost supply rotation.$t$, $t$is Morneven Central's primary cold-storage and distribution facility on Lirang Isle. It services every headquarters mess hall and every outpost supply rotation, including the long haul to the Iron Citadel.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'place-005' AND position($t$is Morneven Central's primary cold-storage and distribution facility. It services every Citadel mess hall and every outpost supply rotation.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$Mechanic Bay 11 is the open-floor assembly bay where$t$, $t$Mechanic Bay 11 is the open-floor assembly bay at headquarters on Lirang Isle, where$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'place-006' AND position($t$Mechanic Bay 11 is the open-floor assembly bay where$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$is the standing designation for the collapsed Jewerlian cathedral that contains Annihilation Pattern Theta. The sector perimeter is maintained by an automated counter-resonance bombardment system at a standing operational cost of twelve Institute operatives per quarter - the operators rotate, but the role is permanent.$t$, $t$is the standing designation for the collapsed Jewerlian cathedral that contains Annihilation Pattern Theta. The cathedral was raised after the Pact of Sharing, in the years between 2 and 14 YAR, and fell in the fighting that closed them. The sector perimeter is maintained by an automated counter-resonance bombardment system and watched from twelve posts. The posts are crewed in rotation, twelve operatives each quarter. The people change; the watch does not end.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'place-004' AND position($t$is the standing designation for the collapsed Jewerlian cathedral that contains Annihilation Pattern Theta. The sector perimeter is maintained by an automated counter-resonance bombardment system at a standing operational cost of twelve Institute operatives per quarter - the operators rotate, but the role is permanent.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$the site of the Genesis Protocol terraforming project.$t$, $t$the site of the Genesis Protocol terraforming project. The first test plots hold on the western edge, near Cinderose. Everything beyond them is still bare.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'place-002' AND position($t$the site of the Genesis Protocol terraforming project.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$an entity that cannot be contained, negotiated with, or weaponized.$t$, $t$an entity that cannot be eliminated, negotiated with, or weaponized.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'crea-005' AND position($t$an entity that cannot be contained, negotiated with, or weaponized.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$Morneven Doctrine is explicit: Singularity-class entities are Existential Threats requiring Immediate Neutralization. All available resources, including tactical nuclear assets and Fracture-Point teams, are authorized for deployment. Theta's containment zone is maintained by a perpetual bombardment of counter-resonance fields at the cost of 12 Institute operatives per quarter. If containment fails,$t$, $t$Morneven Doctrine rejects containment, and Theta is its single official exception. It has no known Fracture Point and cannot currently be destroyed, so the standing order is to hold it where it is until a method is found. All available resources are authorized for that purpose. A perpetual bombardment of counter-resonance fields keeps the void from growing, watched from twelve posts that change crews every quarter. If the field fails,$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'crea-005' AND position($t$Morneven Doctrine is explicit: Singularity-class entities are Existential Threats requiring Immediate Neutralization. All available resources, including tactical nuclear assets and Fracture-Point teams, are authorized for deployment. Theta's containment zone is maintained by a perpetual bombardment of counter-resonance fields at the cost of 12 Institute operatives per quarter. If containment fails,$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$We study the enemy solely to perfect the kill.$t$, $t$We study the enemy solely to perfect the kill.

 -  THE THETA EXCEPTION - 
There is one exception, and the Board has never allowed a second. Annihilation Pattern Theta, in Forbidden Sector 7, has no known Fracture Point and cannot currently be eliminated. It is held in place by a perpetual counter-resonance field while the search for a method goes on. The exception is reviewed at every Charter audit. It applies to Theta alone and may not be cited for any other entity.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-004' AND position($t$We study the enemy solely to perfect the kill.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$Specialist field team only; containment doctrine in force.$t$, $t$Specialist field team only; elimination doctrine in force.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-001' AND position($t$Specialist field team only; containment doctrine in force.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$bonded to mutated locust biomass during the Final Resonance.$t$, $t$bonded to mutated locust biomass in the Reclamation years, when shrines raised after the Pact of Sharing were overrun between 2 and 14 YAR.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'crea-002' AND position($t$bonded to mutated locust biomass during the Final Resonance.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$fused with decayed Jewerlian machinery.$t$, $t$fused with Jewerlian machinery abandoned in the Reclamation years, between 2 and 14 YAR.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'crea-004' AND position($t$fused with decayed Jewerlian machinery.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$The Pact of Sharing was negotiated within the first season of contact:$t$, $t$The Pact of Sharing was agreed in 2 YAR, within the first season of contact:$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-002' AND position($t$The Pact of Sharing was negotiated within the first season of contact:$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$that pre-dates Morneven by decades and which$t$, $t$that preceded the Institute by three years and which$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-002' AND position($t$that pre-dates Morneven by decades and which$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "shortDesc" = replace("shortDesc", $t$Drafting and ratification of the Morneven Charter - the formal birth of the Institute.$t$, $t$The Charter formalized the permanent structure of the Institute founded in 5 YAR.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-004' AND position($t$Drafting and ratification of the Morneven Charter - the formal birth of the Institute.$t$ IN "shortDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$It established Morneven as a permanent observation, neutralization, and remembrance body, named$t$, $t$It confirmed the permanent mandate of Morneven Institute, active since 5 YAR, as an observation, neutralization, and remembrance body, named$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-004' AND position($t$It established Morneven as a permanent observation, neutralization, and remembrance body, named$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$in the Archive Corps vault at Morneven Central.$t$, $t$in the Archive Corps vault at Morneven Central, on Lirang Isle.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-004' AND position($t$in the Archive Corps vault at Morneven Central.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$Sola was simply want fried chicken.$t$, $t$Sola simply wanted fried chicken.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-005' AND position($t$Sola was simply want fried chicken.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$The Violet Veil is the standing resonance net that maintains the perimeter around the modern settled territories.$t$, $t$The Violet Veil is the standing resonance net that maintains the perimeter around the modern settled territories. The Veil Comm Mesh rides on the same net and carries messages along it.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-006' AND position($t$The Violet Veil is the standing resonance net that maintains the perimeter around the modern settled territories.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "shortDesc" = replace("shortDesc", $t$came to bea -$t$, $t$came to be -$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-006' AND position($t$came to bea -$t$ IN "shortDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$PART V · THE FOUNDING OF MORNEVEN$t$, $t$PART V · THE MORNEVEN CHARTER$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-006' AND position($t$PART V · THE FOUNDING OF MORNEVEN$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$In the quiet years that followed, the survivors and the Jewerlians together drafted a charter to ensure the lessons of the Fall would never be forgotten. The Institute was named Morneven - for the violet dusk that follows every dawn - and was given a single, permanent mandate: to observe, to neutralize, and to remember.$t$, $t$Three years after the Pact of Sharing, in 5 YAR, survivors and Jewerlians founded the Institute. They called it Morneven for the violet dusk that follows every dawn. In 16 YAR, two years after victory, their Charter confirmed its permanent mandate: to observe, to neutralize, and to remember.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-006' AND position($t$In the quiet years that followed, the survivors and the Jewerlians together drafted a charter to ensure the lessons of the Fall would never be forgotten. The Institute was named Morneven - for the violet dusk that follows every dawn - and was given a single, permanent mandate: to observe, to neutralize, and to remember.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "shortDesc" = replace("shortDesc", $t$The L0–L6 access$t$, $t$The L0–L7 access$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-005' AND position($t$The L0–L6 access$t$ IN "shortDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$to L6 (highest, executive sovereign).$t$, $t$to L7 (highest, full authority across every track).$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-005' AND position($t$to L6 (highest, executive sovereign).$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$four parallel career tracks, each with its own L0–L6 ladder:$t$, $t$four parallel career tracks, each with its own ladder from L0 to L6. L7 stands above the tracks and belongs to none of them:$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'other-005' AND position($t$four parallel career tracks, each with its own L0–L6 ladder:$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$canteens, supply counters, and civilian exchange desks.$t$, $t$canteens, supply counters, and civilian exchange desks. Prices are written KR in daily life. Exchange boards and ledgers use the code KRM for the same unit.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'b26bc2c9-99a2-46b2-ba79-46e1d0a7839a' AND position($t$canteens, supply counters, and civilian exchange desks.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$The Violet Veil is the Institute's primary low-bandwidth communications backbone outside the Citadel grid. It piggybacks on$t$, $t$The Violet Veil Comm Mesh is the Institute's primary low-bandwidth communications backbone outside the headquarters grid. It rides on the Violet Veil, the protective net around the settled territories, and piggybacks on$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'tech-007' AND position($t$The Violet Veil is the Institute's primary low-bandwidth communications backbone outside the Citadel grid. It piggybacks on$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "name" = replace("name", $t$Amethys Frame$t$, $t$Tidewright Frame$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'tech-019' AND position($t$Amethys Frame$t$ IN "name") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$The Amethys Frame is a modular$t$, $t$The Tidewright Frame is a modular$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'tech-019' AND position($t$The Amethys Frame is a modular$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$The frame is named after the violet sheen of its primary plating, which is grown from cultured ametys-grade alloy.$t$, $t$A tidewright is the person who mends boats between one tide and the next. The primary plating has a violet sheen and is grown from cultured ametys-grade alloy.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'tech-019' AND position($t$The frame is named after the violet sheen of its primary plating, which is grown from cultured ametys-grade alloy.$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$The Amethys Frame is currently$t$, $t$The Tidewright Frame is currently$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'tech-019' AND position($t$The Amethys Frame is currently$t$ IN "fullDesc") > 0;

UPDATE "LoreItem" SET "fullDesc" = replace("fullDesc", $t$at the Coral Reach forward depot$t$, $t$at the Coral Reach forward depot, on the outer reef of Saltspire Haven,$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'tech-019' AND position($t$at the Coral Reach forward depot$t$ IN "fullDesc") > 0;

UPDATE "EntityDoc" SET "caption" = $t$Tidewright Frame plating sample$t$ WHERE "entityId" = 'tech-019' AND "caption" = $t$Amethys Frame plating sample$t$;

-- 2. Dates and consequences

UPDATE "LoreItem" SET "metadata" = "metadata" || $t${"dateLabel": "2–7 YAR · Pact of Sharing in 2 YAR"}$t$::jsonb, "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-002' AND "metadata" IS NOT NULL;

UPDATE "LoreItem" SET "metadata" = "metadata" || $t${"dateLabel": "16 Halwen, 14 YAR · Single-day decisive engagement", "era": "Reclamation"}$t$::jsonb, "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-003' AND "metadata" IS NOT NULL;

UPDATE "LoreItem" SET "metadata" = "metadata" || $t${"dateLabel": "12 Serrin, 16 YAR · Spring quarter"}$t$::jsonb, "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-004' AND "metadata" IS NOT NULL;

UPDATE "LoreItem" SET "metadata" = "metadata" || $t${"dateLabel": "16 Halwen · Anniversary of the War of Light"}$t$::jsonb, "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-009' AND "metadata" IS NOT NULL;

UPDATE "LoreItem" SET "metadata" = replace("metadata"::text, $t$Eventual founding of Morneven (see The Founding Charter)$t$, $t$Morneven Institute founded in 5 YAR, three years after the Pact$t$)::jsonb, "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'evt-002' AND position($t$Eventual founding of Morneven (see The Founding Charter)$t$ IN "metadata"::text) > 0;

UPDATE "LoreItem" SET "metadata" = replace("metadata"::text, $t$in and around the Coral Reach.$t$, $t$in and around the Coral Reach, the outer reef of Saltspire Haven.$t$)::jsonb, "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'char-011' AND position($t$in and around the Coral Reach.$t$ IN "metadata"::text) > 0;

-- Contributions happen inside the story, so they are dated in YAR.
UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{contributions}', (
  SELECT jsonb_agg(CASE WHEN e->>'id' = 'ctr-019' AND e->>'date' = '2025-09-14' THEN e || '{"date": "63 YAR"}' ELSE e END ORDER BY n)
  FROM jsonb_array_elements("metadata"->'contributions') WITH ORDINALITY AS t(e, n)
)), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'char-012' AND "metadata"->'contributions' @> '[{"id": "ctr-019", "date": "2025-09-14"}]';

UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{contributions}', (
  SELECT jsonb_agg(CASE WHEN e->>'id' = 'ctr-020' AND e->>'date' = '2026-02-03' THEN e || '{"date": "64 YAR"}' ELSE e END ORDER BY n)
  FROM jsonb_array_elements("metadata"->'contributions') WITH ORDINALITY AS t(e, n)
)), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'char-012' AND "metadata"->'contributions' @> '[{"id": "ctr-020", "date": "2026-02-03"}]';

UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{contributions}', (
  SELECT jsonb_agg(CASE WHEN e->>'id' = 'ctr-021' AND e->>'date' = '2025-12-08' THEN e || '{"date": "63 YAR"}' ELSE e END ORDER BY n)
  FROM jsonb_array_elements("metadata"->'contributions') WITH ORDINALITY AS t(e, n)
)), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'char-013' AND "metadata"->'contributions' @> '[{"id": "ctr-021", "date": "2025-12-08"}]';

UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{contributions}', (
  SELECT jsonb_agg(CASE WHEN e->>'id' = 'ctr-022' AND e->>'date' = '2026-03-17' THEN e || '{"date": "64 YAR"}' ELSE e END ORDER BY n)
  FROM jsonb_array_elements("metadata"->'contributions') WITH ORDINALITY AS t(e, n)
)), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'char-013' AND "metadata"->'contributions' @> '[{"id": "ctr-022", "date": "2026-03-17"}]';

-- 3. Elynra Moonveil: human in every line of her page

UPDATE "LoreItem" SET
  "shortDesc" = $t$Director of Morneven Institute. A Human leader who holds three peoples to one table.$t$,
  "fullDesc" = $t$Elynra Moonveil is the current Director of Morneven Institute and one of the most influential Humans of her generation. She did not found the Institute and corrects anyone who says so. Ameth held the first seat and gave it up; others held it after her. Elynra describes her own work as keeping a promise somebody else made well.

That promise is the Pact of Sharing. Her Institute is run on the belief that Jewerlians, Humans and Demi-humans can want different things and still share a roof, provided someone listens long enough to find out what the things are. Delegations have learned to eat before they meet her. She will not end a session because it has gone on too long, only because it is finished.

She came to the office through research. Her command of crystal resonance is unmatched among Humans, and she still oversees the most sensitive projects herself, usually early in the morning, before the building knows she is in it. Engineers find small corrections in the margins of their work, in green, with a question mark even when there is no question.

On the subject of Sola she is on record once. New personnel had asked why a being of that profile may wander the Institute unsupervised. Her answer has never been amended: "She was here before we were. The Institute is a guest in her hallway."$t$,
  "metadata" = "metadata" || jsonb_build_object(
    'race', 'Human',
    'contributions', $t$[{"id": "ctr-026", "date": "Ongoing", "title": "Green Margin Reviews", "description": "Personally reviews every resonance project above standard risk before its first test."}]$t$::jsonb,
    'anecdotes', coalesce("metadata"->'anecdotes', '[]'::jsonb) || $t$[{"id": "anecdote-char-002-04", "title": "The Shorter Speech", "body": "For her first address to the annual assembly, the Executive office prepared a speech of forty minutes. Elynra read the first line, folded the paper and asked the hall what was not working. The session lasted five hours. The minutes list sixty-two items, of which the ninth was a squeaking door in the east corridor. She had it oiled before the assembly closed, and reported it as the first item resolved."}]$t$::jsonb
  ),
  "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'char-002' AND "metadata" IS NOT NULL AND "shortDesc" = $t$Director of Morneven Institute. A Jewerlian leader guiding cross-species cooperation.$t$;

-- 4. Record details. The director is Elynra Moonveil. On some entries every value sat one
-- field too far along: the project name was stored as the start date.

UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{meta,approvedBy}', '"Director Moonveil"'), "updatedAt" = CURRENT_TIMESTAMP
WHERE "metadata" #>> '{meta,approvedBy}' = 'Director Morneven';

UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{meta,creator}', '"Director Moonveil"'), "updatedAt" = CURRENT_TIMESTAMP
WHERE "metadata" #>> '{meta,creator}' = 'Director Morneven';

UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{meta,designer}', '"Director Moonveil"'), "updatedAt" = CURRENT_TIMESTAMP
WHERE "metadata" #>> '{meta,designer}' = 'Director Morneven';

UPDATE "Project" SET "meta" = jsonb_set("meta", '{approvedBy}', '"Director Moonveil"'), "updatedAt" = CURRENT_TIMESTAMP
WHERE "meta" #>> '{approvedBy}' = 'Director Morneven';

UPDATE "Project" SET "meta" = jsonb_set("meta", '{creator}', '"Director Moonveil"'), "updatedAt" = CURRENT_TIMESTAMP
WHERE "meta" #>> '{creator}' = 'Director Morneven';

UPDATE "Project" SET "meta" = jsonb_set("meta", '{designer}', '"Director Moonveil"'), "updatedAt" = CURRENT_TIMESTAMP
WHERE "meta" #>> '{designer}' = 'Director Morneven';

UPDATE "LoreItem" SET "metadata" = jsonb_set("metadata", '{meta}', "metadata"->'meta' || jsonb_build_object(
  'projectName', "metadata"#>'{meta,startedAt}',
  'startedAt', "metadata"#>'{meta,completedAt}',
  'completedAt', "metadata"#>'{meta,approvedAt}'
)), "updatedAt" = CURRENT_TIMESTAMP
WHERE "metadata"#>>'{meta,startedAt}' !~ '^[0-9]{4}-' AND "metadata"#>>'{meta,startedAt}' <> ''
  AND "metadata"#>>'{meta,completedAt}' ~ '^[0-9]{4}-' AND "metadata"#>>'{meta,approvedAt}' ~ '^[0-9]{4}-';

UPDATE "LoreItem" AS l SET "metadata" = jsonb_set(l."metadata", '{meta}', l."metadata"->'meta' || v.patch), "updatedAt" = CURRENT_TIMESTAMP
FROM (VALUES
  ('place-003', $t${"projectName": "Atlas of Gemora"}$t$::jsonb),
  ('place-004', $t${"projectName": "Sector 7 Sustainment File"}$t$::jsonb),
  ('char-007', $t${"projectName": "Core Figures Register"}$t$::jsonb),
  ('char-012', $t${"projectName": "Personnel Files"}$t$::jsonb),
  ('tech-009', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-010', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-011', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-012', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-013', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-014', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-015', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-016', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-017', $t${"projectName": "ECLIPSE Systems Integration"}$t$::jsonb),
  ('tech-002', $t${"projectName": "Field Sidearm Program"}$t$::jsonb),
  ('tech-003', $t${"projectName": "Voidborn Watch"}$t$::jsonb),
  ('tech-004', $t${"projectName": "Solar's Lens"}$t$::jsonb),
  ('tech-005', $t${"projectName": "Stellar Pass Charter"}$t$::jsonb),
  ('tech-018', $t${"projectName": "Stellar Pass Charter"}$t$::jsonb),
  ('tech-007', $t${"projectName": "Echo Relay Network"}$t$::jsonb),
  ('tech-008', $t${"projectName": "Fracture-Point Research"}$t$::jsonb),
  ('tech-019', $t${"projectName": "Tidewright Frame"}$t$::jsonb)
) AS v(id, patch)
WHERE l."id" = v.id AND jsonb_typeof(l."metadata"->'meta') = 'object';

-- 5. Notes for each entry, where it still has the shared ones

UPDATE "LoreItem" AS l SET "metadata" = l."metadata" || jsonb_build_object('fieldNotes', v.field_notes, 'observations', v.observations), "updatedAt" = CURRENT_TIMESTAMP
FROM (VALUES
  ('place-001', $t$[{"id": "fn-place-001-01", "title": "Wind in the Spire", "body": "The Spire of Echoes hums a half tone lower before snow. The foundry crews noticed first and now bring in the washing by it. Communications has asked them to write down the hours."}]$t$::jsonb,
    $t$[{"id": "ob-place-001-01", "title": "Mirrorwings at Shift Change", "body": "Mirrorwings leave the roof gardens a few minutes before every shift bell, never after. Nobody has found out what they are listening to. The guards set their watches by the birds."}]$t$::jsonb),
  ('place-002', $t$[{"id": "fn-place-002-01", "title": "Footprints That Stay", "body": "Crystal soil does not fill in again. Our tracks from last season were still sharp enough to read, including the place where someone had stopped to retie a boot."}]$t$::jsonb,
    $t$[{"id": "ob-place-002-01", "title": "A Pulse Underfoot", "body": "The ground gives a faint double beat near the deposits, strongest at noon. Extraction crews take their breaks away from it. They say it makes the tea ripple."}]$t$::jsonb),
  ('place-003', $t$[{"id": "fn-place-003-01", "title": "Reading Without a Lamp", "body": "The trees gave enough light after midnight to finish this page. An elder asked me to thank them. I felt foolish for about a minute, and then I did it."}]$t$::jsonb,
    $t$[{"id": "ob-place-003-01", "title": "The Outpost Keeps to the Edge", "body": "The research hut has not moved one step closer to the old trees in all its years. The elders have never mentioned it. They did send over a second chair."}]$t$::jsonb),
  ('place-004', $t$[{"id": "fn-place-004-01", "title": "The Sound of the Perimeter", "body": "The field has a note that never changes. New crews stop hearing it after two days. The older posts say to report the day you start hearing it again."}]$t$::jsonb,
    $t$[{"id": "ob-place-004-01", "title": "Nothing Grows Toward It", "body": "Grass outside the outer ring leans away from the center on all sides, whatever the wind is doing. The line where it starts to lean has not moved since the last survey."}]$t$::jsonb),
  ('place-005', $t$[{"id": "fn-place-005-01", "title": "Days Since Last Visit", "body": "The board said four this morning. By the time I had finished writing that down it said zero, and one crate had been closed again very neatly."}]$t$::jsonb,
    $t$[{"id": "ob-place-005-01", "title": "Quiet Aisles", "body": "Staff lower their voices in Aisle Nine without being told to. It is where the reserve stock is kept. The Bay has never published which aisle it is, and I have now made a mistake."}]$t$::jsonb),
  ('place-006', $t$[{"id": "fn-place-006-01", "title": "Condition of Frame Four", "body": "Left shoulder open at end of shift. Found closed in the morning, torqued correctly, with a drawing of a fish on the inspection tag. Signed off."}]$t$::jsonb,
    $t$[{"id": "ob-place-006-01", "title": "The Rule About Power", "body": "Every frame on the floor had its power lead pulled and hung on a hook, in plain sight, tagged twice. It is the only shop I have visited where nobody rolls their eyes at the safety rule."}]$t$::jsonb),
  ('place-007', $t$[{"id": "fn-place-007-01", "title": "Seen from the Ground", "body": "On clear nights the Anchor is the one light overhead that does not move. Ferry crews steer by it, although no chart tells them to."}]$t$::jsonb,
    $t$[{"id": "ob-place-007-01", "title": "Unscheduled Tidiness", "body": "The maintenance log lists a tool left in the wrong bay and returned to the right one eleven hours later. No system claimed the work. The entry was closed as weather."}]$t$::jsonb),
  ('char-002', $t$[{"id": "fn-char-002-01", "title": "Before the Building Wakes", "body": "Light under the resonance lab door at a quarter to five. By six there were green pencil marks on three drawings and a question mark beside a sum that was already correct."}]$t$::jsonb,
    $t$[{"id": "ob-char-002-01", "title": "On Interruptions", "body": "She let a courier finish a sentence that had gone on for some time. The answer turned out to be in the last four words. Nobody else at the table had waited for them."}]$t$::jsonb),
  ('char-005', $t$[{"id": "fn-char-005-01", "title": "Route Taken, One Afternoon", "body": "Pantry, Bay 11, roof, Pantry, a reactor housing, Pantry. The reactor housing was a nap. Nobody was asked to move and everyone did."}]$t$::jsonb,
    $t$[{"id": "ob-char-005-01", "title": "The Offered Seat", "body": "A first-week clerk offered her the good chair, as the manual advises. She sat on the floor beside it and put her box on the chair."}]$t$::jsonb),
  ('char-006', $t$[{"id": "fn-char-006-01", "title": "Drill Ground, Early", "body": "She stood at the fence through two hours of practice and said one word at the end. The instructor wrote it on the board. It was \"Again\", and it was kindly meant."}]$t$::jsonb,
    $t$[{"id": "ob-char-006-01", "title": "Small Stones", "body": "There is a row of pebbles on the fence post where she usually stands, sorted by color. The recruits have started adding to it. She moves the wrong ones without comment."}]$t$::jsonb),
  ('char-007', $t$[{"id": "fn-char-007-01", "title": "A Simple Question", "body": "I asked which way the library was. I have six pages of notes and I now understand the library. I still had to ask someone else for the way."}]$t$::jsonb,
    $t$[{"id": "ob-char-007-01", "title": "The Empty Chair", "body": "The first president's chair is kept in a side room. She uses it as a step to reach the higher shelves."}]$t$::jsonb),
  ('char-008', $t$[{"id": "fn-char-008-01", "title": "Ball Games in the Chamber", "body": "A ball rolled up to the altar and stopped in the air at knee height, where a small child could reach it. The game went on. Diana had not opened her eyes."}]$t$::jsonb,
    $t$[{"id": "ob-char-008-01", "title": "The Hour She Looked", "body": "Her eyes were open for eleven seconds. I followed her gaze to a moth on the third pillar. We both looked at it."}]$t$::jsonb),
  ('char-009', $t$[{"id": "fn-char-009-01", "title": "Forms of Address", "body": "I said \"excuse me\" and was ignored. I said \"excuse me, Lady Sora\" and was given directions, a biscuit and some advice about my collar."}]$t$::jsonb,
    $t$[{"id": "ob-char-009-01", "title": "Two Sets of Footsteps", "body": "You can tell the twins apart in a corridor by sound. One set runs. The other set arrives at the same time."}]$t$::jsonb),
  ('char-010', $t$[{"id": "fn-char-010-01", "title": "A Bracket, Mended", "body": "She held the broken piece between two fingers and talked about lunch. When she put it down it was whole. She asked whether the seam bothered me. I could not find it."}]$t$::jsonb,
    $t$[{"id": "ob-char-010-01", "title": "Warm Hands", "body": "Tools she has used stay warm for some time afterward. The night crew keep one spanner on the shelf nearest the door for exactly that reason."}]$t$::jsonb),
  ('char-011', $t$[{"id": "fn-char-011-01", "title": "Tide Table, Annotated", "body": "The supply boat logged a calm channel through a rough sea, one boat wide, for nineteen minutes. The crew sent their thanks over the side in the usual way. Fish were included."}]$t$::jsonb,
    $t$[{"id": "ob-char-011-01", "title": "The Listening Coast", "body": "When she sings the reef goes still first, and then the gulls. Nobody on shore spoke for some time after she had stopped. One man had forgotten he was holding a rope."}]$t$::jsonb),
  ('char-012', $t$[{"id": "fn-char-012-01", "title": "A Faster Way to Do It", "body": "He explained to me, during the silence, how the silence could be shortened. He was right about the figures. We started the silence again."}]$t$::jsonb,
    $t$[{"id": "ob-char-012-01", "title": "Clipboard Census", "body": "He carries three clipboards. Two are for work in progress. The third lists rooms where he has been asked to come back later."}]$t$::jsonb),
  ('char-013', $t$[{"id": "fn-char-013-01", "title": "The Neutral Table", "body": "She measured the table before the delegations came in and had it turned a little, so that nobody would sit with their back to a door. Neither side noticed. Both sat down sooner than usual."}]$t$::jsonb,
    $t$[{"id": "ob-char-013-01", "title": "How a Meeting Ends", "body": "She writes down what was agreed in the words of the person who found it hardest to agree. They sign faster that way, and they come back."}]$t$::jsonb),
  ('crea-001', $t$[{"id": "fn-crea-001-01", "title": "Not a Pool", "body": "Dusk, forty paces. I knew it was not water and I was still thirsty. We went back the way we had come, and nobody turned around first."}]$t$::jsonb,
    $t$[{"id": "ob-crea-001-01", "title": "The Watching Distance", "body": "It kept the same distance from us for an hour. When we halted, it lay down. It appears to be quite as patient as the manual asks us to be."}]$t$::jsonb),
  ('crea-002', $t$[{"id": "fn-crea-002-01", "title": "The Voice in the Drain", "body": "It used my sister's voice and got her laugh wrong. My sister laughs on the way in. I am writing that here because the next team will need something to check against."}]$t$::jsonb,
    $t$[{"id": "ob-crea-002-01", "title": "When the Voices Stop", "body": "The ruin went silent all at once as we changed frequency. In my experience silence is the part to run from. We left the lamps behind."}]$t$::jsonb),
  ('crea-003', $t$[{"id": "fn-crea-003-01", "title": "Loading Order", "body": "This one will carry four baskets, or three and a child. It decides which. The handler says that arguing is allowed but does not help."}]$t$::jsonb,
    $t$[{"id": "ob-crea-003-01", "title": "Cleaner Air Behind It", "body": "Dust readings fell by a third in the shed after a Drifter slept there. The crew has begun leaving the door open for it and calling this ventilation."}]$t$::jsonb),
  ('crea-004', $t$[{"id": "fn-crea-004-01", "title": "Resting Pulse", "body": "The Vessel gives a slow pulse, a little under one a minute. It quickened when we carried in the lamps and settled again when we sat down."}]$t$::jsonb,
    $t$[{"id": "ob-crea-004-01", "title": "The Old Workshop", "body": "It had grown around a bench, with somebody's tools still laid out in order. The team catalogued the tools first. That was not in the plan and nobody minded."}]$t$::jsonb),
  ('crea-005', $t$[{"id": "fn-crea-005-01", "title": "Through the Long Glass", "body": "From the approved distance it looks like a place where the picture has been cut out. The eye keeps trying to fill it in. We take turns so that nobody looks for longer than a minute."}]$t$::jsonb,
    $t$[{"id": "ob-crea-005-01", "title": "The Edge Held", "body": "The corona touched the same marker stone as last quarter and went no further. Twelve names were signed out and twelve new ones signed in. The stone has been given a coat of white paint."}]$t$::jsonb),
  ('crea-006', $t$[{"id": "fn-crea-006-01", "title": "Dust in a Jar", "body": "Labeled, weighed, sealed. It still glows a little if the room is dark. The clerk who shelves them says good night when she turns off the lamp."}]$t$::jsonb,
    $t$[{"id": "ob-crea-006-01", "title": "Birds Came Back", "body": "Larks were nesting in the scorched ring around the marker. File closed, as the protocol says. I added the larks in pencil."}]$t$::jsonb),
  ('crea-007', $t$[{"id": "fn-crea-007-01", "title": "Forty-One Returns", "body": "The sonar gave forty-one whales in a line. There was one of it. The pilot turned the set off, and we went by the smell of cold water until it had passed."}]$t$::jsonb,
    $t$[{"id": "ob-crea-007-01", "title": "It Changed Course", "body": "It bore a few degrees away from the hospital boat and then came back to its line. The captain has asked us not to make too much of this. We are not making too much of it."}]$t$::jsonb),
  ('crea-008', $t$[{"id": "fn-crea-008-01", "title": "Third Question", "body": "It had the walk exactly right, even the bad knee. It stood at the third question for as long as a person would, and then a little longer. That was how we knew."}]$t$::jsonb,
    $t$[{"id": "ob-crea-008-01", "title": "What It Leaves Behind", "body": "There were footprints up to the gate in a dead man's stride. We told his family only that he had not been forgotten out there."}]$t$::jsonb),
  ('crea-009', $t$[{"id": "fn-crea-009-01", "title": "Hoods On, Lamps Off", "body": "The bloom came through at ten and took most of an hour. The switch house was sealed in time. Two mechanics stayed out to watch and have been sneezing gold since."}]$t$::jsonb,
    $t$[{"id": "ob-crea-009-01", "title": "After the Bloom", "body": "Crystal growth on the north fence was brittle enough in the morning to brush off with a broom. We used the broom."}]$t$::jsonb),
  ('crea-010', $t$[{"id": "fn-crea-010-01", "title": "Finding the Edge of the Beam", "body": "The cloth dried at eleven paces and stayed wet at twelve. We put a stake at fifteen, painted it red, and had lunch at thirty."}]$t$::jsonb,
    $t$[{"id": "ob-crea-010-01", "title": "Slow Growth", "body": "Height gained since the last visit: the width of a thumb. The herder's grandmother remembers it as something she could step over."}]$t$::jsonb),
  ('evt-001', $t$[{"id": "fn-evt-001-01", "title": "The Clock at Thirty-Six Hours", "body": "The donated wall clock stopped during the event and was never repaired. Visitors ask for the exact time it shows. We ask them to look for themselves and then sit down for a moment."}]$t$::jsonb,
    $t$[{"id": "ob-evt-001-01", "title": "What People Ask First", "body": "New personnel ask how many were lost. The children who tour the archive ask what color the sky was before. We keep a painted card for them. It is blue."}]$t$::jsonb),
  ('evt-002', $t$[{"id": "fn-evt-002-01", "title": "Three Accounts of One Evening", "body": "Witnesses agree on the light and the silence. They disagree about who spoke first. One says it was a child, who asked if they were cold. We have kept all three."}]$t$::jsonb,
    $t$[{"id": "ob-evt-002-01", "title": "The Unsigned Agreement", "body": "A school group asked to see the Pact. There is nothing to see. The guide explained this and opened a window instead, and the class listened to two peoples arguing over fish prices in the yard."}]$t$::jsonb),
  ('evt-003', $t$[{"id": "fn-evt-003-01", "title": "Voices from the Line", "body": "The recording is mostly wind and counting. Near the end someone says \"the line will hold\" in the tone of a person checking a kettle. The speaker has never been identified."}]$t$::jsonb,
    $t$[{"id": "ob-evt-003-01", "title": "Where the Grass Is Even", "body": "Farmers near the old western flank plough around one straight strip. No rule asks for it. Each family gives a different reason and the strip is the same width in every field."}]$t$::jsonb),
  ('evt-004', $t$[{"id": "fn-evt-004-01", "title": "Ink and Weather", "body": "The third page is water-stained. The minutes say that the roof leaked, that nobody moved, and that the bucket was entered as present."}]$t$::jsonb,
    $t$[{"id": "ob-evt-004-01", "title": "The Margin of Page Two", "body": "One clause is written in two hands, a few words from each. Restorers can tell where the pen was passed. There is no correction anywhere in it."}]$t$::jsonb),
  ('evt-005', $t$[{"id": "fn-evt-005-01", "title": "Shelter Count, Day Two", "body": "Everyone accounted for. Morale fair. A rumor about chicken reached the shelter at noon and was not believed until the order came to go home."}]$t$::jsonb,
    $t$[{"id": "ob-evt-005-01", "title": "The Empty Box", "body": "The box is on a shelf in the Bay behind glass. The label says only \"check it\". New carriers are taken to see it on their first morning."}]$t$::jsonb),
  ('evt-006', $t$[{"id": "fn-evt-006-01", "title": "Hand-Over, Quarter Past Six", "body": "Mechanics took the net and Field took the hill. For four minutes there was nothing between us and the dark except people. Then the light on the panel came back."}]$t$::jsonb,
    $t$[{"id": "ob-evt-006-01", "title": "Radios Up First", "body": "The Mesh returned a moment before the net did. An operator at a far station sent \"still here?\" and got nineteen answers."}]$t$::jsonb),
  ('evt-007', $t$[{"id": "fn-evt-007-01", "title": "Submissions Received", "body": "Four hundred and six this year. One came on the back of a seed packet and is the best description of a frost we have."}]$t$::jsonb,
    $t$[{"id": "ob-evt-007-01", "title": "The Upper Balcony", "body": "She stayed for the entire recital and did not fidget once. At the part about falling stars she was mouthing the words, slightly ahead of the reader."}]$t$::jsonb),
  ('evt-008', $t$[{"id": "fn-evt-008-01", "title": "Drill Scored, West Hall", "body": "Time to shelter was good. Boxes retained: all but one, which was found empty. The carrier says it was like that. The scorer has heard this before."}]$t$::jsonb,
    $t$[{"id": "ob-evt-008-01", "title": "Practice Shows", "body": "The youngest children walked, held hands and counted themselves without being asked. The adults behind them stopped running."}]$t$::jsonb),
  ('evt-009', $t$[{"id": "fn-evt-009-01", "title": "One Minute at Fourteen Hundred", "body": "The foundry stopped, then the pumps. You could hear flags. A baby in the third row was the only one to speak, and people smiled with their eyes shut."}]$t$::jsonb,
    $t$[{"id": "ob-evt-009-01", "title": "The Banner Question", "body": "Logistics considered a new banner again this year. The stitched outline was let out by one thread and put back on the pole."}]$t$::jsonb),
  ('evt-010', $t$[{"id": "fn-evt-010-01", "title": "Seventeen Marks on a Fence", "body": "A sentry had cut a notch for each light and an arrow for its turn. All seventeen arrows point the same way. The fence rail is in the archive now."}]$t$::jsonb,
    $t$[{"id": "ob-evt-010-01", "title": "The Phrase", "body": "\"Do not feed the lattice\" is painted over the range door. Someone has added \"or the goat\" underneath. The goat belongs to the range and has gained weight."}]$t$::jsonb),
  ('evt-011', $t$[{"id": "fn-evt-011-01", "title": "Badge Table, End of Quarter", "body": "Six badges, six handshakes, nine minutes. The night guard outranked everyone else on her shift and so did the honors, with her keys still in her other hand."}]$t$::jsonb,
    $t$[{"id": "ob-evt-011-01", "title": "The Night Before", "body": "Most of them say they will skip parts of the recital. In the hall nobody does. The last line was read by a cook who had asked if it was all right to stand."}]$t$::jsonb),
  ('evt-012', $t$[{"id": "fn-evt-012-01", "title": "Item One, as Always", "body": "The invitation went to the Jewerlian council and came back unopened with a pressed flower. The clerk filed it with the others. The folder smells of several springs."}]$t$::jsonb,
    $t$[{"id": "ob-evt-012-01", "title": "Eleven Days of Reading", "body": "The Board reads the Charter aloud in turns. By the third day they stop using titles. The chair says this is the actual purpose of the audit."}]$t$::jsonb),
  ('other-001', $t$[{"id": "fn-other-001-01", "title": "Numbers on a Door", "body": "A farmer had painted \"DL-2\" on his goat shed. The rating was unofficial. After ten minutes with the goats we agreed that it was fair."}]$t$::jsonb,
    $t$[{"id": "ob-other-001-01", "title": "Quarterly Review Table", "body": "Most of the argument is about threes. Everyone knows a one and a five when they see it. A three is where somebody has to decide who goes with whom."}]$t$::jsonb),
  ('other-002', $t$[{"id": "fn-other-002-01", "title": "Sorting Exercise", "body": "Trainees put twenty cards into six boxes. The good ones are quick. The very good ones hold back one card and ask when it was last seen."}]$t$::jsonb,
    $t$[{"id": "ob-other-002-01", "title": "Cards That Moved", "body": "Nine files changed class in the last review. In seven of them the entity had not changed. We had simply watched it for longer."}]$t$::jsonb),
  ('other-003', $t$[{"id": "fn-other-003-01", "title": "Dawn, Measured", "body": "The violet arrived two minutes early at the ridge and lasted nine. The instrument agrees. The instrument does not mention that everyone put down their cups."}]$t$::jsonb,
    $t$[{"id": "ob-other-003-01", "title": "Dust on the Sill", "body": "The sill collects a grey film that is violet if you tilt it. The cleaner sweeps it into an envelope and leaves it on my desk, dated."}]$t$::jsonb),
  ('other-004', $t$[{"id": "fn-other-004-01", "title": "The Question at the Back", "body": "Each year a trainee asks whether we have to destroy all of them. The instructor turns to the page on Mossback Drifters and has them read it aloud."}]$t$::jsonb,
    $t$[{"id": "ob-other-004-01", "title": "One Exception, Underlined", "body": "In every copy I have handled the paragraph on Theta is the most worn. People do not come to it for the answer. They come to be sure it is still written down."}]$t$::jsonb),
  ('other-005', $t$[{"id": "fn-other-005-01", "title": "Wrong Door", "body": "An L6 waited outside a storeroom because the L1 on duty had not finished the count. The log records this without comment, which is how it should be."}]$t$::jsonb,
    $t$[{"id": "ob-other-005-01", "title": "Badges at Lunch", "body": "Badges come off at the canteen door by custom. A visitor could not tell who had been in charge of whom. By the end of the soup neither could they."}]$t$::jsonb),
  ('other-006', $t$[{"id": "fn-other-006-01", "title": "Told, Not Read", "body": "The elder left out a line and three children supplied it together. She said that this is how you know a story is being kept."}]$t$::jsonb,
    $t$[{"id": "ob-other-006-01", "title": "The Quiet After Part Three", "body": "There is always a pause before the war. The hall stops coughing. It is the only silence in the building that nobody has had to ask for."}]$t$::jsonb),
  ('other-007', $t$[{"id": "fn-other-007-01", "title": "Conduct in a Corridor", "body": "She walked beside me for two floors and asked what was in the folder. I said tax tables. She said she was sorry to hear it, and I think she meant that."}]$t$::jsonb,
    $t$[{"id": "ob-other-007-01", "title": "Step, or Stumble", "body": "Observer reported a step forward and then corrected it to a trip over a cat. Alert was not raised. Both observer and cat have been commended for calm."}]$t$::jsonb),
  ('other-008', $t$[{"id": "fn-other-008-01", "title": "The Second Chair", "body": "The control room was built with one seat. Someone has brought in a second, smaller one, facing the window. The inventory lists it as \"for company\"."}]$t$::jsonb,
    $t$[{"id": "ob-other-008-01", "title": "Rumor, Answered Again", "body": "A visitor asked who had been sacrificed. The guide showed the record, which has no such name in it, and then a photograph of the operator asleep on a crate that same evening."}]$t$::jsonb),
  ('other-009', $t$[{"id": "fn-other-009-01", "title": "Queue at the Front Desk", "body": "Eleven registrations before noon. One applicant had written a lore entry on the form, in the space for \"reason\". It was good. It has been sent to the proper queue."}]$t$::jsonb,
    $t$[{"id": "ob-other-009-01", "title": "Returned with Notes", "body": "Drafts that come back with three clear notes are resubmitted within a week. Drafts that come back with none are not. Reviewers have been asked to write three."}]$t$::jsonb),
  ('tech-001', $t$[{"id": "fn-tech-001-01", "title": "The Note It Holds", "body": "At rest the drive sounds like a glass that someone has just stopped touching. The operator asked us to stop humming along. We had not known that we were."}]$t$::jsonb,
    $t$[{"id": "ob-tech-001-01", "title": "Empty Seat, Warm", "body": "Jewerlian operators rest for a full day after a harmonic test. Tea is left outside the door. The cup always comes back washed."}]$t$::jsonb),
  ('tech-002', $t$[{"id": "fn-tech-002-01", "title": "Two Hundred and Three", "body": "Rated for about two hundred shots. This one gave two hundred and three and then a small apologetic click. The grip is worn exactly where a thumb goes."}]$t$::jsonb,
    $t$[{"id": "ob-tech-002-01", "title": "Lowest Setting", "body": "Over half the Repeaters returned for service were last set to stun. The armorer keeps a tally on the wall and is quietly proud of it."}]$t$::jsonb),
  ('tech-003', $t$[{"id": "fn-tech-003-01", "title": "Swept at Midnight", "body": "One contact at the limit of range, moving away. The district was told to dim its lamps for an hour. They did it in four minutes, and somebody played an accordion in the dark."}]$t$::jsonb,
    $t$[{"id": "ob-tech-003-01", "title": "A Drift That Was Not", "body": "Unit nineteen reported a weak contact every evening at supper. It was the bakery oven. The scanner has been moved, and the bakery sends bread to the crew."}]$t$::jsonb),
  ('tech-004', $t$[{"id": "fn-tech-004-01", "title": "Polishing Day", "body": "Automated cleaning finished on time. No operator was present and none was needed. The report has a box for \"remarks\" that has been empty for fifty years."}]$t$::jsonb,
    $t$[{"id": "ob-tech-004-01", "title": "What It Is Not", "body": "Visitors look for a trigger. There is none. Staff have found it is easiest to hand them a magnifying glass and wait."}]$t$::jsonb),
  ('tech-005', $t$[{"id": "fn-tech-005-01", "title": "Presented at Gate Two", "body": "Pass shown upside down, with jam on it. Valid. The gate opened before I had finished reading, as it does."}]$t$::jsonb,
    $t$[{"id": "ob-tech-005-01", "title": "Doors She Does Not Use", "body": "She has clearance for every vault in the building and has opened perhaps four. She prefers windows. Facilities now leaves one on the latch."}]$t$::jsonb),
  ('tech-006', $t$[{"id": "fn-tech-006-01", "title": "Three Points, Paced Out", "body": "We drilled the triangle until we could set it in the dark. The rule is that nobody switches on until all three have said their own name out loud."}]$t$::jsonb,
    $t$[{"id": "ob-tech-006-01", "title": "Case Condition", "body": "The foam in the third emitter case is more worn than in the others. It is the one they carry back first."}]$t$::jsonb),
  ('tech-007', $t$[{"id": "fn-tech-007-01", "title": "Morning Floor", "body": "Signal rose with the light at every station from the coast to the tundra. The first message of the day was a weather reading. The second was a recipe."}]$t$::jsonb,
    $t$[{"id": "ob-tech-007-01", "title": "Room for a Few Words", "body": "Operators who learn on the Mesh write short letters all their lives. One wedding invitation in the file reads \"Spring. Bring a chair.\""}]$t$::jsonb),
  ('tech-008', $t$[{"id": "fn-tech-008-01", "title": "Heat on Glass", "body": "The map settled on the throat plate after nine seconds. The spotter had already pointed there. She was allowed to say so once."}]$t$::jsonb,
    $t$[{"id": "ob-tech-008-01", "title": "Battery Side Down", "body": "It reads two points high if set down on warm stone. This is now written on the case in three languages and one drawing of a lizard."}]$t$::jsonb),
  ('tech-009', $t$[{"id": "fn-tech-009-01", "title": "Bench Start, Cold Morning", "body": "The core came up even on the second try. The first was us. Frost melted off the hangar windows in the shape of a circle."}]$t$::jsonb,
    $t$[{"id": "ob-tech-009-01", "title": "Standing Near It", "body": "The hair on your arms leans toward the housing. Rho-7 has taped a line on the floor where this stops being interesting and starts being a reason to leave."}]$t$::jsonb),
  ('tech-010', $t$[{"id": "fn-tech-010-01", "title": "Printed in Flight", "body": "One panel replaced at altitude, still warm when we opened the bay. The grain runs the wrong way and it is stronger than the original. We have left it in."}]$t$::jsonb,
    $t$[{"id": "ob-tech-010-01", "title": "What Goes in the Hopper", "body": "The forge accepts swarf, broken tools and, on one occasion, a sandwich tin. It made a serviceable bolt out of the tin. We ask that this not be repeated."}]$t$::jsonb),
  ('tech-011', $t$[{"id": "fn-tech-011-01", "title": "Null-Gravity, First Hour", "body": "The pilot stopped in the air, turned around and looked at us. Then she waved. We had prepared several questions and forgot them all."}]$t$::jsonb,
    $t$[{"id": "ob-tech-011-01", "title": "What the Body Expects", "body": "Pilots lean into turns that are not there for about a week after training. The canteen has been asked to use heavier cups."}]$t$::jsonb),
  ('tech-012', $t$[{"id": "fn-tech-012-01", "title": "Sound, Late", "body": "The target board had a hole in it. We looked at the hole. Then the noise came over the hill. We have moved the benches further back."}]$t$::jsonb,
    $t$[{"id": "ob-tech-012-01", "title": "Barrel Wear, Even", "body": "Wear is even along the full length, which the drawings predicted to the second decimal. The note in the margin says \"good\". It is the longest praise on file from that desk."}]$t$::jsonb),
  ('tech-013', $t$[{"id": "fn-tech-013-01", "title": "Range Notes, Wet Day", "body": "Rain turned to steam a hand's width from the barrel. The cut on the test block was clean and dry. We logged the smell as \"kettle\"."}]$t$::jsonb,
    $t$[{"id": "ob-tech-013-01", "title": "On Using Less of It", "body": "The crews who like it best fire it least. A short burst does the work and leaves the feed cool enough to touch."}]$t$::jsonb),
  ('tech-014', $t$[{"id": "fn-tech-014-01", "title": "A Line on the Far Wall", "body": "The beam cut the string and left the bell. We tried again with a thinner string. The bell has still not been rung."}]$t$::jsonb,
    $t$[{"id": "ob-tech-014-01", "title": "Birds on the Approach", "body": "Gulls were crossing the lane, so we waited. The array holds a charge for as long as it is asked to. That was the most useful thing we learned today."}]$t$::jsonb),
  ('tech-015', $t$[{"id": "fn-tech-015-01", "title": "It Lost Interest", "body": "The seeker followed a frightened scent for two kilometers and let go when the animal calmed. The test was marked a failure. Two of us asked for that to be reviewed."}]$t$::jsonb,
    $t$[{"id": "ob-tech-015-01", "title": "Storage Advice", "body": "Do not store beside the canteen. The sensors run warm on days when there is curry."}]$t$::jsonb),
  ('tech-016', $t$[{"id": "fn-tech-016-01", "title": "Sixteen, Counted Twice", "body": "Sixteen out, sixteen spent, none left in the grass. We walked the field in a line until dark all the same, because children fly kites there."}]$t$::jsonb,
    $t$[{"id": "ob-tech-016-01", "title": "After the Swarm", "body": "The parasites were gone and the hive bees in the next field were not. The spacing had been set by someone who had asked where the bees were."}]$t$::jsonb),
  ('tech-017', $t$[{"id": "fn-tech-017-01", "title": "Never Fired in Practice", "body": "We load it, check it and unload it. The case has a handle on each end so that it can never be carried by one person deciding alone."}]$t$::jsonb,
    $t$[{"id": "ob-tech-017-01", "title": "Weight of It", "body": "New crews go quiet when they lift it. The old ones let them, and then show them how to put it down."}]$t$::jsonb),
  ('tech-018', $t$[{"id": "fn-tech-018-01", "title": "Presented at Gate Two, Properly", "body": "Pass shown the right way up, in a small embroidered sleeve. I said \"Lady Sora\" and was told that my posture had improved."}]$t$::jsonb,
    $t$[{"id": "ob-tech-018-01", "title": "Paired Entries", "body": "The two passes appear in the log a few seconds apart. When only one of them does, the gate staff look up."}]$t$::jsonb),
  ('tech-019', $t$[{"id": "fn-tech-019-01", "title": "Depot Check, Spring", "body": "Plating clean, brine reserve full, seal sound. The frame faces the water, because it was turned that way when we came in and we thought it better to leave it."}]$t$::jsonb,
    $t$[{"id": "ob-tech-019-01", "title": "Salt on the Grip", "body": "There is fresh salt on the grip after most storms. The depot is dry. We wipe it down and make no entry, apart from this one."}]$t$::jsonb)
) AS v(id, field_notes, observations)
WHERE l."id" = v.id AND (l."metadata"->'fieldNotes')::text LIKE '%Perimeter readings are stable, with minor resonance drift after dusk.%';

-- 6. New pages. An empty database is skipped, because the seed files carry the same entries.

CREATE TEMP TABLE canon_new ON COMMIT DROP AS
SELECT * FROM (VALUES
  ('place-008', 'place', $t$Lirang Isle$t$, $t$Island Headquarters$t$,
    $t$Morneven Institute's principal campus, built on a ridge the ferrymen kept using after the plain around it drowned.$t$,
    $t$Lirang Isle is a low ridge in the Lantern Sea, near the old city of Banjarbaru. The storm tide of 14 YAR stripped its lower bank and left a clean stone landing, and survivors of the last campaign came ashore there by the boatload. Two years later the council ratified the Charter on the same ridge. Morneven Institute has kept its headquarters here ever since.

The campus stands above the salt line in three steps: quays and boat sheds at the water, workshops and stores behind them, halls and archive at the crest. Mudskippers live under the landing stairs. Nobody has ever managed to move them, and the harbor office stopped trying.

 -  THE SEED ROOM - 
In 19 YAR crews cut a seed vault into the oldest part of the ridge. Islanders still measure the safe planting line by counting steps down from its door. A field below the last dry step is planted with salt-tolerant stock or left alone.

 -  A LANTERN AT EVERY LANDING - 
In 23 YAR a crew lost in fog followed cooking fires back to the inlet. Their families asked that a lantern be kept lit at every landing from then on. The request became Returning Oars, held each year on 19 Caelune, when the whole shore stays lit until the last ferry is home.

The survey office writes "Lirang (Banjarbaru)" on every sheet it issues. The old name was added in 50 YAR so that displaced families could trace their homes.$t$,
    $t${"fieldNotes": [{"id": "fn-place-008-01", "title": "The Stairs at Low Water", "body": "Counted nine mudskippers on the third step and four on the fourth. The dock crew says the fourth step is new this season, which means the tide has moved again. Logged as a tide reading."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-009', 'place', $t$Lumen Stair$t$, $t$Terraced Plateau Settlement$t$,
    $t$Rice terraces lit from bottom to top, kept by irrigation guilds that trade seedlings instead of secrets.$t$,
    $t$At dusk the lamps of Lumen Stair are lit one terrace at a time, from the river upward, until the plateau looks like a staircase someone is about to climb. The lamps are practical. Water is released to the fields after dark, when less of it is lost to the air, and each lamp shows a gatekeeper that the terrace below has had its share.

The Stair is among the largest of the Charter Settlements, with 47,300 residents counted at the end of the war. Teak from the plateau goes out with the grain. Most of the grain stays closer to home.

 -  THE IRRIGATION GUILDS - 
Each water channel belongs to a guild, and each guild breeds its own rice. The guilds compete hard over salt resistance and share everything they learn, because a flood does not stop at a guild boundary. Seedlings are exchanged with Lirang every planting season. A line that survives in both places earns a name. Until then it carries only a number.

 -  THE LAST LAMP - 
The highest lamp is lit by whoever had the poorest harvest the year before. The other guilds then know where to send help, and nobody has had to ask for it. On Sharing Day, 11 Kithra, the first seed given away on the plateau always goes to that house.$t$,
    $t${"fieldNotes": [{"id": "fn-place-009-01", "title": "Night Release", "body": "All gates open by the ninth lamp. The tenth was late. Its keeper had fallen asleep and was covered with a coat by the eleventh, who opened both."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-010', 'place', $t$Briar Crown$t$, $t$Alpine Pass Settlement$t$,
    $t$A thorn hedge along a drowned lowland, cold orchards behind it, and copper bells on the pass.$t$,
    $t$When the lowland flooded, the thorn hedges on its rim were what stopped people from walking into the water at night. Briar Crown let them grow. The hedge now follows the crest for most of a day's walk, thick enough to turn wind and wide enough that beekeepers set their hives inside it.

The bees work cold orchards that would otherwise go unvisited, and the fruit is small, hard and sweet. The settlement is one of the larger Charter Settlements, with 38,400 residents counted at the end of the war, and it holds the pass between the northern road and the sea route to Nine Locks.

 -  THE CORDON CHANGES HANDS - 
The first Violet Veil handover took place here in 22 YAR, one year after First Cover. Mechanics took the net for testing while Field stood watch in the snow. Nobody had agreed on how to end the inspection, so someone rang the copper bells that were normally used for avalanches, and the whole valley went indoors. The bells have marked the end of the handover ever since, on 23 Neravel. They now ring a different pattern.

 -  SHUTTERS ON THE PASS - 
Avalanche shutters close the road when the snow above it settles wrong. Travelers caught on the wrong side are housed in the hive lofts, which are warm, dry and loud.$t$,
    $t${"fieldNotes": [{"id": "fn-place-010-01", "title": "Shutter Log", "body": "Closed at dusk, opened at noon. Eleven travelers lodged in the lofts. Nine slept. Two have asked to be taught beekeeping."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-011', 'place', $t$Nine Locks$t$, $t$Canal Settlement$t$,
    $t$Nine salvaged gates on the inland passage, and a market that counts everything twice.$t$,
    $t$No two of the nine gates match. They were pulled from drowned canals, dams and dry docks, and fitted wherever they would hold. Together they control the inland passage, and with it the grain for the whole northern coast. Lifts carry sacks from the barges to the upper basin day and night.

Nine Locks is one of the largest Charter Settlements, with 42,900 residents counted at the end of the war. The sea route from Briar Crown ends here and the road to Cinderose begins.

 -  AN EEL GATE - 
Silver eels run between the locks. The early keepers shut the gates at night, and the eels piled up against them. In 38 YAR it was agreed that one narrow gate would stay open on migration nights. The water it costs is entered in the ledger as a fixed expense. The return of the eels has become the local test of the passage: if they are late, someone goes upstream to find out why.

 -  COMMON LEDGERS - 
Slow cargo used to be a kind of magic at the lock market. A load listed when it left one port and again when it reached another could be sold twice before it arrived once. In 61 YAR the market began recording the arrival date beside the dispatch date. Several fortunes shrank overnight. The market has been busier since.

Each gate has a keeper and a nickname. The ninth is called Patience, because it opens last.$t$,
    $t${"fieldNotes": [{"id": "fn-place-011-01", "title": "Eel Gate, Migration Night", "body": "Gate opened at dusk. Count lost at four hundred when the clerk leaned over for a better look. Clerk recovered. Eels unbothered."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-012', 'place', $t$Meratus Steps$t$, $t$Highland Settlement$t$,
    $t$Stepped farmland in a cloud forest, and the granary that feeds the island ferries.$t$,
    $t$Meratus Steps climbs an inland escarpment that kept its old name through the Resonance. Cloud settles on the upper terraces most mornings, and hornbills cross it carrying resin fruit from one side of the catchment to the other. Farmers follow the birds: where the fruit drops, the soil is deep enough for timber.

The settlement belongs to the Canopy Councils and trades grain and timber downriver. Its granaries stand on stilts, high enough for a flood to pass beneath and too smooth for rats to climb.

 -  THE SEED CROSSING - 
In 18 YAR, Mossback handlers from the west lent their pack frames to the upper valley. The frames let farmers bring out a full harvest before the rains, and the first dry rice reached Lirang without a trace of brine. Children on the Steps still learn to tie a Mossback load, although few of them will ever own a Drifter.

 -  ROOTS IN THE WEIR - 
For decades every flood dumped silt into the waiting boats. In 49 YAR valley crews stopped rebuilding the headworks in stone and planted them with living roots instead. The first test flood came through nearly clear. Far downstream, with less silt arriving, the mangroves around Lirang took hold.

When the river crossing closes for weather, the Steps rings one bell for each day of grain already waiting on the quay. The islanders cannot hear it. The Steps rings it anyway.$t$,
    $t${"fieldNotes": [{"id": "fn-place-012-01", "title": "Granary Inspection", "body": "Stilt collars clean, no gnaw marks. The keeper asked us to taste the resin fruit before signing. We signed after the second fruit."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-013', 'place', $t$Kaia Narrows$t$, $t$Montane Forest Settlement$t$,
    $t$A pilot's gap between two cloud banks, and the pharmacy that grew up in its shade.$t$,
    $t$Kaia is what the pilots used to call out when the gap opened: a break between two cloud banks, just wide enough for a boat to see both shores. The settlement took the call as its name. Fern groves cover the slopes on either side and drink from the fog, and very little of Kaia's water has ever touched a river.

Kaia is one of the Canopy Councils. Its traders come down from the ridge with medicines and go back up with salt fish and cells from the coastal exchange.

 -  THE RIDGE PHARMACY - 
In 29 YAR a nursery on the ridge shared its first shade-grown medicinal plants with its neighbors. It asked for no payment, only for the boxes back. The boxes came home filled with dried leaves from wherever they had been. The pharmacy still works this way, and its shelves hold plants the ridge has never grown.

 -  THE FOG COMBS - 
In the dry interval of 57 YAR the fog thinned and the springs began to fail. Ridge families cut up old sailcloth and wove it into tall combs to catch what moisture was left. One small spring survived. The combs were never taken down, and on a wet morning the whole ridge can be heard dripping.

Pilots still call the gap. From the ridge, someone always calls back.$t$,
    $t${"fieldNotes": [{"id": "fn-place-013-01", "title": "Box Returned from the Coast", "body": "One medicine crate, outbound with feverleaf, inbound with an unidentified blue moss and a drawing of a boat. Moss sent for study. Drawing placed on the wall with the others."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-014', 'place', $t$Mara Sill$t$, $t$Rift Highland Settlement$t$,
    $t$A high rim between two drowned valleys, where warm springs bring up more than water.$t$,
    $t$The sill at Mara stands between two valleys that both filled with water when the ground split. Grazing herds walk its rim all year, moving between the grass on one side and the warmth on the other, and the settlement grew along the path they wore.

Warm springs break out below the rim. They carry trace crystal, so Mara trades worldshard along with its textiles, and they carry it unpredictably, so the survey keeps the settlement at DL-3. Children learn early that a spring which has changed color belongs to nobody until a surveyor has looked at it.

 -  WARM WATER, COLD NIGHTS - 
In 28 YAR a copper-colored bloom spread up from the Fallow Rift and into the lower springs. Surveyors moved the spring houses uphill, away from it. The pipes they ran back down leaked steam, and gardens came up around the leaks. Caravans crossing the rim now stop in the steam gardens to wait out the cold nights. The leaks have never been repaired, on purpose.

 -  A COUNCIL ON FOOT - 
Mara sits with the Canopy Councils, though it has little canopy. Its own council meets while walking the rim behind the herds. A matter that is not settled by the time the animals lie down is held over to the next day, and most matters are settled.$t$,
    $t${"fieldNotes": [{"id": "fn-place-014-01", "title": "Lower Spring Color Check", "body": "Pale at dawn, pale at noon, copper at dusk. Spring closed. Two goats disagreed with the closure and have been moved."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-015', 'place', $t$Quetzal Crown$t$, $t$Ridge Settlement$t$,
    $t$Canopy gardens on a ridge road over the strait, planted so that no single blight can empty the market.$t$,
    $t$Green feathers mark the road over the ridge. They are tied at every fork, on the side a traveler should take, and replaced when they fade. No one at Quetzal Crown takes a feather from a living bird. They are gathered from the ground after the molt, and a good season for feathers is remembered as a good season in general.

The settlement hangs in the cloud forest above the strait, with garden plots built up into the canopy. It belongs to the Canopy Councils. Grain and timber leave by the land roads or by the sea route to Dune Choir.

 -  SPLIT SEED LINES - 
A blight has lived along the coast for as long as the gardens have, and no cure has held. In 40 YAR the gardeners gave up on curing it and changed how they planted. Every crop was split between ridges, with the halves never tended by the same hands on the same day. Blight still arrives. It now takes one slope and stops, and the market stays open.

 -  CLEAN HANDS - 
Gardeners crossing from one ridge to another change their shoes, wash to the elbow and wait out one song. The song is slow. Children are taught that it was written to be exactly as long as the soap needs, and this appears to be true.$t$,
    $t${"fieldNotes": [{"id": "fn-place-015-01", "title": "Ridge Crossing, East to West", "body": "Shoes changed, hands washed, song completed. A visitor attempted the short version. Visitor washed again."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-016', 'place', $t$Alto Verge$t$, $t$Foothill Settlement$t$,
    $t$The end of a drowned high road, and the raft exchange that took its place.$t$,
    $t$An old road comes down out of the mountains at Alto Verge, wide and well cut, and walks straight into the water. The lowland beyond it sank, the ocean came up the river, and the road's eastern half now lies under an inland bay. In still weather the paving can be seen for some distance.

The settlement stands where the road stops. Orchid collectors work the slopes above it and climb a little higher each year, following the cloud line as it draws back. Resin and timber go east by raft, and grain comes home.

 -  THE HIGH ROAD ENDS - 
For a generation, cargo for the east was carried to the water's edge, unloaded, argued over and loaded again. In 41 YAR a raft exchange took over the landing, and one manifest began to cover the whole trip, boat and caravan together. The clerks who drew up that first manifest left a space for "road" between two stretches of water, in case it was ever needed. It is still printed on the form. It is still blank.

 -  THE CLOUD LINE - 
Collectors cut a small mark in the rock wherever they find the lowest orchid of the season. The marks climb the mountain like a tally. The Canopy Councils ask for the new height at every meeting, and it is read out before any other business.$t$,
    $t${"fieldNotes": [{"id": "fn-place-016-01", "title": "Lowest Orchid of the Season", "body": "Found eleven paces above last year's mark. New mark cut. The collector sat with it for a while before coming down."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-017', 'place', $t$Glass Delta$t$, $t$Delta Settlement$t$,
    $t$A peat delta where glittering silt marks the danger and paired flags mark the way through.$t$,
    $t$Boat crews named the Glass Delta for what they saw at low water: silt that glitters. The shine is shard dust, carried down by the rivers and caught in the peat. The roots hold most of it. What they do not hold drifts in sheets across the shallows, pretty from a distance and ruinous in a pump.

The delta is a member of the Tideway Compact and lives on salt fish and charged tidal cells. The survey rates it DL-3, mainly because the channels move. A route that was safe before a flood may be a mudbank after it.

 -  TWO COLORS OF WATER - 
River water and seawater meet here without mixing at once. The salt lies underneath as a wedge, and a boat trimmed for one will handle badly in the other. In 20 YAR the pilots began marking the difference with paired pennants, one color for the river current and one for the salt wedge. The same marks went up on the quay at Lirang soon after.

The code kept traveling. In 58 YAR the pilots shared it with the upriver granaries, which now fly it to show how full their reserves are. A crew can read the state of a village's food before it ties up.

 -  AFTER EVERY FLOOD - 
Pilots walk the new channels at the first low tide and reset the flags by hand. Apprentices carry the poles. A pilot is considered trained when the others stop walking behind to check.$t$,
    $t${"fieldNotes": [{"id": "fn-place-017-01", "title": "Channel Reset, Third Flood of the Season", "body": "Two flags moved, one flag gone. The missing one was recovered from a kitchen, where it was drying fish. Flag returned, fish retained by the pilot."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-018', 'place', $t$Saltspire Haven$t$, $t$Reef Settlement$t$,
    $t$A harbor among pillars of salt, with a living reef growing on the drowned towers below.$t$,
    $t$The pillars at Saltspire Haven mark how high the water stood in the fracture year. They are taller than the houses. Families have carved small shelves into the oldest ones and keep lamps there, so that at night the harbor seems to stand inside a ring of low stars.

Below the surface are the towers of a drowned city. Reef has grown over them, and the Haven raises fish in the upper floors. The nursery shelf lies clear of the Tideglass corridor, but only just, which accounts for the DL-3 rating and for the first lesson every child is given: listen before you dive.

 -  REEF SCHOOLS - 
Since 48 YAR young navigators have trained on the nursery shelf with their eyes covered, learning to tell a true sonar return from a distant false one. The trench is never approached. The teachers hold that a student who asks to go closer has not yet understood the exercise.

 -  WORK OF THE HAVEN - 
The Haven belongs to the Tideway Compact and sells salt fish and tidal cells along three sea routes. Salt itself is not sold from the pillars. It is scraped only from the flats, and a visitor who breaks a piece off a pillar as a souvenir is invited, politely, to spend a morning helping to build it back.$t$,
    $t${"fieldNotes": [{"id": "fn-place-018-01", "title": "Listening Lesson, Upper Floors", "body": "Six students, one false return. Five surfaced. The sixth stayed down to ask the instructor whether the echo was lonely. Passed with a note."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-019', 'place', $t$Opal Sound$t$, $t$Inland Sea Port$t$,
    $t$A flooded salt basin turned harbor, where the tide does most of the work.$t$,
    $t$Opal Sound is young water. Sea broke into the southern salt basin and stayed, and in calm weather the flooded pans still show through in bands of green and rose. Seagrass covered the edges first. Shellfish followed the grass, and people followed the shellfish.

The port is one of the anchors of the Tideway Compact. Ships from Lirang, Kaia Narrows, Weft Cape and Ember Cape all put in here, and most leave with charged cells in the hold.

 -  THE TIDE MILLS - 
In 25 YAR a group of engineers adapted a ferry wheel to the new inland sea. It turned both ways, which nobody had planned, and so it charged cells on the ebb as well as the flood. The first of them traveled north packed in reed cases. The reeds were meant as padding. They turned out to keep the cells dry as well, and reed cases are still standard.

 -  SURPLUS AT LOW WATER - 
Tides do not keep to anyone's budget, and the mills often charge more than the port can use. In 55 YAR the mill council began lending the surplus to upland clinics. The empty casings come back on the next ore convoy. No interest is charged, but a clinic that returns a casing clean is served first the following season.

At slack water the mills stop, and for a few minutes the whole port is quiet. Meals, arguments and weddings are all timed to it.$t$,
    $t${"fieldNotes": [{"id": "fn-place-019-01", "title": "Slack Water, Mill Four", "body": "Wheel at rest for seven minutes. One wedding completed. One argument postponed to the next slack by mutual agreement."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-020', 'place', $t$Reed Meridian$t$, $t$Floodplain Settlement$t$,
    $t$A line of reeds along an ancient river, and the locks that decide who drinks.$t$,
    $t$The ancient river no longer runs where the old maps have it, but the reeds never moved. They follow the lost bank for days across the salt plain, and Reed Meridian lives along them, among cisterns dug down to the water that is still there. Marsh cats hunt between the cisterns. They are not pets, and they are not chased off.

The Meridian is the driest member of the Tideway Compact. It weaves reed and cotton, trades a little worldshard, and rations fresh water through the dry season.

 -  A MEASURE OF GRAIN - 
Rationing invites suspicion. In 27 YAR the river locks gave up their own basket and adopted a grain weight already used elsewhere in the settlements. A household could at last compare what it was given at one exchange with what it was charged at another, and a good many quarrels ended that year for want of anything to argue about.

 -  THE PUBLIC GAUGE - 
Until 60 YAR the water allotments were read out in the council house, to whoever could spare the time to go in. That year the lock keepers posted them on the outer wall instead, in figures a hand high. Crews read them from the boats without stopping. The council house has been quieter since, and the keepers say the decisions have been better.

A mark at the bottom of the wall shows the lowest the water has ever been. Nobody has painted over it.$t$,
    $t${"fieldNotes": [{"id": "fn-place-020-01", "title": "Outer Wall, Morning Reading", "body": "Allotment posted at first light. A child was lifted up to check the arithmetic and found an error of one jar. Corrected, with thanks."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-021', 'place', $t$Volga Strand$t$, $t$Marsh Settlement$t$,
    $t$Barges, fog and bridge piers on a river that kept its name after it became a gulf.$t$,
    $t$The river's banks are gone. Its name stayed, and so did its bridges, or at least the piers. They stand in rows across the marsh at Volga Strand, and barge crews follow them through the fog by counting.

Reed beds along the shallows filter brine from the gulf. The Strand cuts them in strips so that there is always a grown bed next to a cut one, and it drinks what comes through. It trades grain and timber as a member of the Tideway Compact and stands where the river route to Briar Crown meets the land roads from the steppe and the north.

 -  REED MAIL - 
Each thaw turns the marsh into something too wet to walk and too choked to sail. In 35 YAR the settlements began hanging post baskets beneath the bridge piers, on lines that could be hauled from either end. Letters went through all spring. So did bread, seed, spectacles and at least one cat. The baskets are painted by the families that mend them, and people know who is writing by which basket is moving.

 -  COUNTING PIERS - 
Crews never say that a stretch is clear. They say how many piers they saw. Each barge passes its number to the next one going the other way, and by nightfall the whole Strand knows how thick the fog was and where.$t$,
    $t${"fieldNotes": [{"id": "fn-place-021-01", "title": "Thaw Post, Basket Nine", "body": "Outbound: six letters, one loaf. Inbound: seven letters, half a loaf, an apology. Line sound."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-022', 'place', $t$Kuro Reach$t$, $t$Coastal Upland Settlement$t$,
    $t$Black cedar ridges on the old island arc, home to the watchtower that taught pilots to tell a call from its echo.$t$,
    $t$Kuro Reach follows a line of cedar ridges above what used to be a longer coast. The trees are the reason people stayed. They break the wind before it reaches the relay masts, and the ponds behind them freeze late and thaw early. Cranes come back to those ponds every year, usually within the same week.

The Reach is part of the Long Relay. It fishes, charges tidal cells and passes on messages for a wide stretch of the northern ocean.

 -  A SECOND SIGNAL - 
In 30 YAR the Reach built a cedar watchtower to repeat coastal warnings inland. It worked, and at once caused trouble: pilots offshore heard each warning twice and began answering distress calls that did not exist. The keepers settled it by striking a cedar block after every repeat. A call with a knock behind it is an echo. A call without one is a person.

 -  THE LONG DIVERSION - 
In 47 YAR Institute pilots moved the ocean crossing outside the Tideglass migration corridor. The new route adds days. It also began a quiet interval that has now lasted seventeen years, with no recorded attack on an Institute vessel. Kuro crews do not call the corridor safe. They call it left alone, and they correct anyone who mixes the two up.

The old route is still drawn on the harbor chart in faded ink, so that every new pilot asks about it.$t$,
    $t${"fieldNotes": [{"id": "fn-place-022-01", "title": "Watchtower Relay Check", "body": "Three test calls sent, three repeats, three knocks. A fourth knock was a woodpecker. The keeper has asked for this to be recorded as a known fault."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-023', 'place', $t$Bayan Mirror$t$, $t$Steppe Settlement$t$,
    $t$High grassland where the violet dawn arrives twice, and the second one can kill.$t$,
    $t$On the frozen upland of Bayan Mirror, dawn comes up violet in the east and then again, a little later, off the ice and the crystal to the west. The second light is a reflection. It is also the reason the settlement moves.

Heliograph Spires root on the bare slopes above the pastures. A mature Spire stores the dawn and lets it go through the day as a narrow beam the eye cannot see. Herders strike camp before the second reflection and are over the ridge by the time the Spires wake. Mechanic teams from Project SOLSTICE chart the beams. The herders were charting them earlier, in songs that name each slope and the hour to leave it.

 -  THE BLIND PATH - 
Travelers used to follow the second dawn uphill, taking it for a camp. In 31 YAR the herders marked a path below the ridge from which no Spire can be seen at all. It is longer and has no view, and it has kept people alive for more than thirty years.

 -  YEAR OF HOLLOW BELLS - 
Bayan's watch posts were counting anomalies long before anyone asked them to. During the Sector 7 bloom of 52 YAR their counts stopped making sense: the numbers were steady, but the positions were turning together. The posts began reporting patterns as well as counts, and much of the later study of Crystalline behavior starts from those notebooks.

The settlement trades worldshard and woven textiles. Its best cloth is dyed the exact shade of the first dawn. No one sells the shade of the second.$t$,
    $t${"fieldNotes": [{"id": "fn-place-023-01", "title": "Pasture Move, Before Second Light", "body": "Camp struck in eleven minutes. The youngest herder did the count, the oldest did the song, and they finished together. Beam confirmed on the empty pasture shortly after."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-024', 'place', $t$Weft Cape$t$, $t$Braided River Settlement$t$,
    $t$Gravel bars, river birds and the first station of the southern winter radio chain.$t$,
    $t$Seen from the hills, the glacial channels at Weft Cape cross and part and cross again like threads on a loom. The pattern never holds. A thaw can move the main channel overnight, and the birds that nest on the gravel bars seem to know which bars will last before the people do.

The Cape is a small settlement of the Long Relay, with 12,700 residents in the count taken at the end of the war. It matters out of proportion to its size, because the winter radio chain begins here. When storms shut the southern sea lanes, the first voice on the air each evening is a keeper at Weft Cape reading out the water.

 -  A CROSSING IN FRAGMENTS - 
For a long time couriers were given a single time for crossing the braids, and a single time was always wrong. In 51 YAR one courier mapped every channel on its own sheet. The sheets are laid over one another each morning, with the lost bars taken out, and the crossing time is worked out from what remains.

 -  NESTING SEASON - 
While the birds are on the bars, carts take the long way around. The rule was written to protect the eggs. Couriers keep it for their own reasons as well, since a bar with a nest on it will usually still be there next week.$t$,
    $t${"fieldNotes": [{"id": "fn-place-024-01", "title": "Morning Overlay", "body": "Fourteen sheets laid, two removed. Crossing time longer than yesterday. The birds had already left both of the bars we lost."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-025', 'place', $t$Rime Relay$t$, $t$Polar Relay Station$t$,
    $t$A relay town in the lichen dark, where every visitor is asked three questions.$t$,
    $t$Frost closes the dishes at Rime Relay every night, and every morning someone climbs up and clears them. In deep winter there is no morning to speak of, so the climb is made by the clock. Crews travel by sled, in darkness, along lines of flags.

This is the northern end of the Long Relay and one of the smallest settlements on the survey, with 10,200 residents counted at the end of the war. It is rated DL-3. Creatures that feed on static gather around derelict masts, and the Pale Surveyor has been met on this tundra. It takes the walk and outline of someone recently lost, and it does not speak. So the Relay asks. Anyone who comes in from the dark answers three questions before the door is opened, and no one takes offense.

 -  RELAY WINTER - 
In 34 YAR a crowd of static feeders settled under a working transmitter and could not be driven off by noise, since noise was what they had come for. The keepers shut down, waited, and marked new approaches over safe ice with silent flags. The flags are still used in place of radio on the last stretch into town.

 -  THE LAST BLANK SHEET - 
Several early winters were missing from the survey record. In 63 YAR the keepers found the sheets, and the Archive Corps bound them beside the spoken accounts of the first watch. Where the two disagree, both are kept.$t$,
    $t${"fieldNotes": [{"id": "fn-place-025-01", "title": "Door Log", "body": "One arrival, three questions, three correct answers and one correction to the question. Admitted. Soup issued."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-026', 'place', $t$Sable Shelf$t$, $t$Coastal Taiga Settlement$t$,
    $t$Floating wharves under dark spruce, and a winter cache that is never locked.$t$,
    $t$A line of spruce runs along the Sable Shelf so evenly that from the sea it looks like a second horizon. Below it the shore drops straight into deep, cold water, so the settlement put its wharves on floats. Otters moved in underneath and denned in rings around the moorings. When a wharf has to be shifted, it is done between litters.

The Shelf is a Long Relay settlement of fishers and cell crews. One sea route runs west from here to Kuro Reach, a land road goes south to Cinderose, and in winter the Shelf carries the last relay across the ocean.

 -  LAST POST OF THE SEASON - 
In 37 YAR a coast crew built a store of dry relay parts, meaning to seal it at the first snow. The snow came early, with a stranger's sled crew behind it who had lost a mast. The cache has stayed open through the snow every winter since. Whoever takes a part leaves a note of what it was for. Whoever has something spare leaves that instead.

 -  THE NOTES - 
The notes are never cleared out. The oldest are pinned at the back, and new keepers are told to read them all before their first winter. They are the best guide on the coast to what breaks, and when, and how cold it was at the time.$t$,
    $t${"fieldNotes": [{"id": "fn-place-026-01", "title": "Cache Inventory", "body": "Taken: one coupling, two seals. Left: one coupling of a kind nobody recognizes, with a note reading 'you will know'. Shelved."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-027', 'place', $t$Aurora Pier$t$, $t$Fjord Station$t$,
    $t$The southernmost pier on the survey, where the ice is reported before anything else is said.$t$,
    $t$On clear nights the southern lights gather over the old harbor at Aurora Pier and turn the whole fjord green. The crews enjoy them, and distrust them a little, because the radio crackles for an hour afterward.

This is the smallest settlement on the survey, with 9,200 residents counted at the end of the war. It is a Long Relay station, rated DL-3 for its water and its weather. Beds of kelp have been trained around the pier to anchor the storm nets, and they take the force out of a sea that would otherwise take the pier.

 -  THE ICE REPORT - 
Several times a day the crews read out the ice for distant fleets: where it is, how thick, and which way it is going. The report comes before greetings, before news and before meals. A keeper from another station who says hello first is forgiven once.

 -  WEATHER IN A BOTTLE - 
In 43 YAR the pier began sending a sealed bottle of kelp with every written report. Kelp records the season's warmth and salt in its growth, and farms far to the north use it to time their harvests. Old bottles are kept on a shelf in the pier house, one row for each year. Held up to a window in order, they show the water changing.$t$,
    $t${"fieldNotes": [{"id": "fn-place-027-01", "title": "Ice Report, Third Watch", "body": "Drift ice north of the pier, thin, moving east. Good evening. Supper is fish."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-028', 'place', $t$Ember Cape$t$, $t$Coastal Kiln Settlement$t$,
    $t$Furnaces that double as storm beacons on a coast that flowers after fire.$t$,
    $t$Ember Cape burns twice. Once a year the heath catches, by lightning or by plan, and ash lilies come up through the black ground within weeks. The other fire never goes out. A row of furnaces stands along the coast, and on a bad night their doors are opened to the sea so that ships can steer by the light.

The Cape is the coastal seat of the Kiln Assemblies. Its kilns run on metal lifted from the drowned railbeds offshore, melted down and cast again as hinges, hull plates and stove doors. Kiln workers say that everything in the Cape has already been somewhere.

 -  EMBER EXCHANGE - 
In 44 YAR the workers traded furnace slag to the beach crews in return for storm glass, the lumps that form where lightning strikes wet sand. Slag made good ballast. Storm glass, ground and fitted over a lamp, made light that carried through rain. The first colored beacons on the southern line were built from that trade. Each kiln still has its own color, and a pilot can name a stretch of coast by it.

 -  THE BURN - 
Planned burns are lit from the inland side, toward the water, with a wet line held along the houses. Before the first torch is lowered the crew walks the ground and calls out loud, to give anything living there time to leave.$t$,
    $t${"fieldNotes": [{"id": "fn-place-028-01", "title": "Beacon Color Survey", "body": "Seven kilns, seven colors. Kiln Five reports that its green has gone blue. Kiln Four objects to Kiln Five being blue."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-029', 'place', $t$Dune Choir$t$, $t$Oasis Settlement$t$,
    $t$An oasis behind a stone levee that sings in the wind and warns of the sea.$t$,
    $t$A levee of perforated stone holds the inland sea away from the palms at Dune Choir. Wind passes through the holes and the wall sounds, low in the morning and higher as the sand warms. That sound is the choir. New arrivals who have read the creature files tend to go pale at the name, and the keepers are used to explaining that the Hollow Choir has nothing to do with it.

Shade wells protect the date palms, and the settlement weaves cloth and trades recovered worldshard with the other Kiln Assemblies. It is rated DL-3 for what lies on the other side of the wall.

 -  THE LISTENING WALL - 
For years the levee was inspected once every twelve months. In 45 YAR a keeper noticed that one stretch had gone flat, and found brine leaking through behind the stones. A leak changes the note before it wets the ground. The annual inspection was dropped that season for a night patrol that carries no tools except a lamp and a good ear.

 -  LEARNING THE NOTE - 
Every child in the oasis is given a stretch of wall and learns its sound by heart. Families keep the same stretch for generations. When a keeper dies, the patrol stops at their stretch for the length of one breath of wind, and then walks on.$t$,
    $t${"fieldNotes": [{"id": "fn-place-029-01", "title": "Night Patrol, Eastern Stretch", "body": "Wall in tune. One stone sharp, traced to a nesting swift. The patrol voted to leave the note as it is until the chicks fly."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-030', 'place', $t$Cinderose$t$, $t$Desert Settlement$t$,
    $t$Glasshouses and dew traps at the western edge of the Scorched Wastes.$t$,
    $t$Something does grow at Cinderose. It is a small, hard desert rose, and it comes up through the cinder vents where the ground still holds a little warmth. The first survey crew to find it put it on the map, and the name outlived the campsite.

Beyond the settlement lie the Scorched Wastes. Surveyors sample the western edge from here in short trips, and caravans bound for Nine Locks go around. Cinderose is rated DL-3, one step below the Wastes themselves. Its people measure that step often.

 -  A GARDEN UNDER GLASS - 
Water here is caught from the night. Cold traps, plates of dark metal angled to the sky, collect dew and drip it into covered channels. In 39 YAR the survey line used that water to bring in its first grain, grown entirely under glass. It was not much. It was cooked in one pot and everyone in the settlement had a spoonful.

The garden has not moved past the last glasshouse. Beyond it, on the western edge, Genesis Protocol keeps a few test plots of grass. The rest of the Wastes remain bare, and Cinderose does not pretend otherwise.

 -  BASALT AND THREAD - 
The settlement belongs to the Kiln Assemblies. It trades worldshard brought in by the survey teams, and a dense, pale cloth woven to keep crystal dust out of the lungs. Every door has a bench beside it for brushing down. Nobody walks in with the desert on their coat.$t$,
    $t${"fieldNotes": [{"id": "fn-place-030-01", "title": "Dew Yield, Trap Row C", "body": "Eleven cups. A rose has come up through the drain. Row C will run at ten cups until it has finished."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-031', 'place', $t$Pampa Lantern$t$, $t$Grassland Settlement$t$,
    $t$A path of low lamps through tall grass, kept by runners and powered by the wind.$t$,
    $t$The grass at Pampa Lantern grows higher than a person, and the wind lays it flat and lifts it again all day long. Paths close behind whoever makes them. What stays is the chain of lamps, set close to the ground on short iron stakes from one end of the grassland to the other.

Windmills charge the lamps, and what the lamps do not need goes into the southern reserve. The settlement belongs to the Kiln Assemblies. It has a coast as well as a plain, and trades salt fish and cells by sea with Ember Cape.

 -  THE LOW LANTERNS - 
The first lamps were hung high, where they could be seen from far away. They blew out, and birds nesting in the grass abandoned the lit ground. In 42 YAR the couriers brought the lamps down below the wind. A runner can see the next three. A bird on its nest sees none.

 -  RUNNERS - 
Runners track the burrowing grazers that live under the plain and mark new tunnels before a cart finds one. They work in pairs, one looking at the ground and one at the sky, and trade places at every tenth lamp. Messages carried this way are repeated aloud at each change, so by the end of the line both runners know them by heart.$t$,
    $t${"fieldNotes": [{"id": "fn-place-031-01", "title": "Tenth-Lamp Change", "body": "Message repeated correctly. One new burrow marked. The occupant came out to inspect the marker and has kept it."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-032', 'place', $t$Tideglass Passage$t$, $t$Restricted Ocean Passage$t$,
    $t$The deep migration corridor of the Tideglass Leviathan. Ships go around.$t$,
    $t$Tideglass Passage is a stretch of open ocean above one of the deep trenches of the former Pacific. Nothing marks it on the surface. It appears on every chart as an empty band with the shipping lanes bending around it on both sides, and the space between is rated DL-5.

The Leviathans that move through the trench are translucent and can be a kilometer long. Their bodies scatter sonar into dozens of false returns, so a crew that switches on active sonar here learns only that it is surrounded. Standing advice is to leave the instrument off, keep the engines low and turn away.

 -  THE DIVERSION - 
Shipping once cut across the edge of the corridor to save days. In 47 YAR Institute pilots moved the crossing outside it altogether. The seventeen years since have been quiet. No attack on an Institute vessel has been recorded, and doctrine is careful to say that this is a pattern and not a promise.

 -  WHAT CREWS REPORT - 
Ships on the outer lane sometimes describe a patch of sea that goes smooth in a wind, or stars that seem to shine from below. Kuro Reach writes these down with the hour and the position. No one is sent to look. The notes are used to decide where the lane should bend next season.$t$,
    $t${"fieldNotes": [{"id": "fn-place-032-01", "title": "Outer Lane Report", "body": "Sea smooth for six minutes in a steady wind. Engines lowered. Crew kept their voices down without being told."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-033', 'place', $t$Nacre Sea$t$, $t$Inland Sea$t$,
    $t$Warm, shallow and new: the sea that filled the drowned interior and became a nursery.$t$,
    $t$When the southern sill fractured, the ocean came inland and spread out over the old desert until it was no deeper than a house in most places. The Nacre Sea is named for its edge. Shells wash up there in such numbers that the shoreline shines, and from a hill the whole sea looks set in mother-of-pearl.

Nobody lives on it all year. The water is too salty for comfort, the flats shift, and the survey rates it DL-3. For part of each year, though, it is crowded. Fish come over the sill to spawn in the warm shallows, birds come after the fish, and boats from Opal Sound come to count both.

 -  THE SILL - 
Everything enters and leaves by the broken sill in the south. The current through it reverses with the tide, and a boat that misses the turn waits half a day for the next one. Crews keep a pot and a pack of cards on board for that reason, and some of the better songs in the Compact were written there.

 -  NURSERY RULE - 
Nets stay out of the flats while the fry are small. The rule is old for such a young sea. It was agreed after the first poor season and has not needed enforcing. A crew that sees another boat with wet nets in the wrong month asks if it is lost, and offers directions.$t$,
    $t${"fieldNotes": [{"id": "fn-place-033-01", "title": "Fry Count, Eastern Flats", "body": "Too many to count. Entered as 'enough'. The office has asked for a number. Entered as 'a great many'."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-034', 'place', $t$Serein Gulf$t$, $t$Drowned Forest Gulf$t$,
    $t$A flooded rainforest that is still growing, crossed by raft between the treetops.$t$,
    $t$The basin sank slowly and the ocean followed the old river in, so the forest had time to answer. Many of the trees drowned. The tallest put out new roots above the water and kept going. Serein Gulf is what lies between them: brown, warm, tidal, and roofed over with leaves.

Water hangs in the air here even when it is not raining, and it is nearly always raining. Rafts from Alto Verge thread the canopy with resin and timber, following blazes cut into trunks at the height of a standing passenger. As the ground settles the blazes sink. Every few years a new line is cut above the old.

 -  READING THE BLAZES - 
An experienced rafter judges the tide by how many old marks are under water. Three lines showing means the channel is safe. Two means go now or not at all. When only one can be seen, the raft is tied up and the crew sleeps in the branches.

 -  THINGS THAT FLOAT - 
Seeds, roof beams, bottles and bells all collect in the slack water behind the great trunks. Rafters are allowed to take what they find, with one exception. Anything that has a name on it goes to the exchange at Alto Verge, where it waits on a shelf for as long as it takes.

The gulf is rated DL-3 and has no permanent settlement.$t$,
    $t${"fieldNotes": [{"id": "fn-place-034-01", "title": "Shelf of Named Things", "body": "Added: one bell, engraved. Claimed: one school slate, by the granddaughter of the name on it."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-035', 'place', $t$Hush Basin$t$, $t$Desert Lagoon$t$,
    $t$A chain of brine pans among dunes that swallow every sound.$t$,
    $t$Sound does not carry at Hush Basin. The dunes on every side are deep and loose, and they take in a shout as easily as a footstep. Two people on opposite banks can see each other clearly and might as well be on different continents. Survey teams talk with their hands, and have learned to look up often.

The lagoon formed when old aquifers gave way beneath the desert and a row of separate brine pans ran together. White microbial mats line the eastern rim. They look like salt crust and break like bread. They are also alive, and among the few things that have ever thrived here without help, so teams walk around them.

 -  THE WALL TO THE WEST - 
Far to the west, Dune Choir listens for fractures in the inland sea wall. Its keepers study Hush Basin for the opposite reason. It is the only place where they can test a listening stone against true silence, and a few are carried out each year to be tuned.

 -  WORKING RULES - 
The basin is rated DL-3, chiefly because a call for help will not be heard. No one goes out of sight alone. Each member of a team wears a strip of colored cloth and raises it on the hour. A strip that does not go up is treated as a call.

Most visitors say they enjoy the quiet for the first day.$t$,
    $t${"fieldNotes": [{"id": "fn-place-035-01", "title": "Hourly Cloth Check", "body": "Four strips raised at the hour, five expected. The fifth was found asleep in the shade. Relief expressed in gestures."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-036', 'place', $t$Lantern Sea$t$, $t$Tidal Sea$t$,
    $t$The shallow sea around Lirang Isle, where ferry lights trace the branches of a drowned delta.$t$,
    $t$Before the river mouth sank there were villages all across this plain, strung along the branches of a delta. The branches are still there under the water. Ferries follow them, because they are deeper, and so after dark the moving lights draw a map of the river that used to be. That is how the Lantern Sea got its name.

It is a tidal nursery, warm and cloudy with silt, and one of the gentler waters on the survey at DL-2. Mangroves hold the edges. Mudskippers hold everything the mangroves do not.

 -  THE SHAPE OF THE SHORE - 
Few places on the chart have been redrawn so often. A storm tide broke the lower bank in 14 YAR. Ferry crews marked a new silt bar in 24 YAR and called it Lantern Flats. By 49 YAR mangrove roots had fixed the western bar in place, and nets moved into the channel behind it.

 -  TWO WAYS HOME - 
In 62 YAR a storm cut the bar through the middle and left two channels where there had been one. Both now reach the southern ocean. The older lane is the ferry lane. The newer one carries service boats and anyone in a hurry. Both close when the storm warning goes up, and the lights wait at their moorings until it comes down.$t$,
    $t${"fieldNotes": [{"id": "fn-place-036-01", "title": "Lights Counted from the Ridge", "body": "Thirty-one out at dusk, thirty-one in by the second watch. Two came home by the new channel and pretended they had not."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-037', 'place', $t$Fallow Rift$t$, $t$Geothermal Lake Chain$t$,
    $t$Warm lakes in a split valley, left unplanted by the farmers who knew it best.$t$,
    $t$The soil on the shore of the Fallow Rift is warm, dark and deep, and nothing has been planted in it since the ground split. The farmers who left it did not need a survey to tell them why. Seed came up too early and too tall, and animals that ate the crop would not settle at night. They let the fields go fallow, and the name stayed when the farmers did not.

A chain of freshwater basins once stood here. They have become a single long trough, fed from below by vents, with a copper-colored bloom drifting wherever the water is hottest. The site is rated DL-4. Entry is for specialist teams only, and there is no settlement on the shore.

 -  THE COPPER BLOOM - 
The bloom is watched from the high rim at Mara Sill. It spreads and draws back over the year, and sometimes climbs into springs well above the lake, as it did before the spring houses were moved in 28 YAR. What it is made of has been described many times and agreed on never.

 -  THE OLD FIELDS - 
Boundary stones still stand in rows along the shore. Families on the Sill can point out from the rim which were theirs. They come once a year, look for a while, and go home before dark. Nobody has asked for the land back. Nobody has given it up either.$t$,
    $t${"fieldNotes": [{"id": "fn-place-037-01", "title": "Bloom Extent from the Rim", "body": "Copper to the third row of stones. Last month it stood at the second. Sill informed, lower springs to be checked at dawn."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('place-038', 'place', $t$The Silent Rim$t$, $t$Polar Wilderness$t$,
    $t$The southern ice cap, silent since the First Dawn, with violet lichen in its dry valleys.$t$,
    $t$There were stations here once. They reported on schedule until the First Dawn, and then every one of them stopped. No signal from the Silent Rim has been received since, and no crew has found a cause that explains all of the stations at the same time.

Wind falls off the ice cap hard enough to scour rock. In a few dry valleys it leaves the ground bare, and there a violet lichen grows, more slowly than anything else the survey has measured. A patch the size of a hand is thought to be older than the Institute. Crews photograph it and do not step near it.

 -  THE SHORT SEASON - 
Ships bring seasonal crews when the southern summer thaws the black rocks at the turn of the year, and take them off again before the dark. Nobody winters here. The site is rated DL-4 for cold, distance and the plain fact that help cannot arrive in time. Aurora Pier reads the ice for the voyage in both directions.

 -  THE OPEN CHANNEL - 
Each crew tunes one receiver to the frequencies of the old stations and leaves it on for the whole season. It has recorded wind. The sheets are filed all the same, with the hours written in, because the first entry that is not wind will need something to be compared with.$t$,
    $t${"fieldNotes": [{"id": "fn-place-038-01", "title": "Old Station Frequencies, Day 19", "body": "Wind. Wind. Eleven minutes of nothing, which is not the same as wind. Hours noted."}], "observations": [], "features": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Cartographer Lina", "license": "Morneven Internal Canon License", "designer": "Cartographer Lina", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Atlas of Gemora", "collaborators": ["Archivist Solen"]}}$t$::jsonb),
  ('char-015', 'character', $t$Solen$t$, '',
    $t$Archivist of the Morneven Archive Corps, whose name appears on almost every record the Institute keeps.$t$,
    $t$Anyone who has opened a Morneven file has met Solen, usually in the last line. The Archivist has countersigned most of the entries in the catalogue. Colleagues joke that nothing on Gemora has truly happened until Solen has asked who saw it.

Solen was a small child on the day of the War of Light and remembers one thing about it: a column of brightness on the wall of a shelter, and every adult in the room going quiet. The memory is filed in the archive under Solen's own name, marked "unreliable, age of witness", and it may not be cited without that note.

The records come in two hands, though both are the same person. Work signed as Writer is Solen putting a story into words. Work signed as Archivist is Solen checking it, on a different day, with a different pen. The second has been known to reject the first.

Where two accounts disagree, Solen keeps both and writes down who told each. Young clerks find this frustrating. By their second year most of them have seen a discarded version turn out to be the true one, and they stop asking which to throw away.

On Cataloguing Day it is Solen who opens the recital of the Founding History, and who sits down before the end so that a first-year can finish it.$t$,
    $t${"race": "Human", "occupation": "Archivist - Morneven Archive Corps", "height": "Not on file", "traits": ["Patient", "Exacting", "Dry-humored"], "likes": ["Oral histories", "Two versions of one story", "Unlabeled boxes"], "dislikes": ["The word \"obviously\"", "Undated letters", "Tea near paper"], "accentColor": "#7A6A53", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-027", "date": "Ongoing", "title": "Two-Account Rule", "description": "Established the practice of keeping conflicting testimony side by side, with its sources, instead of choosing one."}, {"id": "ctr-028", "date": "63 YAR", "title": "The Winter Surveys", "description": "Oversaw the binding of the recovered Rime Relay sheets with the spoken accounts of the early watch."}], "anecdotes": [{"id": "anecdote-char-015-01", "title": "Rejected by the Author", "body": "A clerk once brought Solen a returned draft and asked, carefully, whether the Archivist knew that the rejected writer was also the Archivist. Solen said yes, and that the writer had been told about the dates before. The corrected draft arrived the next morning. It was accepted with one comment: \"Better. S.\""}], "fieldNotes": [], "observations": [], "meta": {"team": "Archives Division", "owner": "Archives Division", "creator": "Comms Officer Nila", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-016', 'character', $t$Lina$t$, '',
    $t$The cartographer behind the Atlas of Gemora, who believes a map is a letter with a date on it.$t$,
    $t$Lina draws a world that will not hold still. Silt bars grow, sills break, channels trade places in a night, and the Atlas of Gemora has to be right on the morning somebody needs it. She puts the date on every sheet in larger letters than the title.

She was raised on Lirang Isle in a family that had come from old Banjarbaru, and her first maps were of the landing stairs, redrawn each week as the tide took and returned the lowest step. She still does the stairs whenever she is home. The set now fills a drawer and is the longest unbroken record of water level the Institute has.

Her rule is that nobody maps a place from the office. She has walked the blind path below the Bayan spires, crossed the Weft braids with a courier's fourteen sheets under her arm, and sampled the western edge of the Scorched Wastes in a mask that did not fit. Where she could not go, the sheet says so. The inner ring of Forbidden Sector 7 is drawn as a circle with nothing in it, and a note: "not seen by me."

She keeps old names beside new ones. Someone, she says, may still be trying to find the way back.$t$,
    $t${"race": "Human", "occupation": "Cartographer - Geo-Cartography", "height": "Not on file", "traits": ["Restless", "Precise", "Curious"], "likes": ["Coastlines", "Pencil stubs", "Being proved wrong on site"], "dislikes": ["Straight borders", "Maps without dates", "Being told a place is empty"], "accentColor": "#3E7C8C", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-029", "date": "Ongoing", "title": "Atlas of Gemora", "description": "Principal cartographer of the standing survey, including the coast revisions around Lirang."}, {"id": "ctr-030", "date": "Ongoing", "title": "The Stair Drawings", "description": "A weekly record of the Lirang landing stairs, now used as a water-level reference."}], "anecdotes": [{"id": "anecdote-char-016-01", "title": "A Correction from a Goat", "body": "Lina once spent two days arguing with a herder at Mara Sill about where a trail went. The herder said it turned left at the split rock. Her survey said right. On the third morning a goat walked past them both and turned left. Lina erased the line, drew the new one, and entered the goat in the sheet credits. The Geo Division has declined to remove it."}], "fieldNotes": [], "observations": [], "meta": {"team": "Geo Division", "owner": "Geo Division", "creator": "Archivist Solen", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-017', 'character', $t$Rho-7$t$, '',
    $t$Engineer of record for much of Morneven's heavy hardware, known only by a workbench number.$t$,
    $t$Rho-7 is a workbench. It stands in the seventh bay of the Rho row in the Engineering hall, and at some point the person who worked there began signing drawings with its number. When Personnel asked for a proper name, the form came back with "Rho-7" written in the space, very neatly. It has been the legal entry ever since.

The drawings are not in question. The AREX-V4 core, the Goshawk missile and a long list of the systems fitted to the ECLIPSE airframe carry the Rho-7 mark, and so does the set of rules that comes with each: what it is for, what it must never be used for, and where to stand. Mechanics trust a Rho-7 drawing because it assumes they are tired and in a hurry.

Rho-7 and Rex Ashford have worked across the same aisle for years and disagree about nearly everything. Rex builds a thing to find out how it fails. Rho-7 writes down how it will fail and then builds the version after that. Each privately credits the other with keeping people alive.

Rho-7 speaks little and leaves notes instead. They are short, polite and usually taped to the exact place where someone was about to make a mistake.$t$,
    $t${"race": "Undisclosed", "occupation": "Weapons and Airframe Engineer - Engineering", "height": "Not on file", "traits": ["Methodical", "Private", "Quietly funny"], "likes": ["Tolerances", "Night shifts", "Labeling things correctly"], "dislikes": ["Being asked for a real name", "Unlabeled switches", "Applause"], "accentColor": "#5F6B7A", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-031", "date": "Ongoing", "title": "ECLIPSE Systems Integration", "description": "Engineer of record for the AREX-V4 Aetherium Core and associated weapon systems."}, {"id": "ctr-032", "date": "Ongoing", "title": "Tired Hands Standard", "description": "Requires every drawing to be readable by a mechanic at the end of a double shift."}], "anecdotes": [{"id": "anecdote-char-017-01", "title": "The Name Day", "body": "The Engineering hall once decided to hold a name day for Rho-7, on the theory that this would force an answer. There was a cake with a blank space on it and a pen of icing beside it. Rho-7 thanked everyone, picked up the pen and wrote \"do not lean on this table\". The table collapsed eleven minutes later under someone from Accounts. The cake had already been moved."}], "fieldNotes": [], "observations": [], "meta": {"team": "Engineering", "owner": "Engineering", "creator": "Archivist Solen", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-018', 'character', $t$Dr. Vey$t$, '',
    $t$Fae-touched biologist who wrote most of the creature catalogue and insists on describing what is there.$t$,
    $t$Dr. Vey grew up in the Verdant Hollows, where a child is taught to sit still near an animal long before being taught its name. The creature catalogue is largely Vey's work, and it reads like the work of someone who sat still. It gives the danger plainly. It also says what the thing eats, when it sleeps and what it does when nobody is threatening it.

This causes friction. Institute doctrine studies an anomaly in order to find its Fracture Point. Vey has supplied more of those than anyone and has never argued against using them. But the reports always begin a page earlier than Field would like, and the page is always about how to avoid the fight. Garnet is said to read that page twice.

Like many Fae-touched, Vey is pained by refined metal and works with tools of bone, glass and wood. The laboratory is quiet for that reason, and visitors leave their buckles at the door.

In moth season Vey is hard to find. The Lantern Moths cross the canopy for a few nights, and the head of Field Biology can be seen lying in the grass underneath them, taking notes with eyes closed, which is explained to new assistants as listening.$t$,
    $t${"race": "Demi-human (Fae-touched)", "occupation": "Head of Field Biology - Bio-Research", "height": "Not on file", "traits": ["Gentle", "Unsentimental", "Observant"], "likes": ["Moth season", "Long grass", "Correct field sketches"], "dislikes": ["Iron tools", "The word \"monster\"", "Trophies"], "accentColor": "#5E8C61", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-033", "date": "Ongoing", "title": "Creature Catalogue", "description": "Principal author of the standing entries on Gemora fauna and anomalies."}, {"id": "ctr-034", "date": "Ongoing", "title": "The First Page", "description": "Added avoidance guidance to the front of every hostile-creature dossier."}], "anecdotes": [{"id": "anecdote-char-018-01", "title": "Three Hundred Words on a Beetle", "body": "Field once requested an urgent assessment of a creature blocking a supply path. Vey sent back three hundred words on its shell, its diet and its remarkable patience as a parent. The squad leader wrote again to ask how to remove it. The reply was one line: \"Wait until noon. She will take them to the water.\" At noon a beetle the size of a cart stood up and left, with nineteen smaller ones behind it."}], "fieldNotes": [], "observations": [], "meta": {"team": "Bio-Research", "owner": "Bio-Research", "creator": "Archivist Solen", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-019', 'character', $t$Bren$t$, '',
    $t$Quartermaster of Morneven's stores and the person who knows what a promise weighs.$t$,
    $t$Quartermaster Bren can tell how many days of food are in a storehouse by the sound of a knock on its door. The skill is not in any manual. Bren learned it as an apprentice, in a lean winter, from a keeper who did not want the children in the corridor to hear the number said aloud.

Logistics runs on two books. One lists what has been sent. The other, which Bren began, lists what has been promised and to whom. The second book is shorter, and it is the one Bren opens first each morning.

Two of the stranger files in the archive are also Bren's: the one on Forbidden Sector 7 and the one on Sola. The first is there because somebody had to work out what the perimeter costs to feed, crew and repair, every quarter, without end. The second began as a stock report. Too many drumsticks were leaving the Pantry, and Bren went down to find the thief. The report runs to several pages, grows steadily more respectful, and closes with a request for a larger freezer.

Bren keeps a sealed Secret box on the desk, as the rules require. A second is kept in the drawer, for whoever comes in having had a bad day.$t$,
    $t${"race": "Human", "occupation": "Quartermaster - Logistics", "height": "Not on file", "traits": ["Unflappable", "Blunt", "Generous in private"], "likes": ["Full shelves", "Early risers", "Fried chicken, professionally"], "dislikes": ["Round numbers", "\"Just this once\"", "Empty boxes put back on the shelf"], "accentColor": "#B7791F", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-035", "date": "Ongoing", "title": "The Promise Ledger", "description": "Introduced a standing record of supplies promised, reviewed daily ahead of supplies sent."}, {"id": "ctr-036", "date": "Ongoing", "title": "Sector 7 Sustainment File", "description": "Set out the continuing cost of keeping the perimeter supplied and staffed."}], "anecdotes": [{"id": "anecdote-char-019-01", "title": "The Knock", "body": "An inspector from Executive refused to believe the story about the door. Bren knocked once on Storehouse Two and said nineteen days. The count took all afternoon and came to twenty. Bren frowned, went in, and came out with a clerk who had been asleep behind the rice. \"Nineteen,\" said Bren, \"and him.\""}], "fieldNotes": [], "observations": [], "meta": {"team": "Logistics Division", "owner": "Logistics Division", "creator": "Archivist Solen", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-020', 'character', $t$Cmdr. Halen$t$, '',
    $t$Field commander who counts a mission by who came back, and who once canceled the operation that carried their own signature.$t$,
    $t$Commander Halen has a habit that new squads notice on the first day. Before any briefing starts, Halen counts the people in the room, and says the number. After the mission Halen counts again. Nothing else is discussed until the two numbers have been compared.

Halen's name is on Operation Nightfall, the defensive barrier that was planned, funded and then canceled. The project would have worked. Halen has never said otherwise. It would also have turned the leylines under several villages into a weapon, and the commander who proposed it was the one who drove out to those villages, listened for a week and came back to ask for it to be stopped. Diplomacy did the rest. Halen keeps the first page of the plan pinned inside a locker door.

These days the commander divides time between Field and the engineering bays, where someone must decide whether a machine is ready to have a person inside it. Halen opened the first file on Rex Ashford. Its summary reads: "Brilliant. Do not leave alone with a deadline."

Squads repeat a phrase of Halen's, usually when a plan has begun to sound exciting: "Tell me again, but boring."$t$,
    $t${"race": "Human", "occupation": "Field Commander - Field Operations", "height": "Not on file", "traits": ["Steady", "Skeptical", "Loyal to crews"], "likes": ["Short briefings", "Boots by the door", "Plans with an exit"], "dislikes": ["Heroics", "Maps without contours", "Being saluted indoors"], "accentColor": "#8C3B3B", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-037", "date": "63 YAR", "title": "Withdrawal of Operation Nightfall", "description": "Requested the cancellation of an operation they had authored, following consultation with the settlements affected."}, {"id": "ctr-038", "date": "Ongoing", "title": "The Two Counts", "description": "Head count before and after every deployment, now routine across Field Operations."}], "anecdotes": [{"id": "anecdote-char-020-01", "title": "Tell Me Again, but Boring", "body": "A young squad leader once briefed a river crossing with the words \"daring\", \"lightning\" and \"at the last possible second\". Halen asked for it again, but boring. The second version had a rope in it. The third had two ropes and lunch. The third was approved, and the crossing is remembered by everyone who took part as completely uneventful. The squad leader was promoted for it."}], "fieldNotes": [], "observations": [], "meta": {"team": "Field Operations", "owner": "Field Operations", "creator": "Archivist Solen", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-021', 'character', $t$Lt. Korr$t$, '',
    $t$Lieutenant who leads the teams mapping beams that nobody can see.$t$,
    $t$A Heliograph beam makes no sound and shows no light. Lieutenant Korr leads the crews who find out where it is. Project SOLSTICE sends them to each plateau where a Spire has been reported, and they are in place before dawn, because after dawn is too late.

The method is simple and has never become comfortable. The crew lies behind cover and pushes a long pole, hung with strips of damp cloth, out across the slope. Where the cloth dries all at once, there is a beam. Korr always holds the pole on the first pass. This is not in the procedure. When asked, the lieutenant says the pole is badly balanced and takes some getting used to.

Two handlers died before the registry existed. Neither had been told what stood on the ridge above them. Their names are written on the inside cover of every SOLSTICE logbook, and Korr has each new crew member read them aloud on the first morning.

The registry now lists more than three hundred Spires. A good number were found by asking. At Bayan Mirror, Korr sat with the herders for three nights and learned the songs that name each slope and the hour to leave it. The songs were more accurate than the survey, and the survey was corrected.$t$,
    $t${"race": "Human", "occupation": "Survey Lead, Project SOLSTICE - Mechanic Corps", "height": "Not on file", "traits": ["Punctual", "Superstitious", "Brave in small ways"], "likes": ["Sunrise, from behind a rock", "Herders’ songs", "Good rope"], "dislikes": ["Being late", "Invisible hazards", "Shiny buttons"], "accentColor": "#C08A3E", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-039", "date": "Ongoing", "title": "SOLSTICE Field Method", "description": "Developed the damp-cloth sweep used to locate active beam paths from cover."}, {"id": "ctr-040", "date": "Ongoing", "title": "The Inside Cover", "description": "Began the practice of reading the names of the two lost handlers to each new crew."}], "anecdotes": [{"id": "anecdote-char-021-01", "title": "Badly Balanced", "body": "A mechanic who admired the lieutenant once stayed up all night rebalancing the survey pole as a surprise. It was, everyone agreed, now perfect. Korr thanked the mechanic warmly, took the pole on the first pass anyway, and that evening was seen quietly tying a stone to one end."}], "fieldNotes": [], "observations": [], "meta": {"team": "Mechanic Corps", "owner": "Mechanic Corps", "creator": "Eng. Tassia", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-022', 'character', $t$Tassia$t$, '',
    $t$Mecha Forge engineer who builds machines around the people who will have to live inside them.$t$,
    $t$Tassia will not start a frame until she has met whoever will wear it. She asks how they sit, which shoulder they favor and what they do when they are frightened. The answers go into the drawings. A pilot once found that a handle had been set exactly where her left hand went whenever she lost her balance. She had never mentioned it.

She learned the trade in the tide mills at Opal Sound, where a wheel that breaks at low water has to be mended before the sea returns. It left her with a dislike of anything that cannot be opened. Every machine from her bench can be stripped with three tools, and she lists them on the inside of the first panel.

Her hardest client was Marine, who does not visit Morneven, fill in forms or answer questions. Tassia took a folding chair to the coast and sat there for most of a month. She did not call out. On some evenings the water near her feet took a shape, held it for a moment and let it fall, and she drew what she saw. Rho-7 designed the escort frame itself. The fit came from those drawings. It waits at a coastal depot, for use if Marine should ever want it. Tassia services it twice a year and has never asked whether it has been worn.$t$,
    $t${"race": "Human", "occupation": "Mecha Forge Engineer - Mechanic Corps", "height": "Not on file", "traits": ["Warm", "Stubborn", "Good with her hands"], "likes": ["Sea air", "Welds that can be repaired", "Listening to engines"], "dislikes": ["Sealed housings", "Being rushed", "Designs made without the wearer"], "accentColor": "#3F6FA3", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-041", "date": "Ongoing", "title": "Wearer-First Drafting", "description": "Requires a meeting with the wearer before any frame design begins."}, {"id": "ctr-042", "date": "Ongoing", "title": "Three-Tool Rule", "description": "Every Mecha Forge frame can be opened and repaired in the field with three listed tools."}], "anecdotes": [{"id": "anecdote-char-022-01", "title": "The Chair", "body": "When Tassia finally packed up on the coast, she found that the tide had left something on the seat of her folding chair: a flat stone, worn in the middle, exactly the width of her hand. It fits the grip of the escort frame better than the part she had made. She has never filed a report on this. The change log says only \"grip revised, client feedback\"."}], "fieldNotes": [], "observations": [], "meta": {"team": "Mechanic Corps", "owner": "Mechanic Corps", "creator": "Lt. Korr", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-023', 'character', $t$Nila$t$, '',
    $t$Communications officer whose voice most of Gemora knows and whose face it does not.$t$,
    $t$In a great many settlements people would recognize Nila at once, provided she said something. She has read the evening traffic for years, and her voice reaches relay stations where no one from Morneven has ever set foot. Children at Aurora Pier are said to play a game in which one of them is Nila and the others are weather.

She comes from Weft Cape, where the winter radio chain begins. Her mother was a keeper there. Nila could read out the river before she could read a book, and she brought the southern habits with her: the water first, then the weather, then everything else.

As an officer she looks after the traffic carried on the Violet Veil, which has room for text and a little sound and nothing to spare. She writes messages the way other people pack for a long walk. A trainee's first exercise is to cut an evacuation notice down to nine words. The second is to find out which of the nine a frightened person would not hear.

She also keeps Sora's file, and is one of the few officers who never needed the reminder to address her as a lady. The two take tea. What they talk about is not in the record, because Sora asked, and Nila simply wrote "tea".$t$,
    $t${"race": "Human", "occupation": "Communications Officer - Communications", "height": "Not on file", "traits": ["Calm voice", "Quick", "Sentimental about radios"], "likes": ["Clear nights", "Call signs", "The first voice of the evening"], "dislikes": ["Dead air", "Shouting", "Messages marked \"urgent\" that are not"], "accentColor": "#8A5FA8", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-043", "date": "Ongoing", "title": "The Nine-Word Standard", "description": "Emergency notices reduced to nine words, tested for how much is heard under stress."}, {"id": "ctr-044", "date": "Ongoing", "title": "Evening Traffic", "description": "Daily reading of conditions and messages for the relay stations."}], "anecdotes": [{"id": "anecdote-char-023-01", "title": "Dead Air", "body": "One winter a mast failed in the middle of the evening reading and Nila was cut off after the words \"and now, to all stations,\". It took forty minutes to repair. She came back on, said \"good night,\" and closed the log. For the rest of the season keepers all along the Relay signed off to one another with a pause of exactly the same kind."}], "fieldNotes": [], "observations": [], "meta": {"team": "Communications", "owner": "Communications", "creator": "Writer Solen", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('char-024', 'character', $t$Dr. Aelis Vance$t$, '',
    $t$Lead researcher of Project Aethon, building an engine for a journey she does not expect to make.$t$,
    $t$When the old world ended, those who could afford to leave did so. The Ark fleet went up and did not look back, and on Gemora the idea of a ship that goes to the stars has carried a bad taste ever since. Dr. Aelis Vance has given her working life to building the engine for one.

She understands the objection. It is written above her blackboard, in her own hand: "Who is this for?" Her answer has not changed since the project was chartered. A door that only opens for the rich is a wall. She wants to build a door. Every design decision on Aethon is tested against that line, and several faster ones have failed it.

The drive has to hold a stable envelope across the Void Rifts, using leyline harmonics and a reaction nobody would care to have in the same room. Progress is slow, and Vance reports it slowly. Her updates begin with what went wrong. The Executive office found this alarming for about a year, and now reads her numbers before anyone else's.

She expects the first crossing to be made by someone not yet born. On open days she lets children draw on the lower half of the blackboard, and she works around the drawings until they fade by themselves.$t$,
    $t${"race": "Human", "occupation": "Lead Researcher, Project Aethon - Propulsion Division", "height": "Not on file", "traits": ["Driven", "Honest about failure", "Forgets lunch"], "likes": ["Old star charts", "Chalk", "Questions from children"], "dislikes": ["The word \"impossible\"", "The word \"guaranteed\"", "Closed windows"], "accentColor": "#4C6FB1", "headerImage": "", "skills": [], "contributions": [{"id": "ctr-045", "date": "Ongoing", "title": "Project Aethon", "description": "Lead researcher since the project was chartered."}, {"id": "ctr-046", "date": "Ongoing", "title": "What Went Wrong", "description": "Opens every progress report with failures, a format since adopted by other research teams."}], "anecdotes": [{"id": "anecdote-char-024-01", "title": "The Lower Half", "body": "During an inspection, a board member pointed to a curve on the blackboard and praised its elegance. Vance said that it was a duck. The board member asked what the duck represented. Vance considered this for some time, said \"patience,\" and moved on to the harmonics. The duck was still there at the next inspection, and the board member greeted it."}], "fieldNotes": [], "observations": [], "meta": {"team": "Propulsion Division", "owner": "Propulsion Division", "creator": "Archivist Solen", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Personnel Files", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 50, "intelligence": 50, "charisma": 50, "stealth": 50, "perception": 50, "detail": {"combat": {"strength": 50, "defense": 50, "agility": 50, "endurance": 50, "adaptation": 50}, "intelligence": {"iq": 50, "eq": 50, "sq": 50}, "charisma": {"persuasion": 50, "intimidation": 50, "manipulation": 50}, "stealth": {"presenceControl": 50, "silence": 50, "environmentControl": 50, "visualMasking": 50}, "perception": {"acuity": 50, "focus": 50, "intuition": 50}}}}$t$::jsonb),
  ('crea-011', 'creature', $t$The Voidborn$t$, $t$Metamorphic$t$,
    $t$Dark, rough-shaped intruders that gather where leylines run thin and settle over anything that gives off warmth, sound or signal.$t$,
    $t$The Voidborn are among the names that come up most often in Morneven's border reports, and among the least often seen. The archive uses the word for a family rather than a single animal. What its members share is a signature: a steady drop in leyline energy, as if somebody had opened a door in the ground and left it open. The body that follows is dark, roughly made, and not the same twice.

They do not hunt in the usual sense. A Voidborn settles over whatever is giving off warmth, sound or signal, and stays until it stops. The livestock go quiet first. Then the radio does. A settlement that has had a warning loses a night's sleep and a few lamps. A settlement that has not may lose a great deal more.

 -  WHERE THEY COME FROM - 
Nobody has proved it. The first confirmed sighting dates from the Reclamation years, and the people who reported it were not believed until there was a second. Researchers think a thin leyline can part a little, in the same way that the great Void Rifts lie open between planetary systems, and that something comes through. The Archive Corps files this as the likely explanation. It does not file it as the answer.

 -  HOW THEY ARE KEPT OUT - 
Living leylines turn them away. The trees of the Verdant Hollows are the best defense on record, and no Voidborn has been seen inside that forest. Elsewhere the work falls to the Voidborn Anomaly Scanner, which reads the signature from up to 500 kilometers off and gives a district time to act. The order that goes out is short: lamps low, radios off, doors shut, stay together. When the scanner clears, a bell is rung, because by then nobody trusts a radio.

GEC files most Voidborn as Metamorphic. If one has to be engaged, it is met with High-Intensity Suppression before it can change shape. Field would rather the lamps had gone out in time.

 -  THE EASTERN BORDER - 
Incursions have always been heaviest along the Eastern Border. Operation Nightfall was drawn up to stop them with a barrier of weaponized leylines, and in 63 YAR it was canceled after the settlements whose ground it needed had been asked. They settled on something slower with the Long Relay: shared watches, open shelters, and a promise that a warning sent by one is passed on by all. The Voidborn still come. There are fewer people in the way when they do.$t$,
    $t${"dangerLevel": 4, "habitat": "Thin leylines, chiefly along the Eastern Border", "accentColor": "#5B4B8A", "headerImage": "", "skills": [], "traits": ["Formless", "Drawn to signal", "Patient"], "instincts": ["Settle over warmth", "Follow a radio carrier", "Leave when the source stops"], "aversions": ["Living leylines", "Verdant Hollows trees", "Darkened, silent houses"], "fieldNotes": [{"id": "fn-crea-011-01", "title": "The Bell Afterward", "body": "Contact at dusk, clear by four. We sat in the shelter with the lamps out and the radio in a biscuit tin. When the bell went a small boy asked if we could do it again tomorrow. His mother said no."}], "observations": [{"id": "ob-crea-011-01", "title": "Where It Had Been", "body": "It had settled over the pump house until the pump ran down, and then it left. The metal was cold enough to stick to a glove. The dog that lives there came out from under the porch an hour later, unhurt and very offended."}], "meta": {"team": "Bio-Research", "owner": "Bio-Research", "creator": "Dr. Vey", "license": "Morneven Internal Canon License", "designer": "Concept Artist Kiri", "sourceUrl": "https://morneven.local/archive", "startedAt": "2026-12-26", "completedAt": "2026-12-26", "approvedAt": "2026-12-26", "approvedBy": "Director Moonveil", "patchNotes": [{"date": "2026-12-26", "notes": "Initial canon entry.", "version": "1.0"}], "projectName": "Bestiarum Gemora", "collaborators": ["Archivist Solen"]}, "stats": {"combat": 74, "cognition": 74, "predation": 74, "senses": 74, "ferocity": 74, "detail": {"combat": {"strength": 74, "defense": 74, "agility": 74, "endurance": 74, "adaptation": 74}, "cognition": {"problemSolving": 74, "memory": 74, "instinct": 74}, "predation": {"ambush": 74, "camouflage": 74, "quietude": 74, "trapping": 74}, "senses": {"tracking": 74, "detection": 74, "awareness": 74}, "ferocity": {"intimidation": 74, "dominance": 74, "hostility": 74}}}}$t$::jsonb)
) AS v(id, category, name, type, short_desc, full_desc, metadata)
WHERE EXISTS (SELECT 1 FROM "LoreItem");

INSERT INTO "LoreItem" ("id", "category", "name", "type", "thumbnail", "shortDesc", "fullDesc", "metadata", "createdAt", "updatedAt")
SELECT id, category::"EntityType", name, type, '', short_desc, full_desc, metadata, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP FROM canon_new
ON CONFLICT DO NOTHING;

INSERT INTO "ContentMetric" ("id", "entityType", "entityId", "updatedAt")
SELECT 'metric-' || category || '-' || id, category::"EntityType", id, CURRENT_TIMESTAMP FROM canon_new
ON CONFLICT DO NOTHING;

-- 7. Projects

UPDATE "Project" SET "fullDesc" = replace("fullDesc", $t$and the Eastern Coalition designed$t$, $t$and the Long Relay designed$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'proj-004' AND position($t$and the Eastern Coalition designed$t$ IN "fullDesc") > 0;

UPDATE "Project" SET "fullDesc" = replace("fullDesc", $t$Early simulations show a 73% success rate for grassland restoration within a 5-year timeline.$t$, $t$Early simulations show a 73% success rate for grassland restoration within a 5-year timeline. The first living results are small and real: a few test plots of grass on the western edge of the Wastes, near Cinderose, have held through their first dry season. The rest of the Wastes remain bare.$t$), "updatedAt" = CURRENT_TIMESTAMP
WHERE "id" = 'proj-005' AND position($t$Early simulations show a 73% success rate for grassland restoration within a 5-year timeline.$t$ IN "fullDesc") > 0;

UPDATE "Project" SET "status" = 'OnProgress', "updatedAt" = CURRENT_TIMESTAMP WHERE "id" = 'proj-005' AND "status" = 'Completed';

UPDATE "Project" AS p SET "meta" = (p."meta" - v.drop) || v.patch, "updatedAt" = CURRENT_TIMESTAMP
FROM (VALUES
  ('proj-001', ARRAY['completedAt']::text[], $t${"projectName": "Project Aethon", "team": "Propulsion Division", "startedAt": "2025-08-12"}$t$::jsonb),
  ('proj-002', ARRAY['completedAt']::text[], $t${"projectName": "Worldshard Engine"}$t$::jsonb),
  ('proj-003', ARRAY['completedAt']::text[], $t${"projectName": "Stellarum Archives"}$t$::jsonb),
  ('proj-004', ARRAY['completedAt']::text[], $t${"projectName": "Operation Nightfall", "team": "Field Operations", "startedAt": "2024-06-18"}$t$::jsonb),
  ('proj-005', ARRAY['completedAt']::text[], $t${"projectName": "Genesis Protocol"}$t$::jsonb),
  ('proj-006', ARRAY['completedAt']::text[], $t${"projectName": "Project SOLSTICE"}$t$::jsonb),
  ('proj-007', ARRAY['completedAt']::text[], $t${"projectName": "Pantry Continuity Initiative", "creator": "Quartermaster Bren", "designer": "Quartermaster Bren", "owner": "Logistics Division", "team": "Logistics Division"}$t$::jsonb),
  ('proj-008', ARRAY['completedAt']::text[], $t${"projectName": "Pillar Doctrine Review", "creator": "Archivist Solen", "designer": "Archivist Solen", "owner": "Board of Trustees", "team": "Board of Trustees"}$t$::jsonb)
) AS v(id, drop, patch)
WHERE p."id" = v.id AND jsonb_typeof(p."meta") = 'object';

-- 8. News and field map. Kael Vorthane was retired from canon, so his announcement goes too.

UPDATE "News" SET "text" = replace("text", $t$Genesis Protocol enters planning phase$t$, $t$Genesis Protocol reports first growth near Cinderose$t$)
WHERE "id" = 'news-004' AND position($t$Genesis Protocol enters planning phase$t$ IN "text") > 0;

UPDATE "News" SET "body" = replace("body", $t$along the outer Coral Reach.$t$, $t$along the outer Coral Reach, off Saltspire Haven.$t$)
WHERE "id" = 'news-007' AND position($t$along the outer Coral Reach.$t$ IN "body") > 0;

DELETE FROM "News" WHERE "id" = 'news-002' AND "text" = 'New character concept art released: Kael Vorthane';

UPDATE "MapMarker" SET "description" = $t$Frontline fortress facing Forbidden Sector 7. Full services and resupply available.$t$ WHERE "id" = 'mk-001' AND "description" = $t$Morneven Institute primary HQ. Full services and resupply available.$t$;

UPDATE "MapMarker" SET "description" = $t$Headquarters cold-storage and Secret-box distribution hub. Frequent Sola visits.$t$ WHERE "id" = 'mk-006' AND "description" = $t$Citadel cold-storage and Secret-box distribution hub. Frequent Sola visits.$t$;

-- The published atlas carries its own copy of Lirang Isle. Publish a new version that changes
-- only the old sentence and danger level, and keeps every position the author drew.
INSERT INTO "MapAtlasRevision" ("revision", "edits", "note", "authorId", "authorName")
SELECT r."revision" + 1, jsonb_set(r."edits", '{sites,set}', (
  SELECT jsonb_agg(CASE WHEN e->>'id' = 'lira' THEN e || '{"desc": "Morneven Institute’s principal campus and headquarters stand above the salt line near Banjarbaru. Its seed vault and landing stairs are protected from the changing tide; mudskippers shelter below.", "danger": 1}'::jsonb ELSE e END ORDER BY n)
  FROM jsonb_array_elements(r."edits"#>'{sites,set}') WITH ORDINALITY AS t(e, n)
)), 'Lirang Isle is headquarters', 'canon-review', 'Canon review'
FROM (SELECT * FROM "MapAtlasRevision" ORDER BY "revision" DESC LIMIT 1) r
WHERE r."edits"#>'{sites,set}' @> '[{"id": "lira", "desc": "The Banjarbaru branch keeps a seed vault above the salt line. Mudskippers shelter under its landing stairs."}]';

-- 9. Tell desktop clients. Same record shape as appendSyncChange in the sync service.

INSERT INTO "SyncChange" ("operationId", "entity", "entityId", "action", "record")
SELECT 'canon-review-20261226-' || l."id", 'lore', l."id", 'upsert',
  (coalesce(l."metadata", '{}'::jsonb) - ARRAY['discussions', 'views', 'stars', 'likes', 'dislikes', 'viewerReaction', 'viewerStarred'])
  || jsonb_build_object('id', l."id", 'thumbnail', coalesce(l."thumbnail", ''), 'shortDesc', l."shortDesc", 'fullDesc', l."fullDesc", 'docs', d.docs)
  || CASE l."category"
    WHEN 'creature' THEN jsonb_build_object('name', l."name", 'classification', coalesce(l."type", ''), 'loreCategory', 'creatures')
    WHEN 'character' THEN jsonb_build_object('name', l."name", 'type', coalesce(l."type", ''), 'loreCategory', 'characters')
    WHEN 'event' THEN jsonb_build_object('title', l."name", 'category', coalesce(l."type", ''), 'loreCategory', 'events')
    WHEN 'other' THEN jsonb_build_object('title', l."name", 'category', coalesce(l."type", ''), 'loreCategory', 'other')
    WHEN 'place' THEN jsonb_build_object('name', l."name", 'type', coalesce(l."type", ''), 'category', coalesce(l."type", ''), 'loreCategory', 'places')
    ELSE jsonb_build_object('name', l."name", 'type', coalesce(l."type", ''), 'category', coalesce(l."type", ''), 'loreCategory', 'technology')
  END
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
WHERE l."updatedAt" = CURRENT_TIMESTAMP::timestamp(3)
ON CONFLICT ("operationId") DO NOTHING;

INSERT INTO "SyncChange" ("operationId", "entity", "entityId", "action", "record")
SELECT 'canon-review-20261226-' || p."id", 'project', p."id", 'upsert', jsonb_strip_nulls(jsonb_build_object(
  'id', p."id", 'title', p."title",
  'status', CASE p."status" WHEN 'OnProgress' THEN 'On Progress' WHEN 'OnHold' THEN 'On Hold' ELSE p."status"::text END,
  'thumbnail', p."thumbnail", 'headerImage', p."meta"->'headerImage', 'shortDesc', p."shortDesc", 'fullDesc', p."fullDesc",
  'patches', (SELECT coalesce(jsonb_agg(jsonb_build_object('version', x."version", 'date', to_char(x."patchDate", 'YYYY-MM-DD'), 'notes', x."notes") ORDER BY x."patchDate" DESC), '[]'::jsonb) FROM "ProjectPatch" x WHERE x."projectId" = p."id"),
  'docs', p."docs", 'archived', p."archived", 'contributor', p."contributor", 'meta', p."meta", 'features', coalesce(p."meta"->'features', '[]'::jsonb)
))
FROM "Project" p
WHERE p."updatedAt" = CURRENT_TIMESTAMP::timestamp(3)
ON CONFLICT ("operationId") DO NOTHING;

COMMIT;
