import { MantineProvider } from '@mantine/core';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import type { DashboardVisualization } from '../api';
import { hatch, marker } from './chartMarks';
import { Visualization } from './Visualization';

it('в системном контрасте все 20 серий различаются штрихом или маркером', () => {
  for (const mark of [hatch, marker]) {
    const symbols = Array.from({ length: 20 }, (_, i) => JSON.stringify(mark(i)));
    expect(new Set(symbols).size).toBe(20);
  }
});

it('доступны только настроенные ячейки с однозначными заголовками', () => {
  const render = (columns: string[]) =>
    renderToStaticMarkup(
      <Visualization
        view={{ kind: 'pivot', columns, rows: [['Москва', '3']] }}
        actions={[{ kind: 'details', column: 'Город' }]}
        onAction={() => {}}
      />,
    );
  expect(render(['Город', 'Итого'])).toMatch(/<button[^>]*>Москва<\/button>.*>3<\/td>/);
  expect(render(['Город', 'Город'])).not.toContain('<button');
});

it('в таблице графика доступны значения настроенной серии, включая ноль', () => {
  const html = renderToStaticMarkup(
    <MantineProvider>
      <Visualization
        view={{
          kind: 'bar',
          series: [
            { label: 'План', as: 'bar', points: [{ x: 'Вт', position: 0, y: 1 }] },
            { label: 'Факт', as: 'bar', points: [{ x: 'Вт', position: 0, y: 0 }] },
          ],
        }}
        actions={[{ kind: 'details', series: 'Факт' }]}
        onAction={() => {}}
      />
    </MantineProvider>,
  );
  expect(html).toMatch(/>Вт<\/td>.*>1<\/td>.*<button[^>]*>0<\/button>/);
});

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

const hour = 3600000;
const morning = Date.parse('2026-03-01T10:00:00+03:00');
const task = { label: 'Сбор', start: morning, end: morning + 4 * hour };
const nested = { label: 'Проверка', start: morning + hour, end: morning + 2 * hour };

it.each(['timeline', 'gantt'] as const)(
  'показывает вложенные интервалы на общей шкале %s',
  (kind) => {
    const view = { kind, time_zone: 'Europe/Moscow', intervals: [task, nested] };
    const html = renderToStaticMarkup(<Visualization view={view} />);
    expect(html).toMatch(/Сбор.*width:100%.*Проверка.*margin-left:25%;width:25%/);
    expect(html).toMatch(/Europe\/Moscow.*10:00.*14:00.*11:00.*12:00/);
    if (kind === 'gantt') expect(html).toMatch(/4 ч.*1 ч/);
    expect(renderToStaticMarkup(<Visualization view={{ ...view, intervals: [] }} />)).toContain(
      'Нет данных',
    );
  },
);

it('группирует историю объекта без потери одновременных состояний и миллисекунд', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'state_history',
        time_zone: 'UTC',
        intervals: [
          { ...task, state: 'Работает' },
          { ...nested, state: 'Готов' },
          { ...task, start: morning + hour + 1, state: '<Сбой>' },
        ],
      }}
    />,
  );
  expect(html).toMatch(/Проверка.*Готов.*Сбор.*Работает.*Сбор.*&lt;Сбой&gt;.*08:00:00,001/);
});

it('размещает событие во всех занятых днях в зоне панели, включая переход недели', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'calendar',
        time_zone: 'Europe/Moscow',
        intervals: [
          { ...task, end: morning + 38 * hour, days: ['2026-03-01', '2026-03-02'] },
          {
            ...nested,
            start: nested.start + 24 * hour,
            end: nested.end + 24 * hour,
            days: ['2026-03-02'],
          },
        ],
      }}
    />,
  );
  expect(html).toMatch(/2026-03-01.*Сбор.*<\/tr><tr>.*2026-03-02.*Сбор.*Проверка/);
  expect(html.match(/Сбор/g)).toHaveLength(2);
  expect(html.match(/Проверка/g)).toHaveLength(1);
  expect(html).toContain('03.03.2026, 00:00');
});

it('различает границы повторного часа при переводе часов назад', () => {
  const start = Date.parse('2026-10-25T00:45:00Z');
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'gantt',
        time_zone: 'Europe/Berlin',
        intervals: [{ label: 'Тест', start, end: start + hour / 2 }],
      }}
    />,
  );
  expect(html).toMatch(/02:45 GMT\+2.*02:15 GMT\+1.*30 мин/);
});

