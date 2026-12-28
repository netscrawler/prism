import { expect, it } from 'vitest';
import type { EditorComponent } from '../../../shared/api';
import { context, type ReportValues } from './components';
import type { GraphNode } from './graph';
import { branchSources, sourceSample, previewSchemas } from './sourceSample';

it.each([
  ['jira', 'project = test', true],
  ['grafana_alerts', 'active', true],
  ['prometheus', 'up', true],
  ['zabbix', '{"method":"host.get"}', true],
  ['zabbix', '{"method":"host.update"}', false],
  ['zabbix', '{', false],
  ['grafana_alerts', 'custom', false],
  ['jira', ' ', false],
  ['postgres', 'SELECT 1', false],
  ['http', 'https://example.org/', false],
  ['metabase', '42', false],
  ['appmetrica', 'https://example.org/', false],
] as const)('автоматическая выборка %s с запросом %s — %s', (kind, query, auto) => {
  const component = 'src.' + kind;
  const catalog = [
    { name: component, kind: 'source', connection: { kinds: [kind], default: 'test' } },
  ] as EditorComponent[];
  const node = { id: 'a', component, properties: { query, card_uuid: query } };
  expect(sourceSample(node, catalog, [])?.auto).toBe(false);
  expect(sourceSample(node, catalog, [{ id: 'one', kind, name: 'test' }])?.auto).toBe(auto);
});

it('@D09 №051 схема привязана к производителю и входным значениям, а не правке потребителя', () => {
  const a = { id: 'a', component: 'src.http', properties: { query: 'before' } };
  const b = { id: 'b', component: 'src.http' };
  const sql = {
    id: 'sql',
    component: 'xf.sql',
    inputs: ['a', 'b'],
    properties: { sql: 'select * from a' },
  };
  const lua = { id: 'lua', component: 'xf.lua', inputs: ['sql'] };
  const nodes: ReportValues['nodes'] = [a, b, sql, lua];
  const catalog = [
    { name: 'src.http', kind: 'source', connection: { kinds: ['http'], default: 'test' } },
  ] as EditorComponent[];
  const requested = new Map([
    ['a', { id: 'run1', expires: 40 }],
    ['b', { id: 'run2', expires: 60 }],
  ]);
  const schemas = previewSchemas();
  const branch = (node: string) => branchSources(nodes, node, catalog, []);
  const read = (node: string, input = 'today', now = 10) =>
    schemas.inputs(branch(node), input, requested, now).columns;
  const empty = { columns: [{ name: 'id', type: 'integer' as const }], rows: [], row_count: 0 };
  schemas.save(branch('sql'), 'today', requested, 100, [
    { ...empty, name: 'a', input_node_id: 'a' },
    { ...empty, name: 'b', input_node_id: 'b', columns: [{ name: 'id', type: 'string' }] },
    { ...empty, name: 'sql' },
  ]);
  const graph = nodes.map((n) => ({ ...n, tables: [n.id] })) as GraphNode[];
  const current = context({ nodes }, graph, graph[2]!, read('sql'));
  expect(current.fieldTypes.get('a')?.get('id')).toBe('integer');
  expect(current.fieldTypes.get('b')?.get('id')).toBe('string');
  const conflict = graph.map((n) => (n.id === 'b' ? { ...n, tables: ['a'] } : n));
  const ambiguous = context({ nodes }, conflict, graph[2]!, read('sql'));
  expect(ambiguous.tables).toEqual([]);
  expect(ambiguous.fields).toEqual([]);
  expect(read('sql').get('a')?.get('b')).toBeUndefined();
  expect(read('lua').get('sql')?.get('sql')).toEqual(empty.columns);
  expect(read('lua', 'yesterday').get('sql')?.get('sql')).toBeUndefined();
  expect(read('lua', 'today', 40).get('sql')?.get('sql')).toBeUndefined();
  expect(read('sql', 'today', 40).get('b')?.get('b')).toBeDefined();
  sql.properties.sql = 'select * from b';
  expect(read('sql').get('a')?.get('a')).toBeDefined();
  expect(read('lua').get('sql')?.get('sql')).toBeUndefined();
  sql.properties.sql = 'select * from a';
  const late = branch('a');
  nodes[0] = { ...a, properties: { query: 'changed' } };
  schemas.save(late, 'today', requested, 100, [{ ...empty, name: 'a' }]);
  expect(read('sql').get('a')?.get('a')).toBeUndefined();
  expect(read('lua').get('sql')?.get('sql')).toBeUndefined();
  schemas.clear();
  expect(read('sql').get('b')?.get('b')).toBeUndefined();
});

it('@D11.01.1 № 037 · предлагает динамический выход Lua до смены связи или истечения пробы', () => {
  const lua = { id: 'lua', component: 'xf.lua', inputs: ['a'] };
  const consumer = { id: 'c', component: 'xf.project', inputs: ['lua'] };
  const nodes = [lua, consumer];
  const schemas = previewSchemas();
  const branch = (node: string) => branchSources(nodes, node, [], []);
  const requested = new Map();
  schemas.save(branch('lua'), 'today', requested, 10, [
    {
      name: 'raw',
      input_node_id: 'a',
      columns: [{ name: 'hidden', type: 'string' }],
      rows: [],
      row_count: 0,
    },
    { name: 'dynamic', columns: [{ name: 'amount', type: 'number' }], rows: [], row_count: 0 },
  ]);
  function suggestions(now: number) {
    const graph = nodes.map((n) => ({
      ...n,
      tables: [],
      title: n.id,
      kind: 'transform',
      x: 0,
      y: 0,
      collapsed: false,
    })) as GraphNode[];
    return context(
      { nodes },
      graph,
      graph[1]!,
      schemas.inputs(branch('c'), 'today', requested, now).columns,
    );
  }
  expect(suggestions(1).tables).toEqual(['dynamic']);
  expect(suggestions(1).fieldsByTable.get('dynamic')).toEqual(['amount']);
  expect(suggestions(10).tables).toEqual([]);
  consumer.inputs = ['other'];
  expect(suggestions(1).tables).toEqual([]);
  consumer.inputs = ['lua'];
  lua.inputs = ['b'];
  expect(suggestions(1).tables).toEqual([]);
});
