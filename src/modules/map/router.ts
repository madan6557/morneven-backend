import { atlasPulse, invalidatePulseCache, pulseStream } from './pulse.js';
import { atlasRouter } from './atlas.js';
import {
  buildAtlasContext,
  getWorldPulseSyncState,
  invalidateAtlasContextCache,
  promotePulseEventToCanon,
  pulseEventSchema,
  syncWorldPulseEvents
} from './world-pulse-sync.js';
import { syncCanonContent } from '../canon-sync/service.js';
import { env } from '../../config/env.js';
import { writeAudit } from '../../utils/audit.js';
import { Router } from 'express';
import { MapStatus } from '@prisma/client';
import { z } from 'zod';
import { auth, allow } from '../../middleware/auth.js';
import { prisma } from '../../config/prisma.js';
import { fail, ok } from '../../utils/response.js';
import { cleanupUnreferencedStoragePaths, diffStoragePaths, extractStorageObjectPath } from '../../utils/storage-cleanup.js';

export const mapRouter = Router();

const canWriteMap = (u: NonNullable<Express.Request['user']>) => u.level === 7 || (u.level === 6 && u.track === 'executive');
const isPL7 = (u: NonNullable<Express.Request['user']>) => u.level === 7;

export const markerSchema = z.object({
  id: z.string().optional(),
  name: z.string().min(1),
  status: z.nativeEnum(MapStatus),
  x: z.number().min(-180).max(180),
  y: z.number().min(-90).max(90),
  description: z.string().optional().default(''),
  loreLink: z.string().optional().nullable()
});

export function parseMarkersBody(body: unknown) {
  if (Array.isArray(body)) {
    return z.array(markerSchema).safeParse(body);
  }
  return z.object({ markers: z.array(markerSchema) }).safeParse(body);
}

const shockBodySchema = z.object({
  type: z.enum(['drought', 'quake', 'mine_discovery', 'tech_breakthrough', 'gemosphere_bloom', 'embargo']),
  target_region: z.string().regex(/^[a-z0-9_-]{1,60}$/).optional(),
  target_faction: z.string().regex(/^[a-z0-9_-]{1,60}$/).optional(),
  duration_days: z.coerce.number().int().min(1).max(364).optional().default(14),
  severity: z.enum(['info', 'medium', 'high', 'critical']).optional().default('medium'),
  createCanonEvent: z.boolean().optional().default(true),
  relatedProjectId: z.string().optional()
});

const proposalDecisionSchema = z.object({
  id: z.string().min(1).max(160),
  tick: z.coerce.number().int().nonnegative(),
  approve: z.boolean()
});

mapRouter.use('/atlas', atlasRouter);
mapRouter.get('/pulse', atlasPulse);
mapRouter.get('/pulse/stream', pulseStream);

mapRouter.get('/context', async (_req, res) => {
  try {
    const context = await buildAtlasContext();
    res.set('Cache-Control', 'public, max-age=10, stale-while-revalidate=30');
    return ok(res, context);
  } catch (error) {
    console.error('Failed to build atlas context', error);
    return fail(res, 500, 'Atlas context unavailable', 'INTERNAL_SERVER_ERROR');
  }
});

mapRouter.get('/pulse/admin/status', auth, allow(isPL7), async (_req, res) => {
  const pulseConfigured = Boolean(env.worldPulseUrl && env.worldPulseKey);
  const adminWriteEnabled = Boolean(env.worldPulseUrl && env.worldPulseAdminKey);
  let proposals: unknown[] = [];
  let pulseReachable = false;
  let tick: number | null = null;

  if (pulseConfigured) {
    try {
      const health = await fetch(new URL('/healthz', env.worldPulseUrl!), {
        redirect: 'error',
        signal: AbortSignal.timeout(3000)
      });
      if (health.ok) {
        pulseReachable = true;
        const body = (await health.json()) as { tick?: number };
        if (typeof body?.tick === 'number') tick = body.tick;
      }
    } catch {
      pulseReachable = false;
    }
  }

  if (adminWriteEnabled && pulseReachable) {
    try {
      const propRes = await fetch(new URL('/v1/admin/proposals', env.worldPulseUrl!), {
        headers: { 'X-API-Key': env.worldPulseAdminKey! },
        redirect: 'error',
        signal: AbortSignal.timeout(3500)
      });
      if (propRes.ok) {
        const propJson = (await propRes.json()) as { proposals?: unknown[] };
        proposals = Array.isArray(propJson?.proposals) ? propJson.proposals : Array.isArray(propJson) ? propJson : [];
      }
    } catch {
      proposals = [];
    }
  }

  return ok(res, {
    pulseConfigured,
    pulseReachable,
    adminWriteEnabled,
    tick,
    proposals,
    sync: getWorldPulseSyncState()
  });
});

