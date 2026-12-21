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
  regions: z
    .array(
      z.object({
        id,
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
let cached: { until: number; data: View } | undefined;
let pending: Promise<View> | undefined;
async function current(origin: string, key: string) {
  if (cached && cached.until > Date.now()) return cached.data;
  if (!pending) {
    pending = fetch(new URL("/v1/atlas", origin), {
      headers: { "X-API-Key": key },
      redirect: "error",
      signal: AbortSignal.timeout(3200),
    })
      .then(async (res) => {
        if (!res.ok) throw new Error("Pulse unavailable");
        const data = publicSurvey(await res.json());
        cached = { until: Date.now() + 15000, data };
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
  const origin = process.env.WORLDPULSE_URL,
    key = process.env.WORLDPULSE_READ_KEY;
  if (!origin || !key) return fail(res, 503, "Archive only", "PULSE_OFFLINE");
  try {
    const view = await current(origin, key);
    return ok(res, {
      ...view,
      server_ms:
        view.server_ms + Math.max(0, Date.now() - (cached!.until - 15000)),
    });
  } catch {
    return fail(res, 503, "Last archive available", "PULSE_OFFLINE");
  }
}
