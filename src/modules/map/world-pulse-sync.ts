import { EntityType, MediaType, Prisma, Role } from '@prisma/client';
import { z } from 'zod';
import { env } from '../../config/env.js';
import { prisma } from '../../config/prisma.js';
import { verifyCanonicalAuthorship } from '../canon-sync/service.js';
import { appendSyncChange } from '../sync/service.js';
import { normalizeLoreMetadata } from '../../utils/lore-contract.js';
import { entityTypeToCategory, serializeLoreItem } from '../../utils/serializers.js';

// Tiered classification rules for World Pulse -> Morneven DB sync.
// Tier 1 (live telemetry only): weather, markets, planting, migration, migration_wave, crossing_closed/open, food_watch/recovered
// Tier 2 (auto-synced News briefings): shocks, strikes/looting, diplomacy, Code Aurora drill, major observances
// Tier 3 (canonical LoreItem event): critical shocks, critical diplomacy changes, or Author-promoted / Author-triggered shocks

export const pulseEventSchema = z.object({
  id: z.string().min(1).max(160),
  tick: z.number().int(),
  date: z.string().min(1).max(120),
  kind: z.string().min(1).max(80),
  scope: z.string().optional().default('regional'),
  target: z.string().optional().default('gemora'),
  cause_event_id: z.string().optional(),
  severity: z.string().optional().default('info'),
  message: z.string().min(1).max(1000)
});

export type PulseEventRecord = z.infer<typeof pulseEventSchema>;

const TIER2_EXACT_KINDS = new Set([
  'social_strike',
  'social_looting',
  'diplomacy_change',
  'drill'
]);

const MAJOR_OBSERVANCE_HINTS = [
  'Day of Light',
  'Day of First Cover',
  'Cataloguing Day',
  'Decennial Charter Review',
  'Returning Oars',
  'Institute Day',
  'Charter Reading'
];

export function classifyPulseEventTier(ev: PulseEventRecord): 1 | 2 | 3 {
  if (!ev.message || ev.message.includes('[L')) return 1;
  const sev = (ev.severity || '').toLowerCase();
  if (ev.kind === 'social_looting' || (sev === 'critical' && (ev.kind.startsWith('shock_') || ev.kind === 'diplomacy_change'))) {
    return 3;
  }
  if (ev.kind.startsWith('shock_') || TIER2_EXACT_KINDS.has(ev.kind)) {
    return 2;
  }
  if (ev.kind === 'observance' && MAJOR_OBSERVANCE_HINTS.some((hint) => ev.message.includes(hint))) {
    return 2;
  }
  return 1;
}

export function deterministicPulseNewsId(eventId: string): string {
  return `pulse-news-${eventId.replace(/[^a-zA-Z0-9_-]/g, '_').slice(0, 100)}`;
}

export function deterministicPulseEventLoreId(eventId: string): string {
  return `pulse-evt-${eventId.replace(/[^a-zA-Z0-9_-]/g, '_').slice(0, 100)}`;
}

const REGION_PLACE_FALLBACK: Record<string, string> = {
  iron: 'place-001',
  wastes: 'place-002',
  hollows: 'place-003',
  sector: 'place-004',
  lira: 'place-008',
  lumen: 'place-009',
  briar: 'place-010',
  nine: 'place-011',
  meratus: 'place-012',
  kaia: 'place-013',
  mara: 'place-014',
  quetzal: 'place-015',
  alto: 'place-016',
  sambas: 'place-017',
  isle: 'place-018',
  opal: 'place-019',
  reed: 'place-020',
  volga: 'place-021',
  kuro: 'place-022',
  bayan: 'place-023',
  weft: 'place-024',
  rime: 'place-025',
  sable: 'place-026',
  aurora: 'place-027',
  south: 'place-028',
  dune: 'place-029',
  rose: 'place-030',
  pampa: 'place-031',
  tideglass: 'place-032',
  nacre: 'place-033',
  serein: 'place-034',
  hush: 'place-035',
  lantern: 'place-036',
  rift: 'place-037',
  ice: 'place-038'
};

