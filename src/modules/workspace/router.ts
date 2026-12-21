import { randomUUID } from 'node:crypto';
import { Prisma, type ProjectWorkspace } from '@prisma/client';
import { Router, type Request, type Response } from 'express';
import { z } from 'zod';
import { prisma } from '../../config/prisma.js';
import { ensureProjectDriveFolder, extractProjectDriveMeta, isGoogleDriveConfigured } from '../../config/google-drive.js';
import { auth, canWriteGallery, canWriteLore, canWriteNews, canWriteProjects } from '../../middleware/auth.js';
import { AuthorshipError, verifiedInteraction } from '../content-authorship/service.js';
import { emitToUsers } from '../../realtime/events.js';
import type { AuthUser } from '../../types/auth.js';
import { fail, ok } from '../../utils/response.js';
import { categoryToEntityType } from '../../utils/serializers.js';
import {
  completion, contentKinds, emptyWorkspace, freezeLayout, layout, makeReport, membership,
  publicationKind, reportRequest, slugId, validateWorkspace, version, workspaceComment, workspaceData,
  type ContentKind, type Layout, type Resource, type WorkData,
} from './contracts.js';

export const workspaceRouter = Router();
workspaceRouter.use(auth, (_req, res, next) => {
  res.set('Cache-Control', 'private, no-store');
  next();
});

type Role = 'owner' | 'editor' | 'viewer';
type PublicationKind = z.infer<typeof publicationKind>;
type Publication = { kind: PublicationKind; id: string; title: string; publishedAt: string; snapshot: unknown };
type CatalogItem = {
  reference: Resource;
  title: string;
  group: string;
  category?: string;
  summary?: string;
  thumbnail?: string;
  status?: string;
  progress?: number;
  values?: Record<string, string | number | boolean>;
};
const emptyLayout = { schemaVersion: 1, sections: [] };
const json = (value: unknown) => value as Prisma.InputJsonValue;
const list = <T>(value: Prisma.JsonValue) => (Array.isArray(value) ? value : []) as T[];
const values = (row: ProjectWorkspace) => workspaceData.parse(row.data);
const maxBytes = 750_000;

class WorkspaceError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
  }
}

function route(handler: (req: Request, res: Response, user: AuthUser) => Promise<unknown>) {
  return (req: Request, res: Response, next: (error: unknown) => void) => {
    Promise.resolve(handler(req, res, req.user!)).catch((error: unknown) => {
      if (error instanceof WorkspaceError) return fail(res, error.status, error.message, error.status === 409 ? 'REVISION_CONFLICT' : 'WORKSPACE_ERROR');
      if (error instanceof AuthorshipError) return fail(res, error.status, error.message, error.code);
      if (error instanceof z.ZodError) return fail(res, 422, error.issues[0]?.message ?? 'Invalid workspace data', 'VALIDATION_ERROR', error.issues);
      if (error instanceof Prisma.PrismaClientKnownRequestError && ['P2002', 'P2034'].includes(error.code)) {
        return fail(res, 409, 'Someone saved changes first. Reload the latest revision.', 'REVISION_CONFLICT');
      }
      next(error);
    });
  };
}

function contentCategory(kind: ContentKind) {
  return kind === 'tech' ? 'technology' : kind;
}
function canEditLayout(user: AuthUser, kind: ContentKind) {
  if (user.role === 'guest') return false;
  if (kind === 'project') return canWriteProjects(user);
  if (kind === 'gallery') return canWriteGallery(user);
  if (kind === 'news') return canWriteNews(user);
  return canWriteLore(user, contentCategory(kind));
}
async function contentTitle(kind: ContentKind, id: string) {
  if (kind === 'project') return (await prisma.project.findUnique({ where: { id }, select: { title: true } }))?.title;
  if (kind === 'gallery') return (await prisma.galleryItem.findUnique({ where: { id }, select: { title: true } }))?.title;
  if (kind === 'news') return (await prisma.news.findFirst({ where: { id, hasDetail: true }, select: { text: true } }))?.text;
  const category = categoryToEntityType(contentCategory(kind));
  if (category) return (await prisma.loreItem.findFirst({ where: { id, category }, select: { name: true } }))?.name;
}

