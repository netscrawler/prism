import { expect, it } from 'vitest';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import { fields } from './charts';
import { drilldown } from './drilldown';

const tickets: Table = {
  row_limit: 100000,
  completeness: 'complete' as const,
  name: 'Обращения',
  columns: [
    { name: 'Отдел', type: 'string' },
    { name: 'Сотрудник', type: 'string' },
    { name: 'Статус', type: 'string' },
    { name: 'Приоритет', type: 'string' },
    { name: 'Дата', type: 'date' },
    { name: 'Минуты', type: 'duration' },
  ],
  rows: [
    ['Поддержка', 'Ира', 'Просрочено', 'Высокий', '2026-03-02', 20],
    ['Поддержка', 'Ира', 'В срок', 'Обычный', '2026-03-01', 0],
    ['Поддержка', 'Иван', 'Просрочено', 'Высокий', '2026-03-02T00:00:00+05:00', '5'],
    ['Продажи', 'Ира', 'Просрочено', 'Обычный', null, 10],
  ],
};

it('объединяет даты по порядку, учитывает в итоге и обращения без даты', () => {
  expect(fields(tickets)).toMatchObject({ metrics: [5], times: [4] });
  const all = drilldown(tickets, [], -1, 4, 0);
  expect(all.total).toBe(4);
  expect(all.points.map(({ x, y }) => [x, y])).toEqual([
    ['2026-03-01', 1],
    ['2026-03-02', 2],
  ]);
  const sum = drilldown(tickets, [], 5, 4, 0);
  expect(sum.total).toBe(35);
  expect(sum.points.map((p) => p.y)).toEqual([0, 25]);
});

it('после отбора записи возвращает весь отдел для разбивки по приоритету', () => {
  const path = [
    { column: 0, value: 'Поддержка' },
    { column: 1, value: 'Ира' },
    { column: 2, value: 'Просрочено' },
  ];
  const ticket = drilldown(tickets, path, 5, 4, -1);
  expect(ticket).toMatchObject({
    rows: [tickets.rows[0]],
    total: 20,
    points: [{ y: 20 }],
    groups: [],
  });
  const department = drilldown(tickets, path.slice(0, 1), 5, 4, 3);
  expect(department.groups).toEqual([
    { value: 'Высокий', total: 25 },
    { value: 'Обычный', total: 0 },
  ]);
  expect(drilldown(tickets, [], -1, -1, 0).rows).toEqual(tickets.rows);
});

it('различает NULL, пустой текст, строку NULL и нулевую сумму', () => {
  const data = {
    ...tickets,
    columns: [tickets.columns[0]!, tickets.columns[5]!],
    rows: [
      [null, null],
      ['', ''],
      ['NULL', 0],
    ],
  };
  const { groups } = drilldown(data, [], 1, -1, 0);
  expect(groups).toEqual([
    { value: null, total: null },
    { value: '', total: null },
    { value: 'NULL', total: 0 },
  ]);
  groups.forEach(({ value }, i) =>
    expect(drilldown(data, [{ column: 0, value }], -1, -1, -1).rows).toEqual([data.rows[i]]),
  );
});

it('применяет одинаковое сравнение чисел для групп и пути, исключает переполнение', () => {
  const data = {
    ...tickets,
    columns: [{ name: 'Число', type: 'number' }],
    rows: [[1], ['1.00'], [1e308], [1e308], [2]],
  };
  expect(drilldown(data, [], 0, -1, 0)).toMatchObject({
    total: null,
    groups: [
      { value: 1, total: 2 },
      { value: 1e308, total: null },
      { value: 2, total: 2 },
    ],
  });
  expect(drilldown(data, [{ column: 0, value: 1 }], -1, -1, -1).total).toBe(2);
});