const PLACE_REGION_FALLBACK: Record<string, { regionId: string; isFacility?: boolean }> = {
  ...Object.fromEntries(Object.entries(REGION_PLACE_FALLBACK).map(([regionId, placeId]) => [placeId, { regionId }])),
  'place-005': { regionId: 'lira', isFacility: true },
  'place-006': { regionId: 'lira', isFacility: true },
  'place-007': { regionId: 'lira', isFacility: true }
};

function thumbnailForKind(kind: string): string {
  if (kind.startsWith('shock_')) return '/gemora/media/event-incident.svg';
  if (kind === 'social_strike' || kind === 'social_looting') return '/gemora/media/event-incident.svg';
  if (kind === 'diplomacy_change') return '/gemora/media/event-charter.svg';
  if (kind === 'observance' || kind === 'drill') return '/gemora/media/event-observance.svg';
  return '/gemora/media/event-redevelopment.svg';
}

function titleForPulseEvent(ev: PulseEventRecord): string {
  const short = ev.message.length > 96 ? `${ev.message.slice(0, 93)}...` : ev.message;
  if (ev.kind.startsWith('shock_')) return `[World Pulse] ${short}`;
  if (ev.kind === 'diplomacy_change') return `[Compact Dispatch] ${short}`;
  if (ev.kind === 'social_strike' || ev.kind === 'social_looting') return `[Civic Alert] ${short}`;
  if (ev.kind === 'drill') return `[Code Aurora] ${short}`;
  return `[Calendar] ${short}`;
}

async function resolveSystemAuthorId() {
  const author = await prisma.user.findFirst({ where: { username: { equals: 'author', mode: 'insensitive' } }, select: { id: true } });
  if (author) return author.id;
  const elevated = await prisma.user.findFirst({
    where: { OR: [{ role: Role.author }, { level: 7 }] },
    orderBy: [{ level: 'desc' }, { createdAt: 'asc' }],
    select: { id: true }
  });
  return elevated?.id ?? null;
}