const layoutParams = z.object({ kind: contentKinds, id: slugId });
async function requireContent(req: Request, user: AuthUser, edit: boolean) {
  const params = layoutParams.parse(req.params);
  if (edit && !canEditLayout(user, params.kind)) throw new WorkspaceError(403, 'You can’t edit this layout.');
  const title = await contentTitle(params.kind, params.id);
  if (!title) throw new WorkspaceError(404, 'Content page not found.');
  return { kind: params.kind, entityId: params.id };
}
workspaceRouter.get('/layouts/:kind/:id', route(async (req, res, user) => {
  const key = await requireContent(req, user, false);
  const current = await prisma.contentLayout.findUnique({ where: { kind_entityId: key }, select: { published: true } });
  return ok(res, current?.published ?? null);
}));
workspaceRouter.get('/layouts/:kind/:id/draft', route(async (req, res, user) => {
  const key = await requireContent(req, user, true);
  const current = await prisma.contentLayout.findUnique({ where: { kind_entityId: key } });
  const workspace = key.kind === 'project' ? await prisma.projectWorkspace.findUnique({ where: { projectId: key.entityId } }) : null;
  const canReadProgress = workspace && await roleFor(workspace, user) !== null;
  return ok(res, {
    revision: current?.revision ?? 0, draft: current?.draft ?? emptyLayout, published: Boolean(current?.published),
    progress: canReadProgress ? completion(values(workspace).tasks) : null,
  });
}));
workspaceRouter.put('/layouts/:kind/:id/draft', route(async (req, res, user) => {
  const key = await requireContent(req, user, true);
  const input = z.object({ revision: version, draft: layout, action: z.enum(['save', 'publish', 'unpublish']) }).parse(req.body);
  const current = await prisma.contentLayout.findUnique({ where: { kind_entityId: key } });
  if ((current?.revision ?? 0) !== input.revision) throw new WorkspaceError(409, 'This layout has a newer revision.');
  if (Buffer.byteLength(JSON.stringify(input.draft)) > maxBytes) throw new WorkspaceError(422, 'This layout is too large.');
  let snapshot = input.draft;
  const usesProject = input.draft.sections.some((section) => section.blocks.some((block) => block.type === 'progress' && block.source === 'project'));
  if (usesProject && input.action === 'publish') {
    const workspace = key.kind === 'project' ? await prisma.projectWorkspace.findUnique({ where: { projectId: key.entityId } }) : null;
    if (!workspace || await roleFor(workspace, user) !== 'owner') throw new WorkspaceError(403, 'Only the workspace owner can publish project progress.');
    snapshot = freezeLayout(input.draft, completion(values(workspace).tasks));
  }
  const update = {
    draft: json(input.draft),
    revision: input.revision + 1,
    ...(input.action === 'publish' ? { published: json(snapshot) } : input.action === 'unpublish' ? { published: Prisma.DbNull } : {}),
  };
  if (current) {
    const result = await prisma.contentLayout.updateMany({ where: { ...key, revision: input.revision }, data: update });
    if (!result.count) throw new WorkspaceError(409, 'This layout has a newer revision.');
  } else {
    await prisma.contentLayout.create({ data: { ...key, ...update } });
  }
  return ok(res, { revision: update.revision, draft: input.draft, published: input.action === 'publish' || (input.action === 'save' && Boolean(current?.published)) });
}));

type TeamMembership = { id: string; role: 'editor' | 'viewer' };
type PersonMembership = { username: string; role: 'editor' | 'viewer' };
async function teamIds(user: AuthUser) {
  const teams = await prisma.team.findMany({
    where: { OR: [{ leader: user.username }, { members: { array_contains: [user.username] } }] },
    select: { id: true },
  });
  return new Set(teams.map((team) => team.id));
}
function access(row: ProjectWorkspace, user: AuthUser, teams: Set<string>): Role | null {
  if (user.role === 'guest') return null;
  if (row.ownerId === user.id) return 'owner';
  const person = list<PersonMembership>(row.people).find((member) => member.username === user.username);
  if (person) return person.role;
  const matching = list<TeamMembership>(row.teams).filter((team) => teams.has(team.id));
  return matching.some((team) => team.role === 'editor') ? 'editor' : matching.length ? 'viewer' : null;
}
async function roleFor(row: ProjectWorkspace, user: AuthUser) {
  return access(row, user, row.ownerId === user.id || user.role === 'guest' ? new Set() : await teamIds(user));
}
async function requireWorkspace(req: Request, user: AuthUser, needed?: 'owner' | 'editor') {
  const projectId = slugId.parse(req.params.projectId);
  const row = await prisma.projectWorkspace.findUnique({ where: { projectId } });
  const role = row ? await roleFor(row, user) : null;
  if (!row || !role) throw new WorkspaceError(404, 'Workspace unavailable.');
  if ((needed === 'owner' && role !== 'owner') || (needed === 'editor' && role === 'viewer')) throw new WorkspaceError(403, 'You don’t have permission for this action.');
  return { row, role };
}

export async function canAccessProjectWorkspace(projectId: string, user: AuthUser): Promise<Role | null> {
  if (!slugId.safeParse(projectId).success || user.role === 'guest') return null;
  const row = await prisma.projectWorkspace.findUnique({ where: { projectId } });
  if (!row) return null;
  return roleFor(row, user);
}

export async function workspaceMemberUsernames(projectId: string, exclude?: string): Promise<string[]> {
  const row = await prisma.projectWorkspace.findUnique({
    where: { projectId },
    select: { ownerId: true, people: true, teams: true },
  });
  if (!row) return [];
  const teamIdsList = list<TeamMembership>(row.teams).map((team) => team.id);
  const [owner, teams] = await Promise.all([
    prisma.user.findUnique({ where: { id: row.ownerId }, select: { username: true } }),
    teamIdsList.length
      ? prisma.team.findMany({ where: { id: { in: teamIdsList } }, select: { leader: true, members: true } })
      : Promise.resolve([]),
  ]);
  const names = new Set<string>();
  if (owner?.username) names.add(owner.username);
  for (const person of list<PersonMembership>(row.people)) names.add(person.username);
  for (const team of teams) {
    if (team.leader) names.add(team.leader);
    for (const member of list<string>(team.members)) names.add(member);
  }
  if (exclude) names.delete(exclude);
  return [...names];
}

