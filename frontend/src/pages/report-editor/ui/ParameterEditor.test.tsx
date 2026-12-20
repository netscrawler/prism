import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import type { GraphNode } from '../model/graph';
import { parameters } from '../model/parameters';
import { ParameterEditor } from './ParameterEditor';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

function render(items: unknown[], nodes: GraphNode[] = [], source: unknown[] = []) {
  const text = JSON.stringify({ parameters: items, nodes: source });
  return renderToStaticMarkup(<ParameterEditor text={text} nodes={nodes} onCommit={vi.fn()} />);
}

it('добавляет, меняет, перемещает и удаляет объявления без округления и потери соседних полей', () => {
  const text = '{"x-ui":{"n":1e200000}}';
  const first = parameters(text).add();
  const next = parameters(first).set(0, ['type'], 'integer');
  const large = parameters(next).scalar(0, ['default'], 'integer', '9223372036854775807');
  const two = parameters(large).add();
  const moved = parameters(two).move(1, 0);
  expect(moved).toContain('"x-ui":{"n":1e200000}');
  expect(moved).toContain('9223372036854775807');
  expect(JSON.parse(moved).parameters.map((p: { type: string }) => p.type)).toEqual([
    'string',
    'integer',
  ]);
  expect(parameters(moved).remove(0)).toEqual(large);
  expect(parameters(two).remove(1)).toEqual(large);
  expect(
    JSON.parse(parameters(large).scalar(0, ['minimum'], 'integer', '-')).parameters[0].minimum,
  ).toBe('-');
});

it('различает шесть типов, пропуск, пустую строку, ноль и false', () => {
  for (const [type, value] of Object.entries({
    string: '',
    integer: 0,
    number: 0.1,
    boolean: false,
    date: '2026-01-01',
    datetime: '2026-01-01T10:00:00Z',
  })) {
    const p = { name: 'a', type };
    expect(render([p])).not.toContain('name="/parameters/0/default"');
    const html = render([{ ...p, default: value }]);
    expect(html).toContain('name="/parameters/0/default"');
    expect(html.includes('Шаблон RE2')).toBe(type === 'string');
    expect(html.includes('Минимум')).toBe(!['string', 'boolean'].includes(type));
    expect(html.includes('value="enum"')).toBe(['string', 'integer'].includes(type));
    expect(html).not.toContain('role="alert"');
  }
});

it('объясняет ошибки имён, ограничений и несовместимость источников', () => {
  const html = render([
    { name: 'Bad', type: 'integer', default: 1, minimum: 2 },
    { name: 'period_to', type: 'number', pattern: 'abc' },
    { name: 'x', type: 'string', enum: ['a'], default: 'b', options_from: {} },
    { name: 'x', type: 'date' },
  ]);
  for (const label of [
    '[a-z][a-z0-9_]{0,63}',
    'зарезервировано',
    'повторяется',
    'Минимум 2',
    'только для строк',
    'Выберите значение из списка',
    'несовместим',
  ])
    expect(html).toContain(label);
});

it('показывает фильтры строк и вкладок, игнорирует другие действия', () => {
  const rows = (id: string, action = 'filter') => [
    { blocks: [{ id, on_click: { action, param: 'x' } }] },
  ];
  const html = render(
    [{ name: 'x', type: 'string' }],
    [],
    [
      { id: 'a', component: 'snk.report', properties: { layout: { rows: rows('sales') } } },
      {
        id: 'b',
        component: 'snk.report',
        properties: {
          layout: {
            tabs: [{ id: 'tab', rows: [...rows('regions'), ...rows('other', 'open_report')] }],
          },
        },
      },
    ],
  );
  expect(html).toContain('sales');
  expect(html).toContain('regions');
  expect(html).not.toContain('other');
});

it('требует таблицу для нескольких выходов, предлагает известные поля и сохраняет исчезнувшую ссылку', () => {
  const html = (tables: string[], table?: string) =>
    render(
      [{ name: 'x', type: 'integer', options_from: { node: 'lua', field: 'n', table } }],
      [{ id: 'lua', component: 'xf.lua', tables } as GraphNode],
      [{ id: 'lua', properties: { outputs: [{ name: 'cities', columns: [{ name: 'city' }] }] } }],
    );
  expect(html(['cities'])).not.toContain('Выберите таблицу.');
  expect(html(['cities', 'sales'])).toContain('Выберите таблицу.');
  expect(html(['cities', 'sales'], 'cities')).toContain('value="city"');
  expect(html(['sales'], 'cities')).toContain('cities');
  expect(html([])).toContain('lua');
});

it('сохраняет точный enum при разрешении конфликта и удалении последнего варианта', () => {
  const text =
    '{"parameters":[{"name":"n","type":"integer","enum":[9223372036854775807,0],"options_from":{"node":"a","field":"x"}}]}';
  const keep = parameters(text).changeSource(0, 'enum', 0);
  expect(keep).not.toContain('options_from');
  expect(parameters(keep).set(0, ['enum', 1], undefined)).toContain('[9223372036854775807]');
  expect(JSON.parse(parameters(text).changeSource(0, 'node', 0)).parameters[0]).toEqual({
    name: 'n',
    type: 'integer',
    options_from: { node: 'a', field: 'x' },
  });
  expect(parameters(keep).changeSource(0, 'node', 0)).not.toContain('enum');
});

it('после смены типа на boolean список доступен только для удаления', () => {
  const text = '{"parameters":[{"name":"x","type":"string","enum":["yes"]}]}';
  const next = parameters(text).set(0, ['type'], 'boolean');
  const html = render(JSON.parse(next).parameters);
  expect(html).toMatch(/<input(?=[^>]*name="\/parameters\/0\/enum\/0")(?=[^>]*disabled)[^>]*>/);
  expect(html).toMatch(/<button[^>]*disabled[^>]*>Добавить вариант/);
  expect(html).toMatch(/<button type="button">Удалить вариант 1/);
  expect(JSON.parse(parameters(next).set(0, ['enum', 0], undefined)).parameters[0].enum).toEqual(
    [],
  );
});

it('сохраняет дробь в целочисленном списке строкой до исправления', () => {
  const text = '{"parameters":[{"name":"x","type":"integer","enum":[1]}]}';
  const next = parameters(text).scalar(0, ['enum', 0], 'integer', '1.5');
  expect(JSON.parse(next).parameters[0].enum).toEqual(['1.5']);
  expect(render(JSON.parse(next).parameters)).toContain('Введите целое число');
  expect(parameters(next).scalar(0, ['enum', 0], 'integer', '1')).toBe(text);
});
