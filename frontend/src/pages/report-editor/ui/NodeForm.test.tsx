import { expect, it, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import type { EditorComponent, EditorDictionaries } from '../../../shared/api';
import { context, incompatible } from '../model/components';
import { graph } from '../model/graph';
import { NodeForm } from './NodeForm';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const sql = {
  name: 'xf.sql',
  kind: 'transform',
  properties_schema: { type: 'object', properties: { sql: { type: 'string' } } },
  inputs: { min: 1, max: -1 },
  outputs: { count: 1 },
  connection: { kinds: [] },
} as unknown as EditorComponent;
const lua = {
  ...sql,
  name: 'xf.lua',
  outputs: { count: -1, declaration: 'properties.outputs' },
} as EditorComponent;
const report = {
  schema_version: 2,
  parameters: [{ name: 'region' }],
  nodes: [
    {
      id: 'a',
      component: 'xf.lua',
      properties: { outputs: [{ name: 'orders', columns: [{ name: 'amount' }] }] },
    },
    {
      id: 'b',
      component: 'xf.sql',
      inputs: ['a'],
      properties: { sql: 'select amount from orders' },
    },
    { id: 'c', component: 'xf.sql', inputs: ['b'] },
  ],
};
const { nodes } = graph(JSON.stringify(report), [lua, sql]);

it('предлагает только непосредственные таблицы, известные поля и параметры', () => {
  expect(context(report, nodes, nodes[1]!).hints).toEqual([
    '_params',
    'orders',
    '_params.region',
    '_params.period_from',
    '_params.period_to',
    'orders.amount',
  ]);
  expect(context({ ...report, uses_period: false }, nodes, nodes[2]!).hints).toEqual([
    '_params',
    'b',
    '_params.region',
  ]);
  expect(context(report, nodes, { ...nodes[1]!, component: 'xf.lua' }).hints).toContain(
    'inputs.orders.records[1].amount',
  );
  const html = renderToStaticMarkup(
    <NodeForm
      node={nodes[1]!}
      nodes={nodes}
      report={report}
      component={sql}
      dictionaries={{} as EditorDictionaries}
      readOnly
      onChange={vi.fn()}
    />,
  );
  expect(html).toContain('orders.amount');
  expect(html).toContain('select amount from orders');
  expect(html).toContain('readOnly');
});

it('при расхождении каталога со схемой не редактирует неизвестный ключ', () => {
  const schema = {
    $schema: 'https://json-schema.org/draft/2020-12/schema',
    properties: {
      schema_version: { const: 2 },
      nodes: {
        items: {
          oneOf: [
            {
              type: 'object',
              properties: {
                component: { const: 'xf.sql' },
                id: { type: 'string' },
                properties: { type: 'object', properties: { future: { type: 'string' } } },
              },
            },
          ],
        },
      },
    },
  };
  expect(
    incompatible(
      { nodes: [{ id: 'q', component: 'xf.sql', properties: { future: 'x' } }] },
      schema,
      [sql],
    ),
  ).toBe('Узел q · Неизвестное поле или тип значения.');
});

it('защищает ссылки options_from с неизвестным полем и некорректные параметры', () => {
  const schema = {
    $schema: 'https://json-schema.org/draft/2020-12/schema',
    properties: {
      schema_version: { const: 2 },
      nodes: { items: { oneOf: [] } },
      parameters: {
        type: 'array',
        items: {
          type: 'object',
          properties: {
            name: { type: 'string' },
            options_from: { type: 'object', properties: { node: { type: 'string' } } },
          },
        },
      },
    },
  };
  for (const parameter of [null, { name: {} }, { options_from: { node: 'a', future: 'x' } }]) {
    expect(
      incompatible({ parameters: [parameter] } as unknown as typeof report, schema, []),
    ).toContain('Параметр № 1');
  }
});