async function broadcastWorkspaceUpdated(projectId: string, revision: number, actor: string, action: string) {
  const recipients = await workspaceMemberUsernames(projectId, actor);
  if (recipients.length) {
    emitToUsers(recipients, 'workspace.updated', {
      projectId,
      revision,
      actor,
      action,
      at: new Date().toISOString(),
    });
  }
}

function resourceKey(ref: Resource) {
  if (ref.kind === 'content') return [ref.kind, ref.category, ref.id].join(':');
  return [ref.kind, ref.projectId, ref.kind === 'record' ? ref.databaseId : '', ref.recordId].join(':');
}
function references(data: WorkData) {
  const result: Resource[] = [];
  for (const db of data.databases) {
    for (const row of db.records) {
      for (const value of Object.values(row.cells)) if (Array.isArray(value)) result.push(...value);
    }
  }
  for (const diagram of data.diagrams) {
    if (diagram.kind === 'flow' || diagram.kind === 'board') {
      for (const node of diagram.nodes) if (node.resource) result.push(node.resource);
    } else if (diagram.kind === 'star') {
      for (const seq of diagram.sequences) {
        if (seq.resource) result.push(seq.resource);
        for (const shot of seq.shots) if (shot.resource) result.push(shot.resource);
      }
    }
  }
  return result;
}
function pageSummary(doc: Layout): string {
  for (const section of doc.sections) {
    for (const block of section.blocks) {
      if ((block.type === 'text' || block.type === 'callout') && block.body.trim()) {
        return block.body.trim().slice(0, 180);
      }
    }
  }
  return '';
}
async function resources(user: AuthUser, own: ProjectWorkspace, data: WorkData, includeChoices = false, extraRefs: Resource[] = []) {
  const refs = extraRefs.length ? [...references(data), ...extraRefs] : references(data);
  const keys = new Set(refs.map(resourceKey));
  const refProjects = [...new Set(refs.flatMap((ref) => ref.kind === 'content' ? [] : [ref.projectId]))];
  const memberships = await teamIds(user);
  const other = await prisma.projectWorkspace.findMany({
    where: {
      projectId: { not: own.projectId },
      ...(includeChoices ? {
        OR: [
          { ownerId: user.id },
          { people: { array_contains: [{ username: user.username, role: 'editor' }] } },
          { people: { array_contains: [{ username: user.username, role: 'viewer' }] } },
          ...[...memberships].flatMap((id) => [
            { teams: { array_contains: [{ id, role: 'editor' }] } },
            { teams: { array_contains: [{ id, role: 'viewer' }] } },
          ]),
          { projectId: { in: refProjects } },
        ],
      } : { projectId: { in: refProjects } }),
    },
    include: { project: { select: { title: true } } },
  });
  const ownTitle = await contentTitle('project', own.projectId);
  const result: CatalogItem[] = [];
  const add = (entry: CatalogItem) => {
    if (includeChoices || keys.has(resourceKey(entry.reference))) result.push(entry);
  };
  for (const entry of [{ projectId: own.projectId, title: ownTitle ?? 'Project', data }, ...other.filter((row) => access(row, user, memberships)).map((row) => ({ projectId: row.projectId, title: row.project.title, data: values(row) }))]) {
    for (const task of entry.data.tasks) {
      add({
        reference: { kind: 'task', projectId: entry.projectId, recordId: task.id },
        title: task.title,
        group: entry.title,
        category: 'task',
        summary: task.notes ? task.notes.slice(0, 160) : undefined,
        status: task.status,
        progress: task.status === 'done' ? 100 : task.status === 'in_progress' ? 50 : task.status === 'review' ? 75 : task.status === 'finalizing' ? 90 : 0,
        values: { done: task.status === 'done', status: task.status },
      });
    }
    for (const page of entry.data.pages) {
      add({
        reference: { kind: 'page', projectId: entry.projectId, recordId: page.id },
        title: page.title,
        group: 'Pages',
        category: 'page',
        summary: pageSummary(page.layout) || undefined,
      });
    }
    for (const report of entry.data.reports) {
      add({
        reference: { kind: 'report', projectId: entry.projectId, recordId: report.id },
        title: report.title,
        group: 'Reports',
        category: 'report',
        summary: report.note ? report.note.slice(0, 160) : `${report.from} → ${report.to}`,
        progress: report.percent,
        values: { percent: report.percent, from: report.from, to: report.to },
      });
    }
    for (const db of entry.data.databases) for (const row of db.records) {
      const fields = new Map(db.fields.map((field) => [field.id, field.name]));
      const scalarCells = Object.fromEntries(Object.entries(row.cells).flatMap(([key, value]) =>
        Array.isArray(value) ? [] : [[fields.get(key) ?? key, value]]));
      add({
        reference: { kind: 'record', projectId: entry.projectId, databaseId: db.id, recordId: row.id },
        title: row.title,
        group: entry.title + ' / ' + db.title,
        category: 'record',
        values: scalarCells,
      });
    }
  }
  const content = refs.filter((ref) => ref.kind === 'content');
  const search = (kind: ContentKind) => ({ in: content.filter((ref) => ref.category === kind).map((ref) => ref.id) });
  if (content.length || includeChoices) {
    const count = includeChoices ? 100 : undefined;
    const [projects, lore, gallery, news] = await Promise.all([
      prisma.project.findMany({ where: includeChoices ? { OR: [{ archived: false }, { id: search('project') }] } : { id: search('project') }, select: { id: true, title: true, shortDesc: true, thumbnail: true, status: true }, take: count, orderBy: { updatedAt: 'desc' } }),
      prisma.loreItem.findMany({ where: includeChoices ? {} : { id: { in: content.map((ref) => ref.id) } }, select: { id: true, name: true, category: true, shortDesc: true, thumbnail: true }, take: count, orderBy: { updatedAt: 'desc' } }),
      prisma.galleryItem.findMany({ where: includeChoices ? {} : { id: search('gallery') }, select: { id: true, title: true, caption: true, thumbnail: true }, take: count, orderBy: { uploadDate: 'desc' } }),
      prisma.news.findMany({ where: { hasDetail: true, ...(includeChoices ? {} : { id: search('news') }) }, select: { id: true, text: true, thumbnail: true }, take: count, orderBy: { publishDate: 'desc' } }),
    ]);
    for (const item of projects) add({ reference: { kind: 'content', category: 'project', id: item.id }, title: item.title, group: 'Projects', category: 'project', summary: item.shortDesc?.slice(0, 160) || undefined, thumbnail: item.thumbnail || undefined, status: item.status });
    const kinds = { character: 'characters', place: 'places', technology: 'tech', creature: 'creatures', event: 'events', other: 'other' } as const;
    for (const item of lore) {
      const kind = kinds[item.category as keyof typeof kinds];
      if (kind) add({ reference: { kind: 'content', category: kind, id: item.id }, title: item.name, group: 'Lore', category: kind, summary: item.shortDesc?.slice(0, 160) || undefined, thumbnail: item.thumbnail || undefined });
    }
    for (const item of gallery) add({ reference: { kind: 'content', category: 'gallery', id: item.id }, title: item.title, group: 'Gallery', category: 'gallery', summary: item.caption?.slice(0, 160) || undefined, thumbnail: item.thumbnail || undefined });
    for (const item of news) add({ reference: { kind: 'content', category: 'news', id: item.id }, title: item.text, group: 'News', category: 'news', thumbnail: item.thumbnail || undefined });
  }
  return result;
}

