import assert from 'node:assert/strict';
import test from 'node:test';
import { mapEditsSchema, noEdits, publishSchema } from './atlas-edits.js';

const withLand = (d: string) => ({ ...noEdits(), land: { set: [{ id: 'land-1', d }], del: [] } });
const accepts = (d: string) => mapEditsSchema.safeParse(withLand(d)).success;

test('outlines are closed rings that stay on the map', () => {
  assert.ok(accepts('M0,0 10,0 10,10Z'));
  assert.ok(accepts('M0,0 90,0 90,90 0,90ZM30,30 60,30 60,60Z'));
  assert.ok(accepts('M0,0 360000,0 360000,180000Z'));
  for (const bad of ['', 'M0,0 10,0Z', 'M0,0 10,0 10,10', 'M0,0 10,0 360001,10Z', 'M0,0 10,0 10,180001Z', 'M0,0 L10,0 10,10Z', 'M0,0 10,0 10,10Z"/><script>', 'M-1,0 10,0 10,10Z'])
    assert.equal(accepts(bad), false, bad);
});

test('a long invalid outline is rejected quickly', () => {
  const started = performance.now();
  assert.equal(accepts(`M${'10,10 '.repeat(60_000)}xZ`), false);
  assert.ok(performance.now() - started < 1000);
});

test('locations, routes and unknown fields are checked', () => {
  const site = { id: 'site-1', name: 'Port', x: 114.8, y: -3.4, biome: 'Reef', zone: 'monsoon', danger: 2, desc: '', root: '', offset: 8 };
  const withSite = (patch: object) =>
    mapEditsSchema.safeParse({ ...noEdits(), sites: { set: [{ ...site, ...patch }], del: [] } }).success;
  assert.ok(withSite({}));
  assert.ok(withSite({ wild: true, goods: 'Salt', council: 'Tide' }));
  for (const bad of [{ x: 181 }, { y: -91 }, { danger: 6 }, { name: '  ' }, { id: 'Bad Id' }, { clearance: 7 }])
    assert.equal(withSite(bad), false, JSON.stringify(bad));
  const route = (a: string, b: string) =>
    mapEditsSchema.safeParse({ ...noEdits(), routes: { set: [{ id: 'r', a, b, mode: 'sea' }], del: [] } }).success;
  assert.ok(route('lira', 'iron'));
  assert.equal(route('lira', 'lira'), false);
  assert.equal(publishSchema.safeParse({ baseRevision: -1, edits: noEdits() }).success, false);
  assert.equal(publishSchema.parse({ baseRevision: 0, edits: noEdits() }).note, '');
});