export async function promotePulseEventToCanon(
  ev: PulseEventRecord,
  options?: { extraProjectId?: string; reviewerId?: string }
) {
  const authorId = options?.reviewerId ?? (await resolveSystemAuthorId());
  if (!authorId) return null;

  const loreId = deterministicPulseEventLoreId(ev.id);
  const regionId = REGION_PLACE_FALLBACK[ev.target] ? ev.target : 'lira';
  const placeId = REGION_PLACE_FALLBACK[regionId];
  const relatedLinks = [
    { label: `Locate ${regionId} on Atlas`, url: `/map?site=${regionId}` },
    ...(placeId ? [{ label: 'Regional Place Dossier', url: `/lore/places/${placeId}` }] : []),
    ...(options?.extraProjectId ? [{ label: 'Linked Project', url: `/projects/${options.extraProjectId}` }] : [])
  ];
  const thumb = thumbnailForKind(ev.kind);

  const saved = await prisma.$transaction(async (tx) => {
    const existing = await tx.loreItem.findUnique({ where: { id: loreId }, select: { id: true } });
    const metadata = normalizeLoreMetadata(EntityType.event, {
      category: ev.kind.startsWith('shock_') ? 'Anomaly Surge' : ev.kind === 'diplomacy_change' ? 'Institute Milestone' : 'Incident',
      era: 'Redevelopment',
      dateLabel: `${ev.date} · Tick ${ev.tick}`,
      scope: ev.scope === 'global' ? 'Planetary' : 'Regional',
      impactLevel: ev.severity.toUpperCase(),
      regionId,
      regionIds: [regionId],
      pulseEventId: ev.id,
      pulseKind: ev.kind,
      pulseTick: ev.tick,
      consequences: [
        'Recorded automatically from Gemora World Pulse telemetry.',
        `Severity rating: ${ev.severity}.`
      ],
      relatedLinks,
      fieldNotes: [
        {
          id: `fn-${loreId}-01`,
          title: 'World Pulse Telemetry Dispatch',
          body: ev.message,
          date: ev.date
        }
      ],
      observations: [
        {
          id: `ob-${loreId}-01`,
          title: 'Archive Status',
          body: `Linked to region node ${regionId} at simulation tick ${ev.tick}.`,
          date: ev.date
        }
      ],
      meta: {
        creator: 'Gemora World Pulse',
        owner: 'Archive Corps',
        projectName: 'World Pulse Registry',
        startedAt: ev.date,
        approvedAt: new Date().toISOString().slice(0, 10),
        approvedBy: 'Morneven Institute',
        license: 'Morneven Internal Canon License'
      }
    }) as Prisma.InputJsonValue;

    const record = existing
      ? await tx.loreItem.update({
          where: { id: loreId },
          data: {
            name: ev.message.slice(0, 120),
            type: ev.kind.startsWith('shock_') ? 'Anomaly Surge' : 'Incident',
            thumbnail: thumb,
            shortDesc: ev.message,
            fullDesc: `${ev.message}\n\nRecorded directly from the Gemora World Pulse simulation on ${ev.date} (tick ${ev.tick}, scope: ${ev.scope}, severity: ${ev.severity}).`,
            metadata
          }
        })
      : await tx.loreItem.create({
          data: {
            id: loreId,
            category: EntityType.event,
            creatorId: authorId,
            name: ev.message.slice(0, 120),
            type: ev.kind.startsWith('shock_') ? 'Anomaly Surge' : 'Incident',
            thumbnail: thumb,
            shortDesc: ev.message,
            fullDesc: `${ev.message}\n\nRecorded directly from the Gemora World Pulse simulation on ${ev.date} (tick ${ev.tick}, scope: ${ev.scope}, severity: ${ev.severity}).`,
            metadata
          }
        });

    await tx.contentMetric.upsert({
      where: { entityType_entityId: { entityType: EntityType.event, entityId: loreId } },
      create: { id: `metric-event-${loreId}`, entityType: EntityType.event, entityId: loreId },
      update: {}
    });

    await verifyCanonicalAuthorship(
      tx,
      [{ entityType: EntityType.event, entityId: loreId }],
      authorId,
      'Gemora World Pulse Official Dispatch',
      'Verified World Pulse event record.'
    );

    await appendSyncChange(tx, {
      entity: 'lore',
      id: loreId,
      action: 'upsert',
      record: { ...serializeLoreItem(record, []), loreCategory: entityTypeToCategory(EntityType.event) },
      actorId: authorId
    });

    return record;
  });

  invalidateAtlasContextCache();
  return saved;
}

type SyncState = {
  lastSyncAt: string | null;
  lastTick: number | null;
  lastError: string | null;
  syncedNewsCount: number;
  syncedEventsCount: number;
};

let syncState: SyncState = {
  lastSyncAt: null,
  lastTick: null,
  lastError: null,
  syncedNewsCount: 0,
  syncedEventsCount: 0
};

export function getWorldPulseSyncState() {
  return { ...syncState };
}

let syncInFlight: Promise<void> | null = null;

