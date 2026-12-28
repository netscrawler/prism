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

it('@D10 возвращает точные варианты и умолчание из истории только тому же параметру', () => {
  const text =
    '{"parameters":[{"name":"n","type":"integer","enum":[0,9223372036854775807],"default":9223372036854775807},{"name":"b","type":"string"}]}';
  const node = parameters(text).changeSource(0, 'node', 0);
  const updated = parameters(node).set(0, ['default'], 0);
  const moved = parameters(updated).move(0, 1);
  const restored = parameters(moved).changeSource(1, 'enum', 0, [text, node, updated]);
  expect(restored).toContain('[0,9223372036854775807]');
  expect(restored).toContain('"default":9223372036854775807');
  expect(restored).not.toContain('options_from');
  const renamed = parameters(moved).set(1, ['name'], 'amount');
  expect(parameters(renamed).changeSource(1, 'enum', 0, [text, node, updated, moved])).toContain(
    '[0,9223372036854775807]',
  );
  const replaced = parameters(renamed).set(1, ['default'], 456);
  expect(
    JSON.parse(parameters(replaced).changeSource(1, 'enum', 0, [text, node, updated, moved]))
      .parameters[1],
  ).toMatchObject({ enum: [0], default: 456 });
  const recreated = parameters(node).changeSource(0, 'enum', 0, [text, parameters(text).remove(0)]);
  expect(JSON.parse(recreated).parameters[0].enum).toEqual([0]);
});

it('@D10 сохраняет совместимые значения при смене типа', () => {
  const text =
    '{"parameters":[{"name":"n","type":"integer","default":0,"minimum":0,"maximum":8,"enum":[0,8]}]}';
  expect(JSON.parse(parameters(text).changeType(0, 'number')).parameters[0]).toEqual({
    name: 'n',
    type: 'number',
    default: 0,
    minimum: 0,
    maximum: 8,
  });
  expect(JSON.parse(parameters(text).changeType(0, 'boolean')).parameters[0]).toEqual({
    name: 'n',
    type: 'boolean',
  });
});

it('@D10 при повторном часе показывает оба смещения и сохраняет дробные секунды до правки', () => {
  const instant = '2026-10-25T01:15:30.123456789Z';
  const text = JSON.stringify({
    parameters: [{ name: 'time', type: 'datetime', default: instant }],
  });
  const html = renderToStaticMarkup(
    <ParameterEditor zone="Europe/Berlin" text={text} nodes={[]} onCommit={vi.fn()} />,
  );
  expect(html).toContain('value="2026-10-25T02:15"');
  expect(html).toContain('UTC+02:00');
  expect(html).toContain('value="+01:00" selected=""');
  expect(parameters(text).previewInputs()?.fields[0]?.default).toBe(instant);
});

it('@D10 № 114 сверяет тип только с выбранным выходом Lua', () => {
  const nodes = [{ id: 'lua', tables: ['names', 'ids'] } as GraphNode];
  const text = JSON.stringify({
    parameters: [
      { name: 'region', type: 'string', options_from: { node: 'lua', table: 'ids', field: 'id' } },
    ],
  });
  const html = renderToStaticMarkup(
    <ParameterEditor
      text={text}
      nodes={nodes}
      onCommit={vi.fn()}
      columns={(_, table) => [{ name: 'id', type: table === 'ids' ? 'integer' : 'string' }]}
    />,
  );
  expect(html).toContain('ids.id — тип поля «Целое число», нужен «Строка»');
});
