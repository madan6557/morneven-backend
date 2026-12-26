import { z } from "zod";
import type { Request, Response } from "express";
import { ok, fail } from "../../utils/response.js";

// The public atlas uses only survey data. Do not forward full Pulse payloads,
// unpublished proposals, arbitrary lore, read keys or administrative endpoints.
const number = z.number().finite();
const id = z.string().regex(/^[a-z0-9_-]{1,60}$/);
const survey = z.object({
  world_id: z.literal("gemora-yar"),
  tick: number.int(),
  anchor_ms: number.positive(),
  server_ms: number.positive(),
  currency: z
    .object({
      code: z.literal("KRM"),
      reference_fiat: z.literal("IDR"),
      base_idr_per_krm: number.positive(),
      idr_per_krm: number.positive(),
      krm_per_idr: number.positive(),
      global_cpi: number.positive(),
      global_purchasing_power: number.positive(),
    })
    .optional(),
  markets: z
    .array(z.object({ region_id: id, commodity_id: id, price_krm: number }))
    .max(3000)
    .optional(),
  factions: z
    .array(
      z.object({
        id,
        name: z.string(),
        local_cpi: number,
        at_war: z.boolean(),
      }),
    )
    .max(100)
    .optional(),
  regions: z
    .array(
      z.object({
        id,
        faction_id: id.optional(),
        weather: z.string().max(32),
        temp_c: number,
        population: number,
        food_security: number,
        sentiment: number,
      }),
    )
    .max(250),
  routes: z
    .array(z.object({ id, active: z.boolean(), status: z.string().max(60) }))
    .max(1000),
  events: z
    .array(
      z.object({
        kind: z.string(),
        target: z.string(),
        date: z.string().max(100),
        message: z.string().max(500),
      }),
    )
    .max(50),
  calendar: z
    .array(
      z.object({
        id,
        name: z.string(),
        day: number.int(),
        hour: number.int(),
        since: number.int(),
        interval: number.int(),
        rite: z.string(),
      }),
    )
    .max(60),
});
const bulletins = new Set([
  "crossing_closed",
  "crossing_open",
  "migration",
  "food_watch",
  "food_recovered",
  "planting",
]);
export function publicSurvey(data: unknown) {
  const raw = survey.parse(data);
  return {
    ...raw,
    events: raw.events.filter(
      (e) => bulletins.has(e.kind) && !e.message.includes("[L"),
    ),
  };
}
type View = ReturnType<typeof publicSurvey>;
let cached: { received: number; until: number; data: View } | undefined;
let pending: Promise<View> | undefined;
async function current(origin: string, key: string) {
  if (cached && cached.until > Date.now()) return cached.data;
  if (!pending) {
    const version = revision;
    pending = fetch(new URL("/v1/atlas", origin), {
      headers: { "X-API-Key": key },
      redirect: "error",
      signal: AbortSignal.timeout(3200),
    })
      .then(async (res) => {
        if (!res.ok) throw new Error("Pulse unavailable");
        const data = publicSurvey(await res.json());
        cached = {
          received: Date.now(),
          until: Date.now() + (version === revision ? 15000 : 0),
          data,
        };
        return data;
      })
      .finally(() => {
        pending = undefined;
      });
  }
  return pending;
}
export async function atlasPulse(_req: Request, res: Response) {
  res.set("Cache-Control", "private, no-store");
  const {
    env: { worldPulseUrl: origin, worldPulseKey: key },
  } = await import("../../config/env.js");
  if (!origin || !key) return fail(res, 503, "Archive only", "PULSE_OFFLINE");
  try {
    const view = await current(origin, key);
    return ok(res, {
      ...view,
      server_ms:
        view.server_ms + Math.max(0, cached ? Date.now() - cached.received : 0),
    });
  } catch {
    return fail(res, 503, "Last archive available", "PULSE_OFFLINE");
  }
}

// One upstream connection per backend instance. Only send invalidation signals.
const readers = new Set<Response>();
let upstream: AbortController | undefined;
let revision = 0;
export function invalidatePulseCache() {
  revision++;
  cached = undefined;
}
function changed() {
  revision++;
  cached = undefined;
  void import("./world-pulse-sync.js")
    .then(({ invalidateAtlasContextCache, syncWorldPulseEvents }) => {
      invalidateAtlasContextCache();
      return syncWorldPulseEvents();
    })
    .catch(() => {});
  for (const reader of readers)
    if (!reader.write("data: refresh\n\n")) reader.end();
}
async function relay(origin: string, key: string, signal: AbortSignal) {
  while (!signal.aborted) {
    try {
      const url = new URL("/v1/stream?topics=tick,shock", origin);
      const timeout = new AbortController();
      let watchdog = setTimeout(() => timeout.abort(), 10000);
      try {
        const result = await fetch(url, {
          headers: { "X-API-Key": key },
          redirect: "error",
          signal: AbortSignal.any([signal, timeout.signal]),
        });
        if (!result.ok || !result.body) throw Error("stream unavailable");
        changed();
        const input = result.body.getReader();
        let buffer = "";
        const decoder = new TextDecoder();
        try {
          for (;;) {
            clearTimeout(watchdog);
            watchdog = setTimeout(() => timeout.abort(), 90000);
            const { done, value } = await input.read();
            if (done) break;
            buffer += decoder.decode(value, { stream: true });
            const frames = buffer.split("\n\n");
            buffer = frames.pop()!;
            if (buffer.length > 131072) break;
            if (frames.some((f) => /^event: (tick|shock)$/m.test(f))) changed();
          }
        } finally {
          await input.cancel().catch(() => {});
        }
      } finally {
        clearTimeout(watchdog);
        timeout.abort();
      }
    } catch {
      /* the snapshot endpoint also supports periodic reconciliation */
    }
    if (!signal.aborted)
      await new Promise((resolve) => setTimeout(resolve, 10000));
  }
}
export async function pulseStream(req: Request, res: Response) {
  const {
    env: { worldPulseUrl: origin, worldPulseKey: key },
  } = await import("../../config/env.js");
  if (!origin || !key || readers.size >= 512)
    return fail(res, 503, "Stream unavailable", "PULSE_OFFLINE");
  if (res.destroyed) return;
  res.set({
    "Content-Type": "text/event-stream",
    "Cache-Control": "private, no-cache, no-transform",
    "X-Accel-Buffering": "no",
  });
  res.write("retry: 15000\n\n");
  readers.add(res);
  const timer = setInterval(() => res.write(": ping\n\n"), 20000);
  res.once("close", () => {
    clearInterval(timer);
    readers.delete(res);
    if (!readers.size) {
      upstream?.abort();
      upstream = undefined;
    }
  });
  if (!upstream) {
    upstream = new AbortController();
    void relay(origin, key, upstream.signal);
  }
}