function filterVisibleData(data: WorkData, known: Set<string>): WorkData {
  const allowed = (ref: Resource) => known.has(resourceKey(ref));
  return {
    ...data,
    databases: data.databases.map((db) => ({
      ...db, records: db.records.map((record) => ({
        ...record, cells: Object.fromEntries(Object.entries(record.cells).map(([key, value]) => [key, Array.isArray(value) ? value.filter(allowed) : value])),
      })),
    })),
    diagrams: data.diagrams.map((diagram) => {
      if (diagram.kind === 'flow') {
        return { ...diagram, nodes: diagram.nodes.map((node) => ({ ...node, resource: node.resource && allowed(node.resource) ? node.resource : undefined })) };
      }
      if (diagram.kind === 'board') {
        return { ...diagram, nodes: diagram.nodes.map((node) => ({ ...node, resource: node.resource && allowed(node.resource) ? node.resource : undefined })) };
      }
      if (diagram.kind === 'star') {
        return {
          ...diagram,
          sequences: diagram.sequences.map((seq) => ({
            ...seq,
            resource: seq.resource && allowed(seq.resource) ? seq.resource : undefined,
            shots: seq.shots.map((shot) => ({ ...shot, resource: shot.resource && allowed(shot.resource) ? shot.resource : undefined })),
          })),
        };
      }
      return diagram;
    }),
  };
}

async function visibleData(row: ProjectWorkspace, user: AuthUser, data: WorkData) {
  if (!references(data).length) return data;
  const known = new Set((await resources(user, row, data)).map((entry) => resourceKey(entry.reference)));
  return filterVisibleData(data, known);
}

