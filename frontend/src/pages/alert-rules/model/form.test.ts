import { expect, it } from 'vitest';
import type { AlertRule } from '../../../shared/api';
import { equal, issuesFor, mergeChanges, toInput, values } from './form';

const id = '00000000-0000-4000-8000-000000000001';
const recipient = '00000000-0000-4000-8000-000000000002';
const rule: AlertRule = {
  id,
  revision: 2,
  owner_missing: false,
  actions: { view: true, edit: true, use: true, manage: true },
  name: 'Сбой',
  enabled: true,
  recipient,
  events: ['failed', 'partial', 'interrupted', 'recovered'],
  scope: { kind: 'all', ids: [] },
  cooldown_minutes: 1440,
};

it('отправляет только настройки и убирает ids из all', () => {
  expect(values().cooldown_minutes).toBe('15');
  expect(toInput({ ...values(rule), enabled: false })).toEqual({
    name: rule.name,
    enabled: false,
    events: rule.events,
    recipient,
    scope: { kind: 'all' },
    cooldown_minutes: 1440,
  });
  expect(issuesFor(values(), true).map((i) => i.key)).toEqual(['name', 'events', 'recipient']);
});

it('принимает только целые минуты в границах паузы', () => {
  for (const minutes of ['1', '1440'])
    expect(issuesFor({ ...values(rule), cooldown_minutes: minutes }, true)).toEqual([]);
  for (const minutes of ['', '0', '1441', '5.2'])
    expect(issuesFor({ ...values(rule), cooldown_minutes: minutes }, true)).toMatchObject([
      { key: 'cooldown_minutes' },
    ]);
});

it('проверяет события по выбранному охвату и требует набор данных', () => {
  const input = values({
    ...rule,
    scope: { kind: 'datasets', ids: [id] },
    events: ['failed', 'recovered', 'stale', 'timeout', 'quota', 'schema_changed'],
  });
  expect(issuesFor(input, true)).toEqual([]);
  expect(issuesFor({ ...input, scope: { kind: 'datasets' } }, true)).toMatchObject([
    { key: 'scope', message: 'Выберите хотя бы один набор данных.' },
  ]);
  expect(issuesFor({ ...input, events: ['partial'] }, true)).toMatchObject([{ key: 'events' }]);
  expect(issuesFor({ ...input, scope: { kind: 'all' } }, true)).toMatchObject([{ key: 'events' }]);
});

it('проверяет имена и уникальность выбранных объектов и событий', () => {
  const input = values(rule);
  for (const name of [' сбой', 'а\nб', '🚀'.repeat(129)])
    expect(issuesFor({ ...input, name }, true)).toMatchObject([{ key: 'name' }]);
  for (const kind of ['groups', 'reports'] as const) {
    for (const ids of [[], [id, id], ['bad']])
      expect(issuesFor({ ...input, scope: { kind, ids } }, true)).toMatchObject([{ key: 'scope' }]);
    expect(issuesFor({ ...input, scope: { kind, ids: [id] } }, true)).toEqual([]);
  }
  expect(issuesFor({ ...input, events: ['failed', 'failed'] }, true)).toMatchObject([
    { key: 'events' },
  ]);
});

it('при переносе правки не заменяет свежие настройки равными по значению массивами', () => {
  const base = values(rule);
  const input = values(structuredClone(rule));
  expect(equal(base, input)).toBe(true);
  const current = values({ ...rule, events: ['recovered'], scope: { kind: 'groups', ids: [id] } });
  expect(mergeChanges(base, { ...input, name: 'Смена' }, current)).toEqual({
    ...current,
    name: 'Смена',
  });
  expect(
    mergeChanges(base, { ...input, scope: { kind: 'reports', ids: [recipient] } }, current).scope,
  ).toEqual({ kind: 'reports', ids: [recipient] });
});

it('перестановка галочек не затирает новые события и охват сервера', () => {
  const base = values({ ...rule, scope: { kind: 'groups', ids: [id, recipient] } });
  const input = values({
    ...rule,
    scope: { kind: 'groups', ids: [recipient, id] },
    events: [...rule.events].reverse(),
  });
  expect(equal(base, input)).toBe(true);
  const current = values({ ...rule, events: ['partial'] });
  expect(mergeChanges(base, { ...input, name: 'Смена' }, current)).toEqual({
    ...current,
    name: 'Смена',
  });
});

it('проверяет условие панели и сохраняет его при отключении', () => {
  const panel = {
    id: 'sales',
    column: 'total',
    operator: 'lt' as const,
    threshold: -0.5,
    duration_minutes: 0,
    cron_id: id,
  };
  const saved: AlertRule = {
    ...rule,
    scope: { kind: 'panel', ids: [id], panel },
    events: ['threshold', 'no_data', 'recovered'],
  };
  const input = values(saved);
  expect(issuesFor(input, true)).toEqual([]);
  expect(toInput({ ...input, enabled: false })).toMatchObject({
    scope: saved.scope,
    enabled: false,
  });
  expect(issuesFor({ ...input, events: ['failed'] }, true)).toMatchObject([{ key: 'events' }]);
  for (const patch of [
    { column: '' },
    { threshold: '' },
    { threshold: 'Infinity' },
    { duration_minutes: '-1' },
    { duration_minutes: '0.3' },
    { duration_minutes: '525601' },
    { cron_id: '' },
  ]) {
    const changed = {
      ...input,
      scope: { ...input.scope, panel: { ...input.scope.panel!, ...patch } },
    };
    expect(equal(input, changed)).toBe(false);
    expect(issuesFor(changed, true)).toMatchObject([{ key: 'scope' }]);
  }
});
