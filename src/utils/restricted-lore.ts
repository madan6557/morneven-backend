// Authors lock part of a description behind a clearance level with
// [L3+]...[/L3+] or [L5+ track=field]...[/L5+]. The website draws the lock, but
// the text itself must never leave the API for a reader below that level.
// The syntax is shared with splitRestricted in morneven-website/src/lib/pl.ts.
const OPEN_MARKER = /\[L([0-6])\+(?:\s+track=[a-zA-Z]+)?\]/;

// The website skips empty blocks, so a locked block keeps a short notice inside
// its markers. That is what makes the lock card appear.
const lockedNotice = (level: number) => `Clearance L${level}+ required.`;

// The close that belongs to this block, skipping blocks of the same level inside
// it. Without one the block stays locked to the end of the text.
const findClose = (text: string, bodyStart: number, level: number) => {
  const marker = new RegExp(`\\[L${level}\\+(?:\\s+track=[a-zA-Z]+)?\\]|\\[/L${level}\\+\\]`, 'g');
  marker.lastIndex = bodyStart;
  let depth = 1;
  for (let match = marker.exec(text); match; match = marker.exec(text)) {
    depth += match[0].startsWith('[/') ? -1 : 1;
    if (depth === 0) return match.index;
  }
  return -1;
};

const mapLocked = (text: string, readerLevel: number, locked: (open: string, level: number, close: string) => string): string => {
  let result = '';
  let rest = text;
  for (;;) {
    const match = OPEN_MARKER.exec(rest);
    if (!match) return result + rest;
    const level = Number(match[1]);
    const close = `[/L${level}+]`;
    const bodyStart = match.index + match[0].length;
    const closeAt = findClose(rest, bodyStart, level);
    const body = closeAt === -1 ? rest.slice(bodyStart) : rest.slice(bodyStart, closeAt);
    result += rest.slice(0, match.index);
    result += readerLevel >= level
      ? match[0] + mapLocked(body, readerLevel, locked) + (closeAt === -1 ? '' : close)
      : locked(match[0], level, close);
    if (closeAt === -1) return result;
    rest = rest.slice(closeAt + close.length);
  }
};

/** The text a reader may receive: blocks above their level keep the markers but lose the content. */
export const redactRestricted = (text: string, readerLevel: number) =>
  mapLocked(text, readerLevel, (open, level, close) => open + lockedNotice(level) + close);

/** Use on every lore or project record that goes to a reader. Stored records and backups stay complete. */
export const forReader = <T>(record: T, readerLevel: number): T => {
  if (!record || typeof record !== 'object') return record;
  const { fullDesc } = record as { fullDesc?: unknown };
  return typeof fullDesc === 'string' ? { ...record, fullDesc: redactRestricted(fullDesc, readerLevel) } : record;
};

/**
 * Ids whose readable description contains the query. Searching the stored text
 * directly would let a reader confirm locked words one guess at a time.
 */
export const readableMatches = (rows: Array<{ id: string; fullDesc: string }>, query: string, readerLevel: number) => {
  const needle = query.toLowerCase();
  return rows
    .filter((row) => mapLocked(row.fullDesc, readerLevel, () => '\n').toLowerCase().includes(needle))
    .map((row) => row.id);
};

const LOCKED_BLOCK = /\[L([0-6])\+[^\]]*\]Clearance L\1\+ required\.\[\/L\1\+\]/;

/**
 * True when a description still holds the notice instead of the real text. That
 * is an old copy from before the writer had clearance, and saving it would
 * erase the locked text.
 */
export const hasLockedNotice = (text: unknown) => typeof text === 'string' && LOCKED_BLOCK.test(text);
export const LOCKED_COPY_MESSAGE = 'This copy is missing text above your earlier clearance. Reload it before saving.';