function preserveHiddenReferences(next: WorkData, previous: WorkData, available: WorkData): WorkData {
  const indexRecords = (data: WorkData) => {
    const map = new Map<string, WorkData['databases'][number]['records'][number]>();
    for (const db of data.databases) {
      for (const row of db.records) map.set(`${db.id}:${row.id}`, row);
    }
    return map;
  };
  const prevRecords = indexRecords(previous);
  const availRecords = indexRecords(available);
  const prevDiagrams = new Map(previous.diagrams.map((item) => [item.id, item]));
  const availDiagrams = new Map(available.diagrams.map((item) => [item.id, item]));
  return {
    ...next,
    databases: next.databases.map((db) => ({
      ...db,
      records: db.records.map((record) => {
        const old = prevRecords.get(`${db.id}:${record.id}`);
        const visible = availRecords.get(`${db.id}:${record.id}`);
        const cells = { ...record.cells };
        for (const field of db.fields) {
          if (field.kind !== 'relation') continue;
          const prior = old?.cells[field.id];
          if (!Array.isArray(prior)) continue;
          const rendered = visible?.cells[field.id];
          const keys = new Set(Array.isArray(rendered) ? rendered.map(resourceKey) : []);
          const inaccessible = prior.filter((ref) => !keys.has(resourceKey(ref)));
          const edited = cells[field.id];
          if (inaccessible.length && field.multiple === false && (!Array.isArray(edited) || edited.length === 0)) cells[field.id] = inaccessible.slice(0, 1);
          if (inaccessible.length && field.multiple !== false) cells[field.id] = [...(Array.isArray(edited) ? edited : []), ...inaccessible].slice(0, 30);
        }
        return { ...record, cells };
      }),
    })),
    diagrams: next.diagrams.map((diagram) => {
      const original = prevDiagrams.get(diagram.id);
      const visible = availDiagrams.get(diagram.id);
      if (diagram.kind === 'flow' && original?.kind === 'flow' && visible?.kind === 'flow') {
        const origNodes = new Map(original.nodes.map((item) => [item.id, item.resource]));
        const visNodes = new Map(visible.nodes.map((item) => [item.id, item.resource]));
        return { ...diagram, nodes: diagram.nodes.map((node) => {
          const prior = origNodes.get(node.id);
          return !node.resource && prior && !visNodes.get(node.id)
            ? { ...node, resource: prior } : node;
        }) };
      }
      if (diagram.kind === 'board' && original?.kind === 'board' && visible?.kind === 'board') {
        const origNodes = new Map(original.nodes.map((item) => [item.id, item.resource]));
        const visNodes = new Map(visible.nodes.map((item) => [item.id, item.resource]));
        return { ...diagram, nodes: diagram.nodes.map((node) => {
          const prior = origNodes.get(node.id);
          return !node.resource && prior && !visNodes.get(node.id)
            ? { ...node, resource: prior } : node;
        }) };
      }
      if (diagram.kind === 'star' && original?.kind === 'star' && visible?.kind === 'star') {
        const origSeqs = new Map(original.sequences.map((item) => [item.id, item]));
        const visSeqs = new Map(visible.sequences.map((item) => [item.id, item]));
        return {
          ...diagram,
          sequences: diagram.sequences.map((seq) => {
            const origSeq = origSeqs.get(seq.id);
            const visSeq = visSeqs.get(seq.id);
            const origShots = new Map(origSeq?.shots.map((item) => [item.id, item.resource]) ?? []);
            const visShots = new Map(visSeq?.shots.map((item) => [item.id, item.resource]) ?? []);
            return {
              ...seq,
              resource: !seq.resource && origSeq?.resource && !visSeq?.resource ? origSeq.resource : seq.resource,
              shots: seq.shots.map((shot) => {
                const prior = origShots.get(shot.id);
                return !shot.resource && prior && !visShots.get(shot.id)
                  ? { ...shot, resource: prior } : shot;
              }),
            };
          }),
        };
      }
      return diagram;
    }),
  };
}

async function save(row: ProjectWorkspace, user: AuthUser, revision: number, data: WorkData, action: string, changes: Prisma.ProjectWorkspaceUpdateManyMutationInput = {}) {
  const invalid = validateWorkspace(data);
  if (invalid) throw new WorkspaceError(422, invalid);
  if (Buffer.byteLength(JSON.stringify(data)) > maxBytes) throw new WorkspaceError(422, 'This workspace has reached its storage limit.');
  const next = revision + 1;
  await prisma.$transaction(async (tx) => {
    const result = await tx.projectWorkspace.updateMany({ where: { projectId: row.projectId, revision }, data: { ...changes, revision: next, data: json(data) } });
    if (!result.count) throw new WorkspaceError(409, 'Someone saved changes first. Your draft is still open.');
    await tx.projectWorkspaceRevision.create({ data: { projectId: row.projectId, revision: next, actor: user.username, action, data: json(data) } });
    await tx.projectWorkspaceRevision.deleteMany({ where: { projectId: row.projectId, revision: { lte: next - 50 } } });
  });
  return next;
}