mapRouter.post('/pulse/admin/shocks', auth, allow(isPL7), async (req, res) => {
  if (!env.worldPulseUrl || !env.worldPulseAdminKey) {
    return fail(res, 503, 'World Pulse admin key is not configured on this server.', 'PULSE_ADMIN_UNCONFIGURED');
  }
  const parsed = shockBodySchema.safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());

  const upstreamRes = await fetch(new URL('/v1/admin/shocks', env.worldPulseUrl), {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-API-Key': env.worldPulseAdminKey
    },
    body: JSON.stringify({
      type: parsed.data.type,
      target_region: parsed.data.target_region,
      target_faction: parsed.data.target_faction,
      duration_days: parsed.data.duration_days,
      severity: parsed.data.severity
    }),
    redirect: 'error',
    signal: AbortSignal.timeout(5000)
  }).catch(() => null);

  if (!upstreamRes || !upstreamRes.ok) {
    const errText = upstreamRes ? await upstreamRes.text().catch(() => '') : 'Network error';
    return fail(res, 502, `World Pulse shock rejected: ${errText || upstreamRes?.status}`, 'PULSE_SHOCK_FAILED');
  }

  const data = (await upstreamRes.json()) as { events?: unknown[] };
  const emittedEvents = Array.isArray(data?.events) ? data.events : [];

  invalidatePulseCache();
  await syncWorldPulseEvents({ force: true });

  const promoted: string[] = [];
  if (parsed.data.createCanonEvent) {
    for (const rawEv of emittedEvents) {
      const evParsed = pulseEventSchema.safeParse(rawEv);
      if (!evParsed.success) continue;
      const saved = await promotePulseEventToCanon(evParsed.data, {
        extraProjectId: parsed.data.relatedProjectId,
        reviewerId: req.user!.id
      });
      if (saved) promoted.push(saved.id);
    }
  }

  await writeAudit(prisma, {
    actor: req.user!.username,
    action: 'worldpulse.shock',
    entity: 'WorldPulse',
    entityId: parsed.data.target_region ?? 'gemora',
    metadata: { type: parsed.data.type, severity: parsed.data.severity, promoted }
  });

  invalidateAtlasContextCache();
  return ok(res, { events: emittedEvents, promoted });
});

mapRouter.post('/pulse/admin/proposals', auth, allow(isPL7), async (req, res) => {
  if (!env.worldPulseUrl || !env.worldPulseAdminKey) {
    return fail(res, 503, 'World Pulse admin key is not configured on this server.', 'PULSE_ADMIN_UNCONFIGURED');
  }
  const parsed = proposalDecisionSchema.safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());

  const upstreamRes = await fetch(new URL('/v1/admin/proposals', env.worldPulseUrl), {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-API-Key': env.worldPulseAdminKey
    },
    body: JSON.stringify(parsed.data),
    redirect: 'error',
    signal: AbortSignal.timeout(5000)
  }).catch(() => null);

  if (!upstreamRes) return fail(res, 502, 'World Pulse unavailable', 'PULSE_OFFLINE');
  if (upstreamRes.status === 409) return fail(res, 409, 'Proposal tick is stale; refresh proposals first.', 'PROPOSAL_STALE');
  if (!upstreamRes.ok) return fail(res, 502, `Proposal decision rejected (${upstreamRes.status})`, 'PULSE_PROPOSAL_FAILED');

  const body = await upstreamRes.json().catch(() => ({ ok: true }));
  invalidatePulseCache();
  await syncWorldPulseEvents({ force: true });
  invalidateAtlasContextCache();

  await writeAudit(prisma, {
    actor: req.user!.username,
    action: 'worldpulse.proposal.decide',
    entity: 'WorldPulseProposal',
    entityId: parsed.data.id,
    metadata: { tick: parsed.data.tick, approve: parsed.data.approve }
  });

  return ok(res, body);
});

