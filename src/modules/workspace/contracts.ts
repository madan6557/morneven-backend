import { z } from 'zod';

const id = z.string().min(1).max(180).regex(/^[\w.-]+$/);
const name = z.string().trim().min(1).max(150);
const text = z.string().max(12000);
const date = z.string().regex(/^\d{4}-\d{2}-\d{2}$/).refine((value) => {
  const stamp = Date.parse(value);
  return Number.isFinite(stamp) && new Date(stamp).toISOString().slice(0, 10) === value;
});
const url = z.string().max(3000).refine((value) =>
  !value || (/^(?:\/(?!\/)|https?:\/\/)/i.test(value) && !/[\\\x00-\x1f\x7f]/.test(value)),
  'Use a site path or an HTTP(S) URL.',
);
const mediaUrl = z.string().max(3000).refine((value) =>
  url.safeParse(value).success || (/^s3:\/\/[^/]+\/.+/i.test(value) && !/[\\\x00-\x1f\x7f]/.test(value)),
  'Use a site path, a storage URL, or an HTTP(S) URL.',
);
const asset = z.object({ url: mediaUrl, label: z.string().max(200) });
export const contentKinds = z.enum(['project', 'characters', 'places', 'tech', 'creatures', 'events', 'other', 'gallery', 'news']);
const assetFields = { ...asset.shape, caption: z.string().max(300).default('') };
const blockFields = { id, wide: z.boolean().default(false) };

export const layout = z.object({
  schemaVersion: z.literal(1),
  sections: z.array(z.object({
    id,
    columns: z.union([z.literal(1), z.literal(2), z.literal(3)]),
    blocks: z.array(z.discriminatedUnion('type', [
      z.object({ ...blockFields, type: z.literal('text'), title: z.string().max(150), body: text }),
      z.object({ ...blockFields, type: z.literal('callout'), title: z.string().max(150), body: text }),
      z.object({ ...blockFields, type: z.literal('image'), ...assetFields }),
      z.object({ ...blockFields, type: z.literal('video'), ...assetFields }),
      z.object({ ...blockFields, type: z.literal('carousel'), items: z.array(asset).max(24) }),
      z.object({ ...blockFields, type: z.literal('button'), label: asset.shape.label, url }),
      z.object({ ...blockFields, type: z.literal('progress'), label: z.string().max(150), source: z.enum(['manual', 'project']), value: z.number().int().min(0).max(100) }),
      z.object({ ...blockFields, type: z.literal('documents') }),
      z.object({ ...blockFields, type: z.literal('metadata') }),
    ])).max(60),
  })).max(32),
}).refine((doc) => unique(doc.sections.map((section) => section.id)) && unique(doc.sections.flatMap((section) => section.blocks.map((block) => block.id))), 'Sections and blocks must have unique IDs.');

