import { z } from 'zod';

/**
 * What an author changed on top of the survey files that ship with the website.
 * Each layer lists the items that were added or replaced, and the IDs that were removed.
 */
const id = z.string().regex(/^[a-z0-9_-]{1,60}$/);
const text = (max: number) => z.string().max(max);
const lon = z.number().min(-180).max(180);
const lat = z.number().min(-90).max(90);

// Rings of "x,y" pairs in thousandths of a degree from 180° W, 90° N.
const RING = /^\d{1,6},\d{1,6}(?: \d{1,6},\d{1,6}){2,}$/;
const outline = z.string().max(400_000).refine((d) => {
  if (!d.startsWith('M') || !d.endsWith('Z')) return false;
  return d.slice(1, -1).split('ZM').every((ring) =>
    RING.test(ring) && ring.split(' ').every((pair) => {
      const [x, y] = pair.split(',').map(Number);
      return x <= 360_000 && y <= 180_000;
    })
  );
}, 'Outline must be closed rings of map coordinates');

const site = z.object({
  id,
  name: text(80).trim().min(1),
  x: lon,
  y: lat,
  biome: text(80),
  zone: id,
  danger: z.number().int().min(1).max(5),
  desc: text(2000),
  root: text(500),
  offset: z.number().min(-13).max(13),
  wild: z.boolean().optional(),
  goods: text(120).optional(),
  council: text(80).optional()
}).strict();
const route = z.object({ id, a: id, b: id, mode: z.enum(['sea', 'land', 'river', 'relay']) }).strict()
  .refine((r) => r.a !== r.b, 'A route needs two different locations');
const label = z.object({ id, text: text(80).trim().min(1), x: lon, y: lat }).strict();
const plate = z.object({ id, d: outline, name: text(80).optional() }).strict();
const stage = z.object({
  id,
  d: outline,
  year: z.number().int().min(0).max(9999),
  title: text(120),
  description: text(2000)
}).strict();

const layer = <T extends z.ZodTypeAny>(item: T) => z.object({
  set: z.array(item).max(2000),
  del: z.array(id).max(2000)
}).strict();

export const mapEditsSchema = z.object({
  sites: layer(site),
  routes: layer(route),
  labels: layer(label),
  land: layer(plate),
  lost: layer(plate),
  bank: layer(stage)
}).strict();
export type MapEdits = z.infer<typeof mapEditsSchema>;

export const noEdits = (): MapEdits => ({
  sites: { set: [], del: [] },
  routes: { set: [], del: [] },
  labels: { set: [], del: [] },
  land: { set: [], del: [] },
  lost: { set: [], del: [] },
  bank: { set: [], del: [] }
});

export const publishSchema = z.object({
  baseRevision: z.number().int().min(0),
  edits: mapEditsSchema,
  note: z.string().trim().max(200).default('')
}).strict();