mapRouter.post('/pulse/promote-event', auth, allow(isPL7), async (req, res) => {
  const parsed = pulseEventSchema.extend({ relatedProjectId: z.string().optional() }).safeParse(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());

  const saved = await promotePulseEventToCanon(parsed.data, {
    extraProjectId: parsed.data.relatedProjectId,
    reviewerId: req.user!.id
  });
  if (!saved) return fail(res, 500, 'Could not promote World Pulse event', 'INTERNAL_SERVER_ERROR');

  await writeAudit(prisma, {
    actor: req.user!.username,
    action: 'worldpulse.event.promote',
    entity: 'LoreItem',
    entityId: saved.id
  });
  return ok(res, { id: saved.id, title: saved.name });
});

mapRouter.post('/canon-sync', auth, allow(isPL7), async (req, res) => {
  const result = await syncCanonContent({ actorUsername: req.user!.username });
  invalidateAtlasContextCache();
  await writeAudit(prisma, {
    actor: req.user!.username,
    action: 'canon.sync',
    entity: 'CanonArchive',
    entityId: '64-yar',
    metadata: result
  });
  return ok(res, result);
});

mapRouter.get('/markers', auth, async (_req, res) => ok(res, await prisma.mapMarker.findMany({ orderBy: { name: 'asc' } })));
mapRouter.put('/markers', auth, allow(canWriteMap), async (req, res) => {
  const parsed = parseMarkersBody(req.body);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());
  const rows = Array.isArray(parsed.data) ? parsed.data : parsed.data.markers;

  await prisma.$transaction(async (tx) => {
    await tx.mapMarker.deleteMany();
    await tx.mapMarker.createMany({
      data: rows.map((marker) => ({
        id: marker.id,
        name: marker.name,
        status: marker.status,
        x: marker.x,
        y: marker.y,
        description: marker.description,
        loreLink: marker.loreLink || null
      }))
    });
  });
  invalidateAtlasContextCache();
  return ok(res, await prisma.mapMarker.findMany({ orderBy: { name: 'asc' } }));
});

mapRouter.get('/image', auth, async (_req, res) => {
  const image = await prisma.mapImage.findUnique({ where: { id: 'main' } });
  const rawUrl = image?.imageUrl ?? '';
  const normalizedUrl = rawUrl.includes('placeholder.local') ? '' : rawUrl;
  return ok(res, { url: normalizedUrl });
});
mapRouter.put('/image', auth, allow(canWriteMap), async (req, res) => {
  const parsed = z.string().max(2000).safeParse(req.body?.imageUrl ?? req.body?.url);
  if (!parsed.success) return fail(res, 422, 'Validation failed', 'VALIDATION_ERROR', parsed.error.flatten());
  const imageUrl = parsed.data;
  const existing = await prisma.mapImage.findUnique({ where: { id: 'main' } });
  const previousPath = extractStorageObjectPath(existing?.imageUrl);
  const next = await prisma.mapImage.upsert({
    where: { id: 'main' },
    update: { imageUrl },
    create: { id: 'main', imageUrl }
  });
  const nextPath = extractStorageObjectPath(next.imageUrl);
  await cleanupUnreferencedStoragePaths(diffStoragePaths(new Set(previousPath ? [previousPath] : []), new Set(nextPath ? [nextPath] : [])));
  return ok(res, next);
});