export async function syncWorldPulseEvents(options?: { force?: boolean }): Promise<void> {
  if (!env.worldPulseUrl || !env.worldPulseKey || (!env.worldPulseSyncEnabled && !options?.force)) {
    return;
  }
  if (syncInFlight) return syncInFlight;

  syncInFlight = (async () => {
    try {
      const res = await fetch(new URL('/v1/events?limit=50', env.worldPulseUrl), {
        headers: { 'X-API-Key': env.worldPulseKey! },
        redirect: 'error',
        signal: AbortSignal.timeout(4500)
      });
      if (!res.ok) throw new Error(`World Pulse /v1/events returned ${res.status}`);
      const payload = (await res.json()) as { events?: unknown[] };
      const rawEvents = Array.isArray(payload?.events) ? payload.events : [];
      const authorId = await resolveSystemAuthorId();
      if (!authorId) return;

      let newsCount = 0;
      let eventCount = 0;
      let highestTick: number | null = syncState.lastTick;

      for (const raw of rawEvents) {
        const parsed = pulseEventSchema.safeParse(raw);
        if (!parsed.success) continue;
        const ev = parsed.data;
        if (highestTick === null || ev.tick > highestTick) highestTick = ev.tick;
        const tier = classifyPulseEventTier(ev);
        if (tier < 2) continue;

        const newsId = deterministicPulseNewsId(ev.id);
        const existingNews = await prisma.news.findUnique({ where: { id: newsId }, select: { id: true } });
        if (!existingNews) {
          const regionId = REGION_PLACE_FALLBACK[ev.target] ? ev.target : 'lira';
          const placeId = REGION_PLACE_FALLBACK[regionId];
          const attachments: Array<{ type: MediaType; url: string; caption: string }> = [
            { type: MediaType.link, url: `/map?site=${regionId}`, caption: `Open ${regionId} on Gemora Atlas` }
          ];
          if (placeId) {
            attachments.push({ type: MediaType.link, url: `/lore/places/${placeId}`, caption: 'Regional Place Dossier' });
          }

          await prisma.$transaction(async (tx) => {
            await tx.news.create({
              data: {
                id: newsId,
                authorId,
                text: titleForPulseEvent(ev),
                publishDate: new Date(),
                hasDetail: true,
                thumbnail: thumbnailForKind(ev.kind),
                body: `${ev.message}\n\nCalendar: ${ev.date} (tick ${ev.tick})\nScope: ${ev.scope} | Target: ${ev.target} | Severity: ${ev.severity}\n\nAutomatically synchronized from Gemora World Pulse.`,
                attachments: { create: attachments }
              }
            });
            await verifyCanonicalAuthorship(
              tx,
              [{ entityType: 'news', entityId: newsId }],
              authorId,
              'Gemora World Pulse Official Dispatch',
              'Verified World Pulse briefing.'
            );
          });
          newsCount += 1;
        }

        if (tier === 3) {
          const loreId = deterministicPulseEventLoreId(ev.id);
          const existingEvt = await prisma.loreItem.findUnique({ where: { id: loreId }, select: { id: true } });
          if (!existingEvt) {
            await promotePulseEventToCanon(ev, { reviewerId: authorId });
            eventCount += 1;
          }
        }
      }

      syncState = {
        lastSyncAt: new Date().toISOString(),
        lastTick: highestTick,
        lastError: null,
        syncedNewsCount: syncState.syncedNewsCount + newsCount,
        syncedEventsCount: syncState.syncedEventsCount + eventCount
      };
      if (newsCount > 0 || eventCount > 0) invalidateAtlasContextCache();
    } catch (error) {
      syncState = {
        ...syncState,
        lastError: error instanceof Error ? error.message : 'World Pulse sync failed'
      };
    } finally {
      syncInFlight = null;
    }
  })();

  return syncInFlight;
}

let workerTimer: NodeJS.Timeout | null = null;

export function startWorldPulseSyncWorker() {
  if (!env.worldPulseUrl || !env.worldPulseKey || !env.worldPulseSyncEnabled) {
    return () => undefined;
  }
  if (workerTimer) return () => undefined;
  void syncWorldPulseEvents();
  workerTimer = setInterval(() => {
    void syncWorldPulseEvents();
  }, 60_000);
  workerTimer.unref();
  return () => {
    if (workerTimer) clearInterval(workerTimer);
    workerTimer = null;
  };
}

// ---------------------------------------------------------------------------
// Unified /api/map/context cache & builder (Regional Dossiers + Tactical Pins)
// ---------------------------------------------------------------------------