const status = z.enum(['todo', 'in_progress', 'review', 'finalizing', 'blocked', 'done', 'canceled']);
const workItem = z.object({
  id, title: name, kind: z.enum(['task', 'milestone']), parentId: id.nullable(),
  status, priority: z.enum(['low', 'normal', 'high', 'urgent']), assignee: z.string().max(100),
  start: date.or(z.literal('')), due: date.or(z.literal('')), blockers: text, notes: text,
  dependsOn: z.array(id).max(50),
  completedOn: date.or(z.literal('')),
});
const fieldKind = z.enum(['text', 'number', 'date', 'select', 'checkbox', 'relation', 'rollup', 'formula']);
const field = z.object({
  id, name, kind: fieldKind, options: z.array(name).max(20).default([]),
  source: id.optional(), targetField: name.optional(), multiple: z.boolean().optional(),
  calculation: z.enum(['count', 'sum', 'average', 'percent', 'add', 'subtract', 'multiply', 'divide']).optional(),
  right: id.optional(),
});
export const externalLinkProvider = z.enum(['google-drive', 'onedrive', 'dropbox', 'mega', 'webdav', 'other']);
export const externalLink = z.object({
  id,
  label: z.string().trim().min(1).max(120),
  url: z.string().trim().max(2048).refine((value) =>
    /^https?:\/\//i.test(value) && !/[\\\x00-\x1f\x7f]/.test(value),
    'Use an HTTP(S) URL.',
  ),
  provider: externalLinkProvider.default('other'),
  kind: z.enum(['folder', 'file', 'video', 'doc', 'other']).default('other'),
});
export const resource = z.discriminatedUnion('kind', [
  z.object({ kind: z.literal('record'), projectId: id, databaseId: id, recordId: id }),
  z.object({ kind: z.literal('task'), projectId: id, recordId: id }),
  z.object({ kind: z.literal('page'), projectId: id, recordId: id }),
  z.object({ kind: z.literal('report'), projectId: id, recordId: id }),
  z.object({ kind: z.literal('content'), category: contentKinds, id }),
]);
const cell = z.union([z.string().max(4000), z.number().finite(), z.boolean(), z.array(resource).max(30)]);
const view = z.object({
  id, title: name, kind: z.enum(['table', 'board', 'list', 'calendar', 'timeline', 'gallery']),
  groupBy: id.optional(), dateField: id.optional(), endDateField: id.optional(),
  sortField: id.optional(), direction: z.enum(['asc', 'desc']).default('asc'),
  filterField: id.optional(), filterValue: z.string().max(100).default(''),
});
const table = z.object({
  id, title: name, fields: z.array(field).max(36),
  records: z.array(z.object({ id, title: name, cells: z.record(cell) })).max(1000),
  views: z.array(view).min(1).max(20),
});
const edgeStyle = z.enum(['solid', 'dashed', 'animated']);
const colorToken = z.string().max(24).optional();
const node = z.object({
  id, label: name, x: z.number().min(-20000).max(20000), y: z.number().min(-20000).max(20000),
  shape: z.enum(['step', 'decision', 'start']),
  resource: resource.optional(),
  notes: z.string().max(2000).optional(),
  color: colorToken,
  status: z.string().max(40).optional(),
  width: z.number().min(120).max(640).optional(),
  height: z.number().min(64).max(480).optional(),
  links: z.array(externalLink).max(16).optional(),
});
const edge = z.object({
  id, from: id, to: id, label: z.string().max(100),
  style: edgeStyle.optional(),
  color: colorToken,
});
const stage = z.object({
  id, name,
  color: colorToken,
  description: z.string().max(300).optional(),
});
const shot = z.object({
  id, name, notes: text,
  taskId: id.optional(),
  statuses: z.record(status),
  duration: z.string().max(40).optional(),
  frames: z.string().max(40).optional(),
  version: z.string().max(32).optional(),
  mediaUrl: mediaUrl.optional(),
  refUrl: mediaUrl.optional(),
  links: z.array(externalLink).max(16).optional(),
  resource: resource.optional(),
});
const sequence = z.object({
  id, name, shots: z.array(shot).max(150),
  summary: z.string().max(500).optional(),
  links: z.array(externalLink).max(16).optional(),
  resource: resource.optional(),
});
const customRelationEdge = z.object({
  id,
  from: z.string().min(1).max(220),
  to: z.string().min(1).max(220),
  label: z.string().max(80).default(''),
  style: edgeStyle.optional(),
});
const boardNode = z.object({
  id,
  title: z.string().trim().min(1).max(140),
  body: z.string().max(4000).optional(),
  cardKind: z.enum(['entity', 'note', 'media', 'link']).default('note'),
  x: z.number().min(-20000).max(20000),
  y: z.number().min(-20000).max(20000),
  width: z.number().min(160).max(900).default(260),
  height: z.number().min(80).max(900).default(150),
  color: colorToken,
  status: z.string().max(40).optional(),
  resource: resource.optional(),
  links: z.array(externalLink).max(16).optional(),
});
const boardFrame = z.object({
  id,
  title: z.string().trim().min(1).max(120),
  x: z.number().min(-20000).max(20000),
  y: z.number().min(-20000).max(20000),
  width: z.number().min(200).max(4000).default(520),
  height: z.number().min(160).max(4000).default(360),
  color: colorToken,
});
const graph = z.discriminatedUnion('kind', [
  z.object({ id, title: name, kind: z.literal('flow'), nodes: z.array(node).max(300), edges: z.array(edge).max(700) }),
  z.object({ id, title: name, kind: z.literal('star'), stages: z.array(stage).max(24), sequences: z.array(sequence).max(80) }),
  z.object({
    id, title: name, kind: z.literal('connections'),
    pinned: z.record(z.string().max(220), z.object({ x: z.number().min(-20000).max(20000), y: z.number().min(-20000).max(20000) })).optional(),
    customEdges: z.array(customRelationEdge).max(300).optional(),
    hiddenGroups: z.array(z.string().max(60)).max(20).optional(),
  }),
  z.object({
    id, title: name, kind: z.literal('board'),
    nodes: z.array(boardNode).max(200).default([]),
    edges: z.array(edge).max(400).default([]),
    frames: z.array(boardFrame).max(50).default([]),
  }),
]);

