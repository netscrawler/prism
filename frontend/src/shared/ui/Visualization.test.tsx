import { MantineProvider } from '@mantine/core';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import type { DashboardVisualization } from '../api';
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

it('сравнивает исходное число с порогами, сохраняя ноль и изменение KPI', () => {
  const render = (value: number | null) =>
    renderToStaticMarkup(
      <Visualization
        view={{ kind: 'kpi', label: 'Сумма', value, delta: -5, warning: 0, critical: 10 }}
      />,
    );
  expect(render(-1)).toContain('В норме');
  expect(render(0)).toContain('>0</strong>');
  expect(render(0)).toContain('Предупреждение</span>');
  expect(render(0)).toContain('Изменение −5');
  expect(render(10)).toContain('Критично</span>');
  expect(render(null)).toContain('Нет данных');
  expect(render(null)).not.toContain('Критично');
});

it.each(['gauge', 'bar_gauge'] as const)('ограничивает только заполнение %s', (kind) => {
  const html = renderToStaticMarkup(
    <Visualization view={{ kind, label: 'Сумма', value: 20, min: -10, max: 10, critical: 15 }} />,
  );
  expect(html).toContain('aria-valuenow="10"');
  expect(html).toContain('>20</strong>');
  expect(html).toContain('Критично</span>');
});

it('не соединяет одиночные точки через пропуск', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{ kind: 'sparkline', label: 'Сумма', value: 0, values: [5, null, 0, null] }}
    />,
  );
  expect(html).toMatch(/<path d="M[^"]+M[^"]+"/);
  expect(html).not.toContain('NaN');
});

it('не округляет большие целые до порога и сохраняет разницу KPI', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'kpi',
        label: 'Сумма',
        value: '9007199254740995',
        critical: 9007199254740996,
        delta: '9223372036854775808',
      }}
    />,
  );
  expect(html).toContain('В норме');
  expect(html).toContain('>9007199254740995</strong>');
  expect(html).toContain('Изменение +9223372036854775808');
});

it('различает соседние большие целые на мини-графике', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'sparkline',
        label: 'Сумма',
        value: '9007199254740996',
        values: ['9007199254740995', '9007199254740996'],
      }}
    />,
  );
  expect(html).toContain('M2 44h0L238 4');
});

it.each([
  [9007199254740994, 9007199254740996],
  [-1e308, 1e308],
])('отмечает середину шкалы от %s до %s', (min, max) => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'bar_gauge',
        label: 'Сумма',
        value: '9007199254740995',
        min,
        max,
      }}
    />,
  );
  expect(html).toContain('width:50%');
});

const points = [
  { x: '<Май>', position: 0, y: 0 },
  { x: 'Июнь', position: 1, y: null },
];

it.each(['bar', 'area', 'combo'] as const)(
  'показывает серии %s в порядке выбора и значения по X',
  (kind) => {
    const html = renderToStaticMarkup(
      <MantineProvider>
        <Visualization
          view={{
            kind,
            series: [
              { label: 'Факт', as: kind === 'combo' ? 'bar' : kind, points },
              {
                label: 'План',
                as: kind === 'combo' ? 'line' : kind,
                points: points.map((p) => ({ ...p, y: 5 })),
              },
            ],
          }}
        />
      </MantineProvider>,
    );
    expect(html).toMatch(/Серии графика.*Факт.*План.*<summary>/);
    expect(html).toMatch(/&lt;Май&gt;<\/td>.*>0<\/td>.*>5<\/td>.*Июнь<\/td>.*>—<\/td>.*>5<\/td>/);
    if (kind === 'combo') expect(html).toMatch(/Столбцы.*Факт.*Линия.*План/);
  },
);

it.each(['pie', 'doughnut'] as const)(
  'отображает в легенде %s только реальные доли и сохраняет исходные числа',
  (kind) => {
    const render = (values: typeof points) =>
      renderToStaticMarkup(
        <MantineProvider>
          <Visualization view={{ kind, label: 'Сумма', points: values }} />
        </MantineProvider>,
      );
    const empty = render(points);
    expect(empty).not.toContain('role="img"');
    expect(empty).toContain('Нет положительных значений');
    expect(empty).toContain('>0</td>');
    expect(empty).toContain('>—</td>');
    const html = render([
      ...points,
      { x: 'Июль', position: 2, y: 1 },
      { x: 'Август', position: 3, y: 3 },
    ]);
    expect(html).toMatch(/Серии графика.*Июль.*Август.*<summary>/);
    expect(html.split('<summary>')[0]).not.toContain('Май');
  },
);

