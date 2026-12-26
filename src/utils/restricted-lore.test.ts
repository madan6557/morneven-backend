import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { forReader, hasLockedNotice, readableMatches, redactRestricted } from './restricted-lore.js';

const text = 'Open. [L3+]Three.[/L3+] Middle. [L5+ track=field]Five.[/L5+] End.';

test('a reader receives only the blocks at or below their level', () => {
  assert.equal(redactRestricted(text, 7), text);
  assert.equal(redactRestricted(text, 5), text);
  for (const [level, visible, hidden] of [[4, ['Three.'], ['Five.']], [2, [], ['Three.', 'Five.']], [0, [], ['Three.', 'Five.']]] as const) {
    const sent = redactRestricted(text, level);
    for (const word of ['Open.', 'Middle.', 'End.', ...visible]) assert(sent.includes(word), `${level} ${word}`);
    for (const word of hidden) assert(!sent.includes(word), `${level} ${word}`);
  }
});

test('locked blocks keep their markers and a non-empty notice so the website draws the lock', () => {
  assert.equal(redactRestricted('[L5+ track=field]Five.[/L5+]', 0), '[L5+ track=field]Clearance L5+ required.[/L5+]');
});

test('unclosed and nested blocks do not leak', () => {
  assert.equal(redactRestricted('Open [L4+]secret to the end', 3), 'Open [L4+]Clearance L4+ required.[/L4+]');
  const nested = '[L3+]three [L5+]five[/L5+] more[/L3+] open';
  assert(!redactRestricted(nested, 0).includes('three'));
  assert(redactRestricted(nested, 4).includes('three'));
  assert(!redactRestricted(nested, 4).includes('five'));
  assert.equal(redactRestricted(nested, 6), nested);
  const sameLevel = '[L5+]outer [L5+]inner[/L5+] tail[/L5+] open';
  assert.equal(redactRestricted(sameLevel, 4), '[L5+]Clearance L5+ required.[/L5+] open');
  assert.equal(redactRestricted(sameLevel, 5), sameLevel);
});

test('text without markers and records without a description are unchanged', () => {
  assert.equal(redactRestricted('Plain [note] text', 0), 'Plain [note] text');
  assert.equal(forReader(null, 0), null);
  assert.deepEqual(forReader({ caption: 'Gallery' }, 0), { caption: 'Gallery' });
});

test('search matches readable text only', () => {
  const rows = [{ id: 'a', fullDesc: text }];
  assert.deepEqual(readableMatches(rows, 'FIVE', 5), ['a']);
  assert.deepEqual(readableMatches(rows, 'five', 4), []);
  assert.deepEqual(readableMatches(rows, 'middle', 0), ['a']);
});

test('a redacted copy is recognised before it can overwrite the real text', () => {
  assert.equal(hasLockedNotice(redactRestricted(text, 0)), true);
  assert.equal(hasLockedNotice(text), false);
});

test('every locked block in the seed lore is withheld from a guest', () => {
  let blocks = 0;
  for (const file of ['characters', 'creatures', 'events', 'other', 'places', 'projects', 'technology']) {
    const entries = JSON.parse(readFileSync(new URL(`../seeds/${file}.json`, import.meta.url), 'utf8')) as Array<{ fullDesc: string }>;
    for (const entry of entries) {
      for (const [, , body] of entry.fullDesc.matchAll(/\[L([1-6])\+[^\]]*\]([\s\S]*?)\[\/L\1\+\]/g)) {
        blocks += 1;
        assert(!redactRestricted(entry.fullDesc, 0).includes(body.trim()));
      }
    }
  }
  assert(blocks > 0);
});
