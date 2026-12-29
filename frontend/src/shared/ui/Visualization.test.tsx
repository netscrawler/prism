import { MantineProvider } from '@mantine/core';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import { Visualization } from './Visualization';

it('выводит текст ячеек и ограничение таблицы без разметки из данных', () => {
  const html = renderToStaticMarkup(
    <Visualization
      data={{ columns: [{ name: 'Количество', type: 'integer' }], rows: [[0]] }}
      view={{ kind: 'table', columns: ['<b>'], rows: [['0']], limit_note: 'Показана одна строка' }}
    />,
  );
  expect(html).toContain('&lt;b&gt;');
  expect(html).toContain('>0</td>');
  expect(html).toContain('Показана одна строка');
});

it('сохраняет пропуски и нули в доступных значениях линии', () => {
  const html = renderToStaticMarkup(
    <MantineProvider>
      <Visualization
        view={{
          kind: 'line',
          label: 'Заявки',
          points: [
            { x: '<script>', position: 0, y: 0 },
            { x: 'Вт', position: 1, y: null },
          ],
        }}
      />
    </MantineProvider>,
  );
  expect(html).toContain('Значения графика');
  expect(html).toContain('&lt;script&gt;');
  expect(html).toContain('>0</td>');
  expect(html).toContain('>—</td>');
});

it('сообщает об отсутствии данных', () => {
  expect(
    renderToStaticMarkup(<Visualization view={{ kind: 'line', label: 'Заявки', points: [] }} />),
  ).toContain('Нет данных');
});
