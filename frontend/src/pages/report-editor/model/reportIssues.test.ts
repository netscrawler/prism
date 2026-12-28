import { expect, it, vi } from 'vitest';
import { reportIssues, unchangedIssues } from './reportIssues';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('@D06 № 125 правка столбца сохраняет ошибку дубля, исправление первого имени снимает её', () => {
  const snapshot = (name: string, column: string) =>
    JSON.stringify({
      nodes: [
        {
          id: 'lua',
          component: 'xf.lua',
          properties: { outputs: [{ name, columns: [{ name: column }] }, { name: 'summary' }] },
        },
      ],
    });
  const errors = [{ path: '/nodes/0/properties/outputs/1/name', code: 'duplicate_output_name' }];
  const original = snapshot('summary', 'id');
  expect(unchangedIssues(original, snapshot('summary', 'value'), errors)).toEqual(errors);
  expect(unchangedIssues(original, snapshot('details', 'id'), errors)).toEqual([]);
});

it('@G01 № 053 при замене блока и исправлении источника сохраняется только независимая ошибка', () => {
  const text = (type: string, options: object) =>
    JSON.stringify({
      nodes: [
        { id: 'out', properties: { layout: { rows: [{ blocks: [{ id: 'main', type }] }] } } },
      ],
      parameters: [{ name: 'a', options_from: { node: 'out' }, ...options }],
    });
  const title = { path: '/title', code: 'required' };
  const issues = [
    title,
    { path: '/dsl/nodes/0/properties/layout/rows/0/blocks/0/kind', code: 'required' },
    { path: '/parameters/0/options_from', code: 'parameter_options_conflict' },
  ];
  expect(unchangedIssues(text('chart', { enum: ['a'] }), text('table', {}), issues)).toEqual([
    title,
  ]);
});

it('@G01 подпись параметра не снимает ошибки ограничений', () => {
  const snapshot = (title: string, pattern: string) =>
    JSON.stringify({ parameters: [{ name: 'a', title, pattern, default: 'abc' }] });
  const errors = [
    { path: '/parameters/0/default', code: 'param_pattern' },
    { path: '/parameters/0/options_from', code: 'parameter_options_conflict' },
  ];
  const original = snapshot('A', '^x');
  expect(unchangedIssues(original, snapshot('Б', '^x'), errors)).toEqual(errors);
  expect(unchangedIssues(original, snapshot('Б', '^a'), errors)).toEqual([errors[1]]);
});

it('@D05 № 147 смена макета снимает ошибку формата только своего выхода', () => {
  const snapshot = (type: string) =>
    JSON.stringify({
      nodes: ['first', 'second'].map((id) => ({
        id,
        component: 'snk.report',
        properties: {
          formats: ['csv', 'text'],
          layout: { rows: [{ blocks: [{ type: id === 'first' ? 'table' : type }] }] },
        },
      })),
    });
  const errors = [0, 1].map((i) => ({
    path: `/nodes/${i}/properties/formats/1`,
    code: 'format_empty',
  }));
  expect(unchangedIssues(snapshot('table'), snapshot('text'), errors)).toEqual([errors[0]]);
});

it('@D11.03.2 № 037 исправление ключей снимает ошибку порядка выбора и только устранённые дубли', () => {
  const snapshot = (properties: object) =>
    JSON.stringify({ nodes: [{ id: 'unique', component: 'xf.distinct', properties }] });
  const order = [{ path: '/dsl/nodes/0/properties/order_by', code: 'invalid_schema' }];
  const original = snapshot({ order_by: ['id'] });
  expect(unchangedIssues(original, snapshot({ columns: ['id'], order_by: ['id'] }), order)).toEqual(
    [],
  );
  const duplicates = ['columns', 'order_by'].map((key) => ({
    path: '/nodes/0/properties/' + key + '/1',
    code: 'duplicate_reference',
  }));
  const repeated = ['id', 'id'];
  const both = snapshot({ columns: repeated, order_by: repeated });
  const fixed = ['amount', 'id'];
  expect(
    unchangedIssues(both, snapshot({ columns: fixed, order_by: repeated }), duplicates),
  ).toEqual([duplicates[1]]);
  expect(
    unchangedIssues(both, snapshot({ columns: repeated, order_by: fixed }), duplicates),
  ).toEqual([duplicates[0]]);
});

it('@D11.03.3 № 037 · пустой порядок сортировки не требует ключей удаления дублей', () => {
  const snapshot = (order_by: object[]) =>
    JSON.stringify({
      nodes: [{ id: 'sort', component: 'xf.sort', properties: { order_by } }],
    });
  const errors = [{ path: '/dsl/nodes/0/properties/order_by', code: 'invalid_schema' }];
  expect(reportIssues(snapshot([]), errors)[0]?.message).toBe(
    'Добавьте хотя бы один ключ сортировки.',
  );
  expect(unchangedIssues(snapshot([]), snapshot([{ column: 'amount' }]), errors)).toEqual([]);
});

it('@D11.04 № 037 · ошибка поля снимается при выборе подсчёта строк', () => {
  const snapshot = (func: string) =>
    JSON.stringify({
      nodes: [{ id: 'group', component: 'xf.groupby', properties: { aggregations: [{ func }] } }],
    });
  const errors = [
    'group_by/0',
    'aggregations/0/func',
    'aggregations/0/column',
    'aggregations/0/output',
  ].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(snapshot('sum'), errors).map((issue) => issue.label)).toEqual([
    'Узел group · Ключ 1',
    'Узел group · Функция 1',
    'Узел group · Поле 1',
    'Узел group · Имя результата 1',
  ]);
  expect(unchangedIssues(snapshot('sum'), snapshot('count'), errors)).toEqual([
    errors[0],
    errors[3],
  ]);
});
