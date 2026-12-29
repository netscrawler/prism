import { expect, it, vi } from 'vitest';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
import { serializeLayout, editGraph, graphText, outputs } from './serialize';
it('перенос панели сохраняет точные числа общего и локального графов и переменных', () => {
  const raw =
    '{"name":"old","definition":{"schema_version":2,"nodes":[{"a":9007199254740993}],"panels":[{"id":"a","nodes":[{"x":0.1234567890123456789}]},{"id":"b"}],"variables":[{"value":9007199254740995}]}}';
  const doc = JSON.parse(raw);
  doc.definition.panels.reverse();
  doc.name = 'new';
  const saved = serializeLayout(doc, raw);
  expect(saved).toContain('9007199254740993');
  expect(saved).toContain('0.1234567890123456789');
  expect(saved).toContain('9007199254740995');
  expect(JSON.parse(saved)).toEqual(doc);
});

it('редактирует графы и переменные без потери точности после смены размещения', () => {
  const start =
    '{"name":"Данные","definition":{"schema_version":2,"panels":[{"id":"a"},{"id":"b"}]}}';
  const shared = '[{"id":"orders","properties":{"x":9007199254740993}}]';
  const local = '[{"id":"cost","properties":{"rate":0.1234567890123456789}}]';
  const first = editGraph(JSON.parse(start), start, '', shared);
  const next = editGraph(first.doc, first.raw, 'a', local);
  next.doc.definition.panels.reverse();
  next.doc.definition.variables = [{ id: 'a', scope: 'dashboard', column: 'city', type: 'text' }];
  const saved = serializeLayout(next.doc, next.raw);
  expect(graphText(saved, 'a')).toBe(local);
  expect(graphText(saved, '')).toBe(shared);
  const updated = editGraph(JSON.parse(saved), saved, 'a', '[{"id":"next"}]');
  expect(graphText(updated.raw, 'a')).toBe('[{"id":"next"}]');
  updated.doc.definition.variables = [];
  const removed = editGraph(updated.doc, updated.raw, 'a', '[]');
  expect(JSON.parse(removed.raw).definition.variables).toEqual([]);
  expect(graphText(removed.raw, 'a')).toBe('[]');
  expect(graphText(removed.raw, '')).toBe(shared);
  expect(() => editGraph(first.doc, first.raw, '', '[{"id":1,"id":2}]')).toThrow();
});

it('предлагает выходы одного узла и таблицы Lua', () => {
  expect(
    outputs([
      { id: 'a', output: 'orders' },
      { id: 'test', component: 'qa.assert' },
      { id: 'lua', component: 'xf.lua', properties: {} },
      {
        id: 'b',
        component: 'xf.lua',
        properties: { outputs: [{ name: 'cities' }, { name: 'stores' }] },
      },
    ]),
  ).toEqual([
    { node: 'a', table: 'orders' },
    { node: 'b', table: 'cities' },
    { node: 'b', table: 'stores' },
  ]);
});