type ContextRef = {
  id: string;
  name: string;
  kind: string;
  subtitle?: string;
  status?: string;
  dangerLevel?: number;
  url: string;
};

export type RegionDossier = {
  place: ContextRef | null;
  facilities: ContextRef[];
  projects: ContextRef[];
  characters: ContextRef[];
  creatures: ContextRef[];
  technology: ContextRef[];
  events: ContextRef[];
  news: ContextRef[];
};

let contextCache: { until: number; data: Record<string, unknown> } | null = null;

export function invalidateAtlasContextCache() {
  contextCache = null;
}

function asStringArray(value: unknown): string[] {
  if (Array.isArray(value)) return value.map((v) => String(v ?? '').trim()).filter(Boolean);
  if (typeof value === 'string' && value.trim()) return [value.trim()];
  return [];
}

function extractRegionIds(obj: Record<string, unknown>): string[] {
  const set = new Set<string>();
  for (const r of asStringArray(obj.regionId)) set.add(r);
  for (const r of asStringArray(obj.regionIds)) set.add(r);
  return Array.from(set);
}

function extractNewsRegionIds(attachments: Array<{ url: string }>): string[] {
  const set = new Set<string>();
  for (const att of attachments) {
    const siteMatch = att.url.match(/[?&]site=([a-z0-9_-]+)/i);
    if (siteMatch?.[1]) set.add(siteMatch[1].toLowerCase());
    const placeMatch = att.url.match(/\/lore\/places\/(place-\d+)/i);
    if (placeMatch?.[1]) {
      const entry = Object.entries(REGION_PLACE_FALLBACK).find(([, pid]) => pid === placeMatch[1]);
      if (entry) set.add(entry[0]);
    }
  }
  return Array.from(set);
}

function emptyDossier(): RegionDossier {
  return { place: null, facilities: [], projects: [], characters: [], creatures: [], technology: [], events: [], news: [] };
}