workspaceRouter.get('/projects/:projectId/published', route(async (req, res) => {
  const projectId = slugId.parse(req.params.projectId);
  const item = await prisma.projectWorkspace.findUnique({ where: { projectId }, select: { published: true } });
  return ok(res, item ? list<Publication>(item.published) : []);
}));
workspaceRouter.get('/projects/:projectId', route(async (req, res, user) => {
  const projectId = slugId.parse(req.params.projectId);
  const project = await prisma.project.findUnique({ where: { id: projectId }, select: { title: true, meta: true, workspace: true } });
  if (!project) throw new WorkspaceError(404, 'Project not found.');
  const driveFolder = extractProjectDriveMeta(project.meta);
  const driveAutoProvisionAvailable = isGoogleDriveConfigured();
  if (!project.workspace) {
    return ok(res, {
      title: project.title,
      canActivate: user.role !== 'guest' && canWriteProjects(user),
      driveFolder,
      driveAutoProvisionAvailable,
      workspace: null,
    });
  }
  const row = project.workspace;
  const role = await roleFor(row, user);
  if (!role) {
    return ok(res, {
      title: project.title,
      canActivate: false,
      driveFolder,
      driveAutoProvisionAvailable,
      workspace: null,
    });
  }

  return ok(res, {
    title: project.title,
    canActivate: false,
    driveFolder,
    driveAutoProvisionAvailable,
    workspace: {
      role, revision: row.revision, data: await visibleData(row, user, values(row)),
      people: role === 'owner' ? row.people : [], teams: role === 'owner' ? row.teams : [],
      published: list<Publication>(row.published).map(({ id, kind, title, publishedAt }) => ({ id, kind, title, publishedAt })),
    },
  });
}));
workspaceRouter.post('/projects/:projectId/drive-folder', route(async (req, res, user) => {
  const projectId = slugId.parse(req.params.projectId);
  const project = await prisma.project.findUnique({ where: { id: projectId }, select: { id: true, title: true, meta: true, workspace: true } });
  if (!project) throw new WorkspaceError(404, 'Project not found.');
  const canProjectWrite = user.role !== 'guest' && canWriteProjects(user);
  const wsRole = project.workspace ? await roleFor(project.workspace, user) : null;
  if (!canProjectWrite && wsRole !== 'owner' && wsRole !== 'editor') {
    throw new WorkspaceError(403, 'Editor access is required to link a Drive folder.');
  }
  const existing = extractProjectDriveMeta(project.meta);
  if (existing) {
    return ok(res, { driveFolder: existing, created: false });
  }
  if (!isGoogleDriveConfigured()) {
    throw new WorkspaceError(503, 'Google Drive Service Account is not configured on the backend.');
  }
  const ensured = await ensureProjectDriveFolder(project.title);
  if (!ensured) {
    throw new WorkspaceError(502, 'Unable to create or access the Google Drive project folder.');
  }
  const driveFolder = {
    folderId: ensured.folderId,
    folderName: ensured.folderName,
    url: ensured.url,
    provider: 'google-drive' as const,
    linkedAt: new Date().toISOString(),
  };
  const existingMeta = project.meta && typeof project.meta === 'object' && !Array.isArray(project.meta)
    ? project.meta as Record<string, unknown>
    : {};
  await prisma.project.update({
    where: { id: project.id },
    data: { meta: { ...existingMeta, drive: driveFolder } as Prisma.InputJsonObject },
  });
  return ok(res, { driveFolder, created: ensured.created });
}));
workspaceRouter.post('/projects/:projectId', route(async (req, res, user) => {
  if (user.role === 'guest' || !canWriteProjects(user)) throw new WorkspaceError(403, 'Project authors can activate workspaces.');
  const projectId = slugId.parse(req.params.projectId);
  if (!await contentTitle('project', projectId)) throw new WorkspaceError(404, 'Project not found.');
  await prisma.projectWorkspace.create({ data: { projectId, ownerId: user.id, data: json(emptyWorkspace()) } });
  return ok(res, { activated: true });
}));
workspaceRouter.put('/projects/:projectId', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user, 'editor');
  const input = z.object({ revision: version, data: workspaceData }).parse(req.body);
  const prev = values(row);
  const previousItems = new Map(prev.tasks.map((task) => [task.id, task]));
  const prevRefs = references(prev);
  const hasAnyRefs = prevRefs.length > 0 || references(input.data).length > 0;
  const knownKeys = hasAnyRefs
    ? new Set((await resources(user, row, input.data, false, prevRefs)).map((entry) => resourceKey(entry.reference)))
    : new Set<string>();
  const data = filterVisibleData(input.data, knownKeys);
  const previousReports = new Map(prev.reports.map((report) => [report.id, report]));
  data.reports = data.reports.flatMap((report) => {
    const saved = previousReports.get(report.id);
    return saved ? [{ ...saved, title: report.title, note: report.note }] : [];
  });
  const newAssignments = [...new Set(data.tasks.filter((task) => task.assignee && previousItems.get(task.id)?.assignee !== task.assignee).map((task) => task.assignee))];
  if (newAssignments.length) {
    const users = await prisma.user.findMany({ where: { username: { in: newAssignments }, accountStatus: 'active', role: { not: 'guest' } } });
    const allowed = await Promise.all(users.map((person) => roleFor(row, person)));
    if (users.length !== newAssignments.length || allowed.some((role) => !role)) throw new WorkspaceError(422, 'Assign tasks to active project members.');
  }
  const today = new Date().toISOString().slice(0, 10);
  data.tasks = data.tasks.map((task) => ({
    ...task,
    completedOn: task.status === 'done' ? previousItems.get(task.id)?.completedOn || today : '',
  }));
  const previousVisible = filterVisibleData(prev, knownKeys);
  const persisted = preserveHiddenReferences(data, prev, previousVisible);
  const revision = await save(row, user, input.revision, persisted, 'Workspace updated');
  void broadcastWorkspaceUpdated(row.projectId, revision, user.username, 'workspace.save').catch(() => undefined);
  return ok(res, { revision, data });
}));
workspaceRouter.get('/projects/:projectId/catalog', route(async (req, res, user) => {
  const { row, role } = await requireWorkspace(req, user);
  const assignedTeams = list<TeamMembership>(row.teams).map((team) => team.id);
  const teams = await prisma.team.findMany({
    where: role === 'owner' ? {} : { id: { in: assignedTeams } },
    select: { id: true, name: true, leader: true, members: true },
    orderBy: { name: 'asc' },
  });
  const teammates = new Set([
    ...list<PersonMembership>(row.people).map((member) => member.username),
    ...teams.filter((team) => assignedTeams.includes(team.id)).flatMap((team) => [team.leader, ...list<string>(team.members)]),
  ]);
  const people = await prisma.user.findMany({
    where: { accountStatus: 'active', role: { not: 'guest' }, ...(role === 'owner' ? {} : { OR: [{ id: row.ownerId }, { username: { in: [...teammates] } }] }) },
    select: { id: true, username: true },
    orderBy: { username: 'asc' },
  });
  return ok(res, {
    resources: await resources(user, row, values(row), true),
    teams: role === 'owner' ? teams.map(({ id, name }) => ({ id, name })) : [],
    people: people.filter((person) => person.id !== row.ownerId).map((person) => person.username),
    assignees: people.filter((person) => person.id === row.ownerId || teammates.has(person.username)).map((person) => person.username),
  });
}));
workspaceRouter.put('/projects/:projectId/members', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user, 'owner');
  const input = membership.parse(req.body);
  const ids = [...new Set(input.people.map((person) => person.username))];
  const teams = [...new Set(input.teams.map((team) => team.id))];
  const peopleCount = await prisma.user.count({ where: { username: { in: ids }, accountStatus: 'active', role: { not: 'guest' }, id: { not: row.ownerId } } });
  const teamCount = await prisma.team.count({ where: { id: { in: teams } } });
  if (peopleCount !== input.people.length || teamCount !== input.teams.length) throw new WorkspaceError(422, 'Choose active personnel or existing teams.');
  const revision = await save(row, user, input.revision, values(row), 'Project access updated', { people: json(input.people), teams: json(input.teams) });
  return ok(res, { revision });
}));
workspaceRouter.post('/projects/:projectId/reports', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user, 'editor');
  const input = reportRequest.parse(req.body);
  if (input.from > input.to) throw new WorkspaceError(422, 'Choose a valid date range.');
  const data = values(row);
  if (data.reports.length === 80) throw new WorkspaceError(422, 'Remove a report draft before creating another.');
  const report = makeReport(data.tasks, input, randomUUID());
  data.reports.push(report);
  const revision = await save(row, user, input.revision, data, 'Progress report created');
  void broadcastWorkspaceUpdated(row.projectId, revision, user.username, 'report.create').catch(() => undefined);
  return ok(res, { revision, report });
}));