export const reportSnapshot = z.object({
  id, title: name, from: date, to: date, note: text,
  done: z.array(name), blocked: z.array(name), upcoming: z.array(z.object({ title: name, due: date })),
  percent: z.number().int().min(0).max(100),
});
export const workspaceData = z.object({
  schemaVersion: z.literal(1),
  tasks: z.array(workItem).max(2000),
  databases: z.array(table).max(36),
  diagrams: z.array(graph).max(40),
  pages: z.array(z.object({ id, title: name, layout })).max(40),
  reports: z.array(reportSnapshot).max(80),
});
export type WorkData = z.infer<typeof workspaceData>;
export type Resource = z.infer<typeof resource>;
export type ContentKind = z.infer<typeof contentKinds>;
export type Layout = z.infer<typeof layout>;
export const version = z.number().int().min(0);
export const slugId = id;
export const publicationKind = z.enum(['page', 'diagram', 'report']);
export const reportRequest = reportSnapshot.pick({ title: true, from: true, to: true, note: true }).extend({ revision: version });
export const projectRole = z.enum(['editor', 'viewer']);
export const membership = z.object({
  revision: version,
  people: z.array(z.object({ username: name, role: projectRole })).max(100),
  teams: z.array(z.object({ id, role: projectRole })).max(30),
});
export const workspaceComment = z.object({ body: z.string().trim().min(1).max(3000), revision: version });