it('связывает номер метки на карте с подписью и координатами', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'map',
        columns: ['lon', 'lat', 'place'],
        samples: [
          [37, 55, '<Москва>'],
          [-180, -90, 'Край'],
        ],
      }}
    />,
  );
  expect(html).toContain('cx="217" cy="35"');
  expect(html).toContain('cx="0" cy="180"');
  expect(html).toContain('&lt;Москва&gt;');
  expect(html).toContain('>Край</td>');
  expect(html).toContain('Natural Earth');
});

it('различает значения совпадающих точек и сохраняет точные подписи шкалы', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'geo_points',
        columns: ['lon', 'lat', 'orders'],
        samples: [
          [0, 0, '9007199254740992'],
          [0, 0, '9007199254740993'],
        ],
      }}
    />,
  );
  expect(html.match(/cx="180" cy="90"/g)).toHaveLength(2);
  expect(html).toContain('>9007199254740992</td>');
  expect(html).toContain('>9007199254740993</td>');
  expect(html).toContain('var(--sky) 100%');
  expect(html).toContain('var(--sky) 0%');
});

it('отличает регион с нулевой суммой от фона при постоянном значении', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{ kind: 'geo_regions', columns: ['country', 'total'], samples: [['DE', 0]] }}
    />,
  );
  expect(html).toMatch(/data-code="DE" fill="color-mix\(in srgb, var\(--sky\) 50%/);
  expect(html).toContain('data-code="FR" fill="var(--bg3)"');
  expect(html).not.toContain('NaN');
  expect(
    renderToStaticMarkup(
      <Visualization view={{ kind: 'geo_regions', columns: [], samples: [] }} />,
    ),
  ).toContain('Нет данных');
});

it('различает близкие десятичные суммы регионов и показывает точные границы', () => {
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'geo_regions',
        columns: ['country', 'total'],
        samples: [
          ['DE', 1],
          ['FR', '1.0000000000000001'],
        ],
      }}
    />,
  );
  expect(html).toMatch(/data-code="DE" fill="color-mix\(in srgb, var\(--sky\) 100%/);
  expect(html).toMatch(/data-code="FR" fill="color-mix\(in srgb, var\(--sky\) 0%/);
  expect(html).toContain('1,0000000000000001');
});

it('сохраняет сообщение лога целиком и выводит разметку текстом', () => {
  const message = 'x'.repeat(4096) + '\n<img>';
  const html = renderToStaticMarkup(
    <Visualization
      view={{
        kind: 'logs',
        columns: ['ts', 'level', 'msg'],
        rows: [['12:40', 'WARN', message]],
        limit_note: 'Показана одна запись',
      }}
    />,
  );
  expect(html).toContain('12:40');
  expect(html).toContain('WARN');
  expect(html).toContain('x'.repeat(4096) + '\n&lt;img&gt;');
  expect(html).toContain('Показана одна запись');
});

it('показывает исходный текст ошибки и отформатированный JSON без повторного разбора', () => {
  const json = '{\n  "items": [0, false, null, 9007199254740993]\n}';
  const html = renderToStaticMarkup(
    <Visualization view={{ kind: 'json', columns: ['payload'], rows: [['{<b>'], [json]] }} />,
  );
  expect(html).toContain('{&lt;b&gt;');
  expect(html).toContain(json.replaceAll('"', '&quot;'));
});

it.each([
  [
    'events',
    [
      ['14:00', 'Запуск'],
      ['14:00', 'Остановка'],
    ],
  ],
  [
    'service_status',
    [
      ['Почта', 'Задержка'],
      ['Каталог', 'Работает'],
    ],
  ],
] as const)('сохраняет пары и порядок записей %s', (kind, pairs) => {
  const rows = pairs.map((pair) => [...pair]);
  const html = renderToStaticMarkup(
    <Visualization view={{ kind, columns: ['x', 'value'], rows }} />,
  );
  const records = html.match(/<li\b.*?<\/li>/g);
  expect(records).toHaveLength(2);
  pairs.forEach(([label, value], i) => {
    expect(records?.[i]).toContain(label);
    expect(records?.[i]).toContain(value);
  });
});