it('показывает границы, частоты и правило включения максимума в таблице гистограммы', () => {
  const view = {
    kind: 'histogram' as const,
    columns: ['От', 'До', 'Частота'],
    samples: [
      [-2, 0, 1],
      [0, 2, 3],
    ],
  };
  const html = renderToStaticMarkup(
    <MantineProvider>
      <Visualization view={view} />
    </MantineProvider>,
  );
  expect(html).toMatch(/aria-label="Гистограмма.*<summary>Значения графика/);
  expect(html).toContain('Верхняя граница включена только в последний интервал');
  expect(html).toMatch(
    /От<\/th>.*До<\/th>.*Частота<\/th>.*>-2<\/td>.*>0<\/td>.*>1<\/td>.*>3<\/td>/,
  );
  expect(renderToStaticMarkup(<Visualization view={{ ...view, samples: [] }} />)).toContain(
    'Нет данных',
  );
});

it('предупреждает об округлении на графике и сохраняет точные размеры в таблице', () => {
  const html = renderToStaticMarkup(
    <MantineProvider>
      <Visualization
        view={{
          kind: 'bubble',
          columns: ['X', 'Y', 'Размер'],
          samples: [
            [1, 2, '9007199254740992'],
            [3, 4, '9007199254740993'],
          ],
        }}
      />
    </MantineProvider>,
  );
  expect(html).toContain('На графике числа округлены');
  expect(html).toContain('>9007199254740992</td>');
  expect(html).toContain('>9007199254740993</td>');
});

it.each(['treemap', 'sankey'] as const)(
  'оставляет нулевые веса %s в доступной таблице без графика',
  (kind) => {
    const view = { kind, columns: ['Из', 'В', 'Вес'], samples: [['<А>', 'Б', 0]] };
    const html = renderToStaticMarkup(
      <MantineProvider>
        <Visualization view={view} />
      </MantineProvider>,
    );
    expect(html).toContain('Нет положительных значений');
    expect(html).not.toContain('role="img"');
    expect(html).toMatch(/<summary>Значения графика.*&lt;А&gt;<\/td>.*Б<\/td>.*>0<\/td>/);
    expect(renderToStaticMarkup(<Visualization view={{ ...view, samples: [] }} />)).toContain(
      'Нет данных',
    );
  },
);

it('показывает заголовки сводной таблицы, нули, пропуски и итоги без округления', () => {
  const view = {
    kind: 'pivot',
    columns: ['Группа', 'Январь', 'Февраль', 'Итого'],
    rows: [
      ['A', '0', '—', '0'],
      ['Б', '—', '9007199254740993', '9007199254740993'],
      ['Итого', '0', '9007199254740993', '9007199254740993'],
    ],
  } satisfies DashboardVisualization;
  const html = renderToStaticMarkup(<Visualization view={view} />);
  expect(html).toMatch(/Группа<.*Январь<.*Февраль<.*Итого<\/th>/);
  expect(html).toMatch(/scope="row">A<.*>0<.*>—<.*>0<\/td>/);
  expect(html).toMatch(/scope="row">Итого<.*>9007199254740993<\/td><\/tr><\/tbody>/);
  expect(renderToStaticMarkup(<Visualization view={{ ...view, rows: [] }} />)).toContain(
    'Нет данных',
  );
});

it('выводит заданные пороги и статусы сервера только у выбранных ячеек', () => {
  const view = {
    kind: 'conditional_table',
    columns: ['Группа', 'Время'],
    column: 1,
    rows: [
      ['A', '−1'],
      ['Б', '0'],
      ['В', '10,0'],
      ['Г', '—'],
    ],
    statuses: ['normal', 'warning', 'critical', 'missing'],
    warning: 0,
    critical: 10,
    limit_note: 'Показаны первые четыре строки',
  } satisfies DashboardVisualization;
  const html = renderToStaticMarkup(<Visualization view={view} />);
  expect(html).toContain('Предупреждение от 0');
  expect(html).toContain('Критический порог от 10');
  expect(html).toContain('Показаны первые четыре строки');
  expect(html).toContain('>−1</td>');
  expect(html).toContain('>—</td>');
  expect(html).toMatch(/>Б<\/td><td[^>]*>.*Предупреждение<\/span>0<\/td>/);
  expect(html).toMatch(/>В<\/td><td[^>]*>.*Критично<\/span>10,0<\/td>/);
  const single = renderToStaticMarkup(
    <Visualization
      view={{ ...view, warning: undefined, statuses: ['normal', 'normal', 'critical', 'missing'] }}
    />,
  );
  expect(single).not.toContain('Предупреждение');
});