export function emptyWorkspace(): WorkData {
  return { schemaVersion: 1, tasks: [], databases: [], diagrams: [], pages: [], reports: [] };
}
function unique(values: string[]) {
  return new Set(values).size === values.length;
}
function containsCycle(items: WorkData['tasks'], links: (item: WorkData['tasks'][number]) => string[]) {
  const lookup = new Map(items.map((item) => [item.id, item]));
  const visiting = new Set<string>();
  const checked = new Set<string>();
  const visit = (key: string): boolean => {
    if (visiting.has(key)) return true;
    if (checked.has(key)) return false;
    const item = lookup.get(key);
    if (!item) return true;
    visiting.add(key);
    const invalid = links(item).some(visit);
    visiting.delete(key);
    checked.add(key);
    return invalid;
  };
  return items.some((item) => visit(item.id));
}
export function validateWorkspace(data: WorkData): string | undefined {
  if (![data.tasks, data.databases, data.diagrams, data.pages, data.reports].every((list) => unique(list.map((item) => item.id)))) return 'Duplicate item IDs.';
  if (containsCycle(data.tasks, (item) => item.parentId ? [item.parentId] : []) || containsCycle(data.tasks, (item) => item.dependsOn)) return 'Task hierarchy and dependencies must refer to existing tasks and cannot form a loop.';
  if (data.tasks.some((item) => item.start && item.due && item.start > item.due)) return 'A due date cannot precede its start date.';
  for (const database of data.databases) {
    if (!unique(database.fields.map((field) => field.id)) || !unique(database.records.map((row) => row.id)) || !unique(database.views.map((entry) => entry.id))) return 'Database fields, records, and views need unique IDs.';
    const fields = new Map(database.fields.map((field) => [field.id, field]));
    for (const field of database.fields) {
      if (field.kind === 'formula' && (!field.source || !field.right || fields.get(field.source)?.kind !== 'number' || fields.get(field.right)?.kind !== 'number' || !['add', 'subtract', 'multiply', 'divide'].includes(field.calculation ?? ''))) return 'Formulas require two number fields and an arithmetic operation.';
      if (field.kind === 'rollup' && (!field.source || fields.get(field.source)?.kind !== 'relation' || !['count', 'sum', 'average', 'percent'].includes(field.calculation ?? ''))) return 'Rollups require a relation field and an aggregation.';
    }
    for (const record of database.records) {
      for (const [key, value] of Object.entries(record.cells)) {
        const type = fields.get(key)?.kind;
        const valid = (type === 'text' && typeof value === 'string') ||
          (type === 'select' && typeof value === 'string' && fields.get(key)!.options.includes(value)) ||
          (type === 'date' && date.safeParse(value).success) || (type === 'number' && typeof value === 'number') ||
          (type === 'checkbox' && typeof value === 'boolean') || (type === 'relation' && Array.isArray(value) && (fields.get(key)?.multiple !== false || value.length <= 1));
        if (!valid) return 'A cell does not match its field type.';
      }
    }
  }
  for (const item of data.diagrams) {
    if (item.kind === 'flow') {
      const ids = new Set(item.nodes.map((node) => node.id));
      if (ids.size !== item.nodes.length || !unique(item.edges.map((edge) => edge.id)) || item.edges.some((edge) => !ids.has(edge.from) || !ids.has(edge.to) || edge.from === edge.to)) return 'Flowchart links need two existing nodes.';
    }
    if (item.kind === 'board') {
      const ids = new Set(item.nodes.map((node) => node.id));
      if (ids.size !== item.nodes.length || !unique(item.frames.map((frame) => frame.id)) || !unique(item.edges.map((edge) => edge.id)) || item.edges.some((edge) => !ids.has(edge.from) || !ids.has(edge.to) || edge.from === edge.to)) return 'Spatial board links need two existing cards and unique IDs.';
    }
    if (item.kind === 'star') {
      const stages = new Set(item.stages.map((stage) => stage.id));
      const shots = item.sequences.flatMap((sequence) => sequence.shots);
      if (stages.size !== item.stages.length || !unique(item.sequences.map((item) => item.id)) || !unique(shots.map((item) => item.id)) || shots.some((shot) => Object.keys(shot.statuses).some((key) => !stages.has(key)))) return 'Star Chart references must match existing stages and shots.';
    }
    if (item.kind === 'connections' && item.customEdges) {
      if (!unique(item.customEdges.map((edge) => edge.id)) || item.customEdges.some((edge) => edge.from === edge.to)) return 'Connection edges must be unique and link two different items.';
    }
  }
}
export function completion(tasks: WorkData['tasks']) {
  const active = tasks.filter((item) => item.status !== 'canceled');
  const parents = new Set(active.map((item) => item.parentId));
  const leaves = active.filter((item) => !parents.has(item.id));
  return leaves.length ? Math.round(100 * leaves.filter((item) => item.status === 'done').length / leaves.length) : 0;
}

export function freezeLayout(doc: Layout, percent: number): Layout {
  return {
    ...doc,
    sections: doc.sections.map((section) => ({
      ...section,
      blocks: section.blocks.map((block) => block.type === 'progress' && block.source === 'project'
        ? { ...block, source: 'manual', value: percent }
        : block),
    })),
  };
}

export function makeReport(tasks: WorkData['tasks'], input: z.infer<typeof reportRequest>, id: string) {
  const inside = (date: string) => date && date >= input.from && date <= input.to;
  return {
    id, title: input.title, from: input.from, to: input.to, note: input.note,
    done: tasks.filter((item) => item.status === 'done' && inside(item.completedOn)).map((item) => item.title),
    blocked: tasks.filter((item) => item.status === 'blocked').map((item) => item.title),
    upcoming: tasks.filter((item) => !['done', 'canceled'].includes(item.status) && item.due >= input.to).sort((a, b) => a.due.localeCompare(b.due)).slice(0, 20).map(({ title, due }) => ({ title, due })),
    percent: completion(tasks),
  };
}
