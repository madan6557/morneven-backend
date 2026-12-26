import assert from 'node:assert/strict';
import test from 'node:test';

process.env.DATABASE_URL ??= 'postgresql://user:pass@localhost:5432/morneven_test';
process.env.JWT_ACCESS_SECRET ??= 'test-access-secret-at-least-16';
process.env.JWT_REFRESH_SECRET ??= 'test-refresh-secret-at-least-16';
process.env.S3_ENDPOINT = 'http://localhost:9000';

test('tiered World Pulse event classification separates telemetry, news, and canon events', async () => {
  const {
    classifyPulseEventTier,
    deterministicPulseNewsId,
    deterministicPulseEventLoreId
  } = await import('./world-pulse-sync.js');

  assert.equal(
    classifyPulseEventTier({ id: 'e1', tick: 10, date: '16 Halwen', kind: 'planting', scope: 'regional', target: 'lira', severity: 'info', message: 'Terraces irrigated' }),
    1
  );
  assert.equal(
    classifyPulseEventTier({ id: 'e2', tick: 10, date: '16 Halwen', kind: 'crossing_closed', scope: 'regional', target: 'lira', severity: 'medium', message: 'Ferry suspended' }),
    1
  );
  assert.equal(
    classifyPulseEventTier({ id: 'e3', tick: 10, date: '16 Halwen', kind: 'shock_drought', scope: 'regional', target: 'rose', severity: 'high', message: 'Severe drought hits Cinderose' }),
    2
  );
  assert.equal(
    classifyPulseEventTier({ id: 'e4', tick: 10, date: '16 Halwen', kind: 'observance', scope: 'world', target: 'gemora', severity: 'info', message: 'Day of Light · One minute of silence' }),
    2
  );
  assert.equal(
    classifyPulseEventTier({ id: 'e5', tick: 10, date: '16 Halwen', kind: 'shock_quake', scope: 'regional', target: 'iron', severity: 'critical', message: 'Major tremor shakes Iron Citadel' }),
    3
  );
  assert.equal(
    classifyPulseEventTier({ id: 'e6', tick: 10, date: '16 Halwen', kind: 'social_looting', scope: 'regional', target: 'reed', severity: 'critical', message: 'Warehouse looting in Reed Meridian' }),
    3
  );
  // Redacted clearance tags must never auto-publish
  assert.equal(
    classifyPulseEventTier({ id: 'e7', tick: 10, date: '16 Halwen', kind: 'shock_quake', scope: 'regional', target: 'sector', severity: 'critical', message: '[L5] Breach alarm' }),
    1
  );
  // Deterministic deduplicated IDs
  assert.equal(deterministicPulseNewsId('ev:42/a'), 'pulse-news-ev_42_a');
  assert.equal(deterministicPulseEventLoreId('ev:42/a'), 'pulse-evt-ev_42_a');
});

test('map marker parser accepts Atlas lon/lat coordinates in both array and wrapped object forms', async () => {
  const { parseMarkersBody } = await import('./router.js');

  const sample = {
    id: 'mk-lirang',
    name: 'Lirang Isle HQ',
    status: 'safe',
    x: 114.835,
    y: -3.445,
    description: 'HQ near Banjarbaru',
    loreLink: '/lore/places/place-008'
  };

  assert.equal(parseMarkersBody({ markers: [sample] }).success, true);
  assert.equal(parseMarkersBody([sample]).success, true);
  assert.equal(parseMarkersBody([{ ...sample, x: 185 }]).success, false);
  assert.equal(parseMarkersBody([{ ...sample, y: -95 }]).success, false);
});