export async function buildAtlasContext() {
  if (contextCache && contextCache.until > Date.now()) return contextCache.data;

  const [loreItems, projects, newsItems, markers] = await Promise.all([
    prisma.loreItem.findMany({
      select: { id: true, category: true, name: true, type: true, shortDesc: true, metadata: true },
      orderBy: { name: 'asc' }
    }),
    prisma.project.findMany({
      where: { archived: false },
      select: { id: true, title: true, status: true, shortDesc: true, meta: true },
      orderBy: { updatedAt: 'desc' }
    }),
    prisma.news.findMany({
      select: {
        id: true,
        text: true,
        publishDate: true,
        hasDetail: true,
        attachments: { select: { url: true } }
      },
      orderBy: { publishDate: 'desc' },
      take: 60
    }),
    prisma.mapMarker.findMany({ orderBy: { name: 'asc' } })
  ]);

  const regions: Record<string, RegionDossier> = {};
  const ensure = (rid: string) => (regions[rid] ??= emptyDossier());

  for (const item of loreItems) {
    const meta = (item.metadata && typeof item.metadata === 'object' && !Array.isArray(item.metadata))
      ? (item.metadata as Record<string, unknown>)
      : {};
    const fallbackPlace = item.category === EntityType.place ? PLACE_REGION_FALLBACK[item.id] : undefined;
    const primaryRegion = typeof meta.regionId === 'string' && meta.regionId.trim()
      ? meta.regionId.trim()
      : (fallbackPlace?.regionId ?? '');
    const explicitRids = extractRegionIds(meta);
    const rids = explicitRids.length
      ? explicitRids
      : (primaryRegion ? [primaryRegion] : []);
    if (!rids.length) continue;

    if (item.category === EntityType.place) {
      const isFacility = typeof meta.isFacility === 'boolean' ? meta.isFacility : Boolean(fallbackPlace?.isFacility);
      const ref: ContextRef = {
        id: item.id,
        name: item.name,
        kind: isFacility ? 'facility' : 'place',
        subtitle: item.type ?? undefined,
        url: `/lore/places/${item.id}`
      };
      if (isFacility) {
        for (const rid of rids) ensure(rid).facilities.push(ref);
      } else {
        const key = primaryRegion || rids[0];
        if (!ensure(key).place) ensure(key).place = ref;
      }
      continue;
    }

    if (item.category === EntityType.character) {
      const ref: ContextRef = {
        id: item.id,
        name: item.name,
        kind: 'character',
        subtitle: typeof meta.occupation === 'string' ? meta.occupation : item.type ?? undefined,
        url: `/lore/characters/${item.id}`
      };
      for (const rid of rids) {
        const list = ensure(rid).characters;
        if (!list.some((x) => x.id === ref.id)) list.push(ref);
      }
    } else if (item.category === EntityType.creature) {
      const dl = typeof meta.dangerLevel === 'number' ? meta.dangerLevel : undefined;
      const ref: ContextRef = {
        id: item.id,
        name: item.name,
        kind: 'creature',
        subtitle: item.type ?? undefined,
        dangerLevel: dl,
        url: `/lore/creatures/${item.id}`
      };
      for (const rid of rids) {
        const list = ensure(rid).creatures;
        if (!list.some((x) => x.id === ref.id)) list.push(ref);
      }
    } else if (item.category === EntityType.technology) {
      const ref: ContextRef = {
        id: item.id,
        name: item.name,
        kind: 'technology',
        subtitle: item.type ?? undefined,
        url: `/lore/tech/${item.id}`
      };
      for (const rid of rids) {
        const list = ensure(rid).technology;
        if (!list.some((x) => x.id === ref.id)) list.push(ref);
      }
    } else if (item.category === EntityType.event) {
      const ref: ContextRef = {
        id: item.id,
        name: item.name,
        kind: 'event',
        subtitle: typeof meta.dateLabel === 'string' ? meta.dateLabel : item.type ?? undefined,
        url: `/lore/events/${item.id}`
      };
      for (const rid of rids) {
        const list = ensure(rid).events;
        if (!list.some((x) => x.id === ref.id)) list.push(ref);
      }
    }
  }

  for (const proj of projects) {
    const meta = (proj.meta && typeof proj.meta === 'object' && !Array.isArray(proj.meta))
      ? (proj.meta as Record<string, unknown>)
      : {};
    const rids = extractRegionIds(meta);
    if (!rids.length) continue;
    const statusLabel = proj.status === 'OnProgress' ? 'On Progress' : proj.status === 'OnHold' ? 'On Hold' : proj.status;
    const ref: ContextRef = {
      id: proj.id,
      name: proj.title,
      kind: 'project',
      subtitle: proj.shortDesc,
      status: statusLabel,
      url: `/projects/${proj.id}`
    };
    for (const rid of rids) {
      const list = ensure(rid).projects;
      if (!list.some((x) => x.id === ref.id)) list.push(ref);
    }
  }

  for (const n of newsItems) {
    const rids = extractNewsRegionIds(n.attachments);
    if (!rids.length) continue;
    const ref: ContextRef = {
      id: n.id,
      name: n.text,
      kind: 'news',
      subtitle: n.publishDate.toISOString().slice(0, 10),
      url: n.hasDetail ? `/news/${n.id}` : '/home'
    };
    for (const rid of rids) {
      const list = ensure(rid).news;
      if (list.length < 6 && !list.some((x) => x.id === ref.id)) list.push(ref);
    }
  }

  const data = {
    regions,
    markers,
    sync: {
      ...getWorldPulseSyncState(),
      pulseConfigured: Boolean(env.worldPulseUrl && env.worldPulseKey),
      adminWriteEnabled: Boolean(env.worldPulseUrl && env.worldPulseAdminKey)
    }
  };
  contextCache = { until: Date.now() + 10_000, data };
  return data;
}
