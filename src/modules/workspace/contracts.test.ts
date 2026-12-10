import assert from 'node:assert/strict';
import { test } from 'node:test';
import { completion, emptyWorkspace, freezeLayout, layout, makeReport, validateWorkspace, type WorkData } from './contracts.js';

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
