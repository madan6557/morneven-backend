import assert from 'node:assert/strict';
import { test } from 'node:test';
import { completion, emptyWorkspace, externalLink, freezeLayout, layout, makeReport, validateWorkspace, workspaceData, type WorkData } from './contracts.js';

const task = (id: string, extra: Partial<WorkData['tasks'][number]> = {}): WorkData['tasks'][number] => ({
  id, title: id, kind: 'task', parentId: null, priority: 'normal', status: 'todo',
  assignee: '', start: '', due: '', notes: '', blockers: '', completedOn: '', dependsOn: [], ...extra,
});

test('progress counts active leaf tasks only', () => {
  const tasks = [
    task('parent', { status: 'done' }), task('finished', { parentId: 'parent', status: 'done' }),
    task('open', { parentId: 'parent' }), task('cancelled', { parentId: 'parent', status: 'canceled' }),
  ];
  assert.equal(completion(tasks), 50);
  assert.equal(completion([]), 0);
});

test('rejects circular task dependencies and orphaned parents', () => {
  const data = emptyWorkspace();
  data.tasks = [task('a', { dependsOn: ['b'] }), task('b', { dependsOn: ['a'] })];
  assert.match(validateWorkspace(data) ?? '', /loop/);
  data.tasks = [task('c', { parentId: 'no-parent' })];
  assert.match(validateWorkspace(data) ?? '', /existing tasks/);
});

test('published layout keeps the selected percentage and rejects unsafe links', () => {
  const doc = layout.parse({
    schemaVersion: 1,
    sections: [{ id: 'main', columns: 3, blocks: [{ id: 'progress', type: 'progress', label: 'Work', source: 'project', value: 0 }] }],
  });
  const frozen = freezeLayout(doc, 70);
  assert.deepEqual(frozen.sections[0].blocks[0], { id: 'progress', wide: false, type: 'progress', label: 'Work', source: 'manual', value: 70 });
  assert.equal(layout.safeParse({ ...doc, sections: [{ id: 'main', columns: 1, blocks: [{ id: 'button', type: 'button', label: 'Open', url: 'javascript:alert(1)' }] }] }).success, false);
});

test('report snapshot captures dates, blockers, and the current completion rate', () => {
  const items = [
    task('complete', { status: 'done', completedOn: '2026-12-07' }),
    task('review', { status: 'blocked', due: '2026-12-12' }),
    task('earlier', { status: 'done', completedOn: '2026-11-30' }),
  ];
  const report = makeReport(items, { title: 'Week one', note: '', from: '2026-12-05', to: '2026-12-11', revision: 1 }, 'id');
  items[1].status = 'done';
  assert.deepEqual(report.done, ['complete']);
  assert.deepEqual(report.blocked, ['review']);
  assert.deepEqual(report.upcoming, [{ title: 'review', due: '2026-12-12' }]);
  assert.equal(report.percent, 67);
});

test('supports spatial board, page/report resources, external links, star metadata, and connections custom edges', () => {
  const link = externalLink.parse({
    id: 'drive-1',
    label: 'Animatic Folder',
    url: 'https://drive.google.com/drive/folders/abc123',
    provider: 'google-drive',
    kind: 'folder',
  });
  assert.equal(link.provider, 'google-drive');
  assert.equal(externalLink.safeParse({ id: 'bad', label: 'Bad', url: 'javascript:alert(1)' }).success, false);

  const parsed = workspaceData.parse({
    schemaVersion: 1,
    tasks: [],
    databases: [],
    pages: [{ id: 'p1', title: 'Brief', layout: { schemaVersion: 1, sections: [] } }],
    reports: [],
    diagrams: [
      {
        id: 'b1',
        title: 'Lore Spatial Board',
        kind: 'board',
        frames: [{ id: 'f1', title: 'Act I', x: -100, y: -60, width: 600, height: 420, color: '#22d3ee' }],
        nodes: [
          {
            id: 'n1',
            title: 'Brief Page',
            cardKind: 'entity',
            x: 20,
            y: 40,
            width: 260,
            height: 150,
            resource: { kind: 'page', projectId: 'proj-1', recordId: 'p1' },
            links: [link],
          },
          { id: 'n2', title: 'Mood Note', cardKind: 'note', x: 340, y: 40, width: 220, height: 140, body: 'Golden dusk' },
        ],
        edges: [{ id: 'e1', from: 'n1', to: 'n2', label: 'inspires', style: 'animated' }],
      },
      {
        id: 's1',
        title: 'Episode 1 Star Chart',
        kind: 'star',
        stages: [{ id: 'anim', name: 'Animation', color: '#22d3ee' }],
        sequences: [{
          id: 'sq01',
          name: 'SQ01 Opening',
          summary: 'Dawn skyline',
          shots: [{
            id: 'sh010',
            name: 'SH010',
            notes: 'Pan down',
            duration: '4.2s',
            frames: '101',
            version: 'v03',
            mediaUrl: 'https://drive.google.com/file/d/xyz/view',
            links: [link],
            statuses: { anim: 'in_progress' },
            resource: { kind: 'report', projectId: 'proj-1', recordId: 'r1' },
          }],
        }],
      },
      {
        id: 'c1',
        title: 'Obsidian Graph',
        kind: 'connections',
        pinned: { 'content:characters:aria': { x: 120, y: -80 } },
        customEdges: [{ id: 'ce1', from: 'content:characters:aria', to: 'page:proj-1:p1', label: 'documented in', style: 'dashed' }],
        hiddenGroups: ['Tasks'],
      },
    ],
  });
  assert.equal(validateWorkspace(parsed), undefined);

  const badBoard = structuredClone(parsed);
  if (badBoard.diagrams[0].kind === 'board') {
    badBoard.diagrams[0].edges.push({ id: 'e-self', from: 'n1', to: 'n1', label: '' });
  }
  assert.match(validateWorkspace(badBoard) ?? '', /existing cards/);
});
