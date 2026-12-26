import { expect, it, vi } from 'vitest';
import { outputs } from './save';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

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