function mapLayoutLinks(document: Layout, destination: (url: string) => string): Layout {
  return {
    ...document,
    sections: document.sections.map((section) => ({
      ...section,
      blocks: section.blocks.map((block) => block.type === 'button' ? { ...block, url: destination(block.url) } : block),
    })),
  };
}
const archiveLink = (projectId: string, kind: PublicationKind, id: string) =>
  '/projects/' + projectId + '?publication=' + kind + ':' + id;

function publicLayout(document: Layout, projectId: string, published: Publication[]) {
  return mapLayoutLinks(document, (value) => {
    if (!value.startsWith('/')) return value;
    const link = new URL(value, 'https://morneven.invalid');
    if (!/^\/projects\/[^/]+\/workspace(?:\/|$)/.test(link.pathname)) return value;
    if (link.pathname !== '/projects/' + projectId + '/workspace') return '';
    const kind = link.searchParams.get('view') === 'pages' ? 'page' : 'diagram';
    const id = link.searchParams.get(kind);
    return id && published.some((entry) => entry.id === id && entry.kind === kind)
      ? archiveLink(projectId, kind, id)
      : '';
  });
}

function snapshotFor(data: WorkData, kind: PublicationKind, id: string, published: Publication[], projectId: string) {
  if (kind === 'page') {
    const page = data.pages.find((item) => item.id === id);
    return page && { ...page, layout: publicLayout(freezeLayout(page.layout, completion(data.tasks)), projectId, published) };
  }
  if (kind === 'report') return data.reports.find((item) => item.id === id);
  const diagram = data.diagrams.find((item) => item.id === id);
  if (diagram?.kind === 'flow') return { ...diagram, nodes: diagram.nodes.map(({ resource: _resource, ...node }) => node) };
  if (diagram?.kind === 'board') return { ...diagram, nodes: diagram.nodes.map(({ resource: _resource, ...node }) => node) };
  if (diagram?.kind === 'star') return {
    ...diagram, sequences: diagram.sequences.map(({ resource: _seqResource, ...sequence }) => ({
      ...sequence, shots: sequence.shots.map(({ taskId: _taskId, resource: _shotResource, ...shot }) => shot),
    })),
  };
  if (diagram?.kind === 'connections') {
    // Published graphs link to approved snapshots. Live record relations are workspace-only.
    const entries = published.filter((item) => item.id !== id && (item.snapshot as { kind?: string }).kind !== 'publishedConnections').map(({ id, kind, title }) => ({ id, kind, title }));
    const entryIds = new Set(entries.map((entry) => entry.id));
    const edges = published.filter((item) => item.kind === 'page').flatMap((page) => {
      const document = layout.safeParse((page.snapshot as { layout?: unknown }).layout);
      if (!document.success) return [];
      const buttons = document.data.sections.flatMap((section) => section.blocks.flatMap((block) => block.type === 'button' ? [block.url] : []));
      return entries.filter((entry) => buttons.includes(archiveLink(projectId, entry.kind, entry.id))).map((entry) => ({
        id: page.id + ':' + entry.id, from: page.id, to: entry.id, label: '',
      }));
    });
    const customEdges = (diagram.customEdges ?? []).filter((edge) => entryIds.has(edge.from) && entryIds.has(edge.to));
    const pinned = diagram.pinned
      ? Object.fromEntries(Object.entries(diagram.pinned).filter(([key]) => entryIds.has(key)))
      : undefined;
    return { ...diagram, kind: 'publishedConnections', entries, edges, customEdges, pinned };
  }
}
workspaceRouter.get('/projects/:projectId/preview/:kind/:id', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user, 'owner');
  const kind = publicationKind.parse(req.params.kind);
  const id = slugId.parse(req.params.id);
  const snapshot = snapshotFor(values(row), kind, id, list<Publication>(row.published), row.projectId);
  if (!snapshot) throw new WorkspaceError(404, 'Publication source not found.');
  return ok(res, { id, kind, title: snapshot.title, snapshot, publishedAt: '' });
}));
workspaceRouter.post('/projects/:projectId/publications', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user, 'owner');
  const input = z.object({ revision: version, kind: publicationKind, id: slugId, publish: z.boolean() }).parse(req.body);
  const data = values(row);
  const current = list<Publication>(row.published);
  let published = current.filter((item) => item.kind !== input.kind || item.id !== input.id);
  if (input.publish) {
    const snapshot = snapshotFor(data, input.kind, input.id, current, row.projectId);
    if (!snapshot) throw new WorkspaceError(404, 'Publication source not found.');
    published.push({ kind: input.kind, id: input.id, title: snapshot.title, publishedAt: new Date().toISOString(), snapshot });
  } else {
    // Remove unpublished targets from already published connection diagrams.
    published = published.map((entry) => {
      if (entry.kind === 'page') {
        const page = entry.snapshot as { layout: Layout };
        return { ...entry, snapshot: { ...page, layout: mapLayoutLinks(page.layout, (value) => value === archiveLink(row.projectId, input.kind, input.id) ? '' : value) } };
      }
      const graph = entry.snapshot as { kind?: string; entries?: Array<{ id: string; kind: PublicationKind }>; edges?: Array<{ from: string; to: string }> };
      return graph.kind === 'publishedConnections' && graph.entries ? { ...entry, snapshot: {
        ...graph, entries: graph.entries.filter((item) => item.id !== input.id || item.kind !== input.kind),
        edges: (graph.edges ?? []).filter((edge) => edge.from !== input.id && edge.to !== input.id),
      } } : entry;
    });
  }
  if (Buffer.byteLength(JSON.stringify(published)) > maxBytes) throw new WorkspaceError(422, 'Unpublish older pages before publishing more.');
  const revision = await save(row, user, input.revision, data, input.publish ? 'Snapshot published' : 'Snapshot unpublished', { published: json(published) });
  void broadcastWorkspaceUpdated(row.projectId, revision, user.username, input.publish ? 'publication.publish' : 'publication.unpublish').catch(() => undefined);
  return ok(res, { revision });
}));
workspaceRouter.get('/projects/:projectId/history', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user);
  return ok(res, await prisma.projectWorkspaceRevision.findMany({
    where: { projectId: row.projectId }, select: { revision: true, actor: true, action: true, createdAt: true }, orderBy: { revision: 'desc' }, take: 50,
  }));
}));
workspaceRouter.get('/projects/:projectId/history/:revision', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user, 'editor');
  const revision = z.coerce.number().int().positive().parse(req.params.revision);
  const entry = await prisma.projectWorkspaceRevision.findUnique({ where: { projectId_revision: { projectId: row.projectId, revision } } });
  if (!entry) throw new WorkspaceError(404, 'Revision not found.');
  return ok(res, await visibleData(row, user, workspaceData.parse(entry.data)));
}));
workspaceRouter.get('/projects/:projectId/comments', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user);
  return ok(res, await prisma.projectWorkspaceComment.findMany({ where: { projectId: row.projectId }, take: 100, orderBy: { createdAt: 'desc' } }));
}));
workspaceRouter.post('/projects/:projectId/comments', route(async (req, res, user) => {
  const { row } = await requireWorkspace(req, user, 'editor');
  const { body } = workspaceComment.omit({ revision: true }).parse(req.body);
  const wanted = [...new Set([...body.matchAll(/@([\w.-]+)/g)].map((match) => match[1]))].filter((name) => name !== user.username).slice(0, 10);
  const users = wanted.length ? await prisma.user.findMany({ where: { username: { in: wanted }, accountStatus: 'active', role: { not: 'guest' } } }) : [];
  const recipients = (await Promise.all(users.map(async (person) => ({ person, allowed: await roleFor(row, person) })))).filter((entry) => entry.allowed).map(({ person }) => person.username);
  const entry = await verifiedInteraction({ entityType: 'project', entityId: row.projectId }, async (tx) => {
    const comment = await tx.projectWorkspaceComment.create({ data: { projectId: row.projectId, author: user.username, body } });
    if (recipients.length) await tx.notification.createMany({
      data: recipients.map((recipient) => ({
        kind: 'mention', title: 'Project workspace mention', sender: user.username, recipient,
        link: '/projects/' + row.projectId + '/workspace?view=team',
      })),
    });
    return comment;
  });
  if (recipients.length) emitToUsers(recipients, 'notifications.updated', {});
  void broadcastWorkspaceUpdated(row.projectId, row.revision, user.username, 'comment.create').catch(() => undefined);
  return ok(res, entry);
}));
