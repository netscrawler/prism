import { expect, it, vi } from 'vitest';
import { changes } from '../../../entities/report-draft';
import { outputs } from './save';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
it('показывает точную разницу, включая отсутствие поля и null', () => {
  expect(
    changes('{"x-ui":9007199254740993,"a":null,"b":true}', '{"x-ui":9007199254740992,"b":true}'),
  ).toEqual([
    { key: 'x-ui', before: '9007199254740993', after: '9007199254740992' },
    { key: 'a', before: 'null', after: undefined },
  ]);
});

it('проверяет форматы каждого выхода по всем вкладкам', () => {
  const page = { orientation: 'portrait' };
  const rows = [{ blocks: [{ id: 'a', type: 'text', w: 12 }] }];
  const tabs = [
    { id: 'first', title: '1', rows: [] },
    { id: 'second', title: '2', rows },
  ];
  const nodes = [
    { page, rows },
    { page, tabs },
  ].map((layout, i) => ({
    id: String(i),
    component: 'snk.report',
    properties: { formats: [i ? 'text' : 'csv'], layout },
  }));
  const result = outputs(JSON.stringify({ nodes }), nodes, { text: ['text'] });
  expect(result.map((o) => o.blocked)).toEqual([true, false]);
});
