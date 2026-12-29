import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { DatasetOutputs } from './DatasetOutputs';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('показывает исчезнувший выход и не предлагает повторно занятую таблицу', () => {
  const text = JSON.stringify({
    outputs: [
      { node: 'a', table: 'orders', columns: [{ name: 'elapsed', type: 'duration' }] },
      { node: 'b', table: 'old' },
    ],
  });
  const nodes = [
    {
      id: 'a',
      title: 'a',
      kind: 'transform',
      component: 'xf.lua',
      inputs: [],
      tables: ['orders', 'regions'],
      x: 0,
      y: 0,
      collapsed: false,
    },
  ];
  const html = renderToStaticMarkup(
    <DatasetOutputs text={text} nodes={nodes} onCommit={vi.fn()} />,
  );
  expect(html).toContain('b · old (нет на схеме)');
  expect(html).toContain('disabled="">a · orders');
  expect(html).toContain('a · regions');
  expect(html).toContain('selected="">Длительность');
});
