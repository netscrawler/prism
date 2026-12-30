import { expect, it, vi } from 'vitest';
import type { EditorComponent } from '../../../shared/api';
import { graph } from './graph';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const catalog = ['src.http', 'xf.sql', 'xf.lua', 'snk.report'].map((name, i) => ({
  name,
  title: name,
  kind: ['source', 'transform', 'transform', 'sink'][i],
  inputs: { min: i ? 1 : 0, max: [0, -1, 1, -1][i] },
  outputs: { count: [1, 1, -1, 0][i] },
})) as EditorComponent[];
const a = { id: 'a', component: 'src.http' };
const sql = { id: 'sql', component: 'xf.sql', inputs: ['a'] };
const sink = { id: 'out', component: 'snk.report', inputs: ['sql'] };
const read = (nodes: unknown[], extra = {}) =>
  graph(JSON.stringify({ schema_version: 2, nodes, ...extra }), catalog);

it('проверяет только таблицы непосредственных входов', () => {
  const lua = {
    id: 'lua',
    component: 'xf.lua',
    inputs: ['a'],
    properties: { outputs: [{ name: 'a' }, { name: 'b' }] },
  };
  const model = read([a, lua, sql, sink]);
  expect(model.issues).toEqual([]);
  expect(model.nodes[1]?.tables).toEqual(['a', 'b']);
  expect(() => model.inputs('sql', ['a', 'lua'])).toThrow(/конфликт.*a.*lua/i);
  expect(() => model.inputs('lua', ['a', 'sql'])).toThrow(/1/);
  expect(() => model.inputs('a', ['sql'])).toThrow(/источник/i);
  expect(() => model.inputs('sql', ['out'])).toThrow(/выход/i);
  expect(() => model.inputs('sql', ['sql'])).toThrow(/сам/i);
  expect(() => model.inputs('sql', ['a', 'a'])).toThrow(/повтор/i);
  expect(() => model.inputs('sql', ['bad'])).toThrow(/bad/);
});

it('показывает ошибки загруженного графа и позволяет убирать входы по одному', () => {
  const b = { ...sql, id: 'b', inputs: ['sql'] };
  const model = read([a, sql, b]);
  expect(() => model.inputs('sql', ['a', 'b'])).toThrow(/цикл/i);
  const broken = read([a, { ...sql, inputs: ['a', 'b', 'missing'] }, b]);
  expect(broken.issues.join()).toMatch(/цикл/i);
  expect(broken.issues.join()).toContain('missing');
  expect(graph(broken.inputs('sql', ['a', 'b']), catalog).nodes[1]?.inputs).toEqual(['a', 'b']);
  expect(graph(model.inputs('sql', []), catalog).issues.join()).toMatch(/вход/i);
  expect(model.issues.join()).toContain('snk.report');
});

it('не предлагает неоднозначные таблицы Lua и блокирует соединение через порт', () => {
  const lua = {
    id: 'lua',
    component: 'xf.lua',
    inputs: ['a'],
    properties: { outputs: [{ name: 'summary' }, { name: 'summary' }] },
  };
  const model = read([a, lua, sql, sink]);
  expect(model.issues.join()).toContain('summary');
  expect(model.nodes[1]?.tables).toEqual([]);
  expect(() => model.inputs('sql', ['lua'])).toThrow(/summary/);
});

it('блокирует неоднозначную правку', () => {
  expect(() => read([a, a])).toThrow(/ID/);
  expect(() => read([{ ...sql, inputs: [1] }])).toThrow(/inputs/);
  expect(() => read([a], { 'x-ui': { graph: [] } })).toThrow(/graph/);
  expect(() => read([a, sql]).rename('a', 'sql')).toThrow('Узел sql уже существует');
  expect(() => read([a]).rename('a', 'A')).toThrow(/ID/);
});

it('переносит привязки и удаляет ссылки без перезаписи чужого JSON', () => {
  const raw =
    '{"schema_version":2,"nodes":[{"id":"a","component":"src.http","n":1e999},{"id":"sql","component":"xf.sql","inputs":["a"],"properties":{"sql":"select * from a"}}],"parameters":[{"name":"p","options_from":{"node":"a","table":"a","field":"f"}}],"x-ui":{"graph":{"a":{"x":1,"y":2,"extra":9007199254740993}}}}';
  const model = graph(raw, catalog);
  expect(model.affected('a').join()).toContain('sql');
  expect(model.affected('a').join()).toContain('options_from');
  const renamed = model.rename('a', '__proto__');
  expect(renamed).toContain('select * from a');
  expect(renamed).toContain('9007199254740993');
  expect(renamed).toContain('1e999');
  expect(JSON.parse(renamed).parameters[0].options_from).toMatchObject({
    node: '__proto__',
    table: 'a',
  });
  const next = graph(renamed, catalog);
  expect(next.nodes[0]).toMatchObject({ id: '__proto__', tables: ['a'], x: 1, y: 2 });
  expect(next.nodes[1]?.inputs).toEqual(['__proto__']);
  const removed = JSON.parse(next.remove('__proto__'));
  expect(removed.parameters).toEqual([{ name: 'p' }]);
  expect(removed.nodes).toMatchObject([{ id: 'sql', inputs: [] }]);
  expect(removed['x-ui'].graph).toEqual({});
  expect(model.duplicate('a').match(/1e999/g)).toHaveLength(2);
});

it('сохраняет порядок отдельно от размещения и не подключает копии', () => {
  const model = read([sink, sql, a]);
  expect(model.nodes[0]?.x).toBeGreaterThan(model.nodes[1]!.x);
  const reordered = graph(model.reorder('a', -1), catalog);
  expect(reordered.nodes.map((n) => n.id)).toEqual(['out', 'a', 'sql']);
  expect(reordered.nodes[1]?.x).toBe(model.nodes[2]?.x);
  const copy = graph(model.duplicate('a'), catalog);
  expect(new Set(copy.nodes.map((n) => n.id)).size).toBe(4);
  expect(copy.nodes[1]?.inputs).toEqual(['a']);
  const second = copy.nodes[3]!.id;
  expect(graph(copy.inputs('sql', [second, 'a']), catalog).nodes[1]?.inputs).toEqual([second, 'a']);
  expect(graph(read([]).add('xf.sql'), catalog).nodes[0]?.inputs).toEqual([]);
});

it('считает байты всего x-ui и сохраняет незнакомые поля позиции', () => {
  const source = (note: string) =>
    read([{ ...a, id: 'constructor' }], {
      'x-ui': { note, graph: { constructor: { x: 0, y: 0, other: 42 } } },
    });
  const place = (note: string) => source(note).place('constructor', 1, 2, true);
  const size = place('').split('"x-ui":')[1]!.length - 1;
  const note = 'я'.repeat(100) + 'z'.repeat(262144 - size - 200);
  const placed = place(note);
  expect(graph(placed, catalog).nodes[0]).toMatchObject({ x: 1, y: 2, collapsed: true });
  expect(placed).toContain('"other":42');
  expect(() => place(note + 'z')).toThrow(/256/);
});

it('не создаёт связи через совпадение ID с отсутствующим входом', () => {
  const model = read([a, { ...sql, inputs: ['src_http', 'a_copy'] }]);
  expect(() => model.rename('a', 'src_http')).toThrow(/ID/);
  expect(graph(model.add('src.http'), catalog).nodes.at(-1)?.id).not.toBe('src_http');
  expect(graph(model.duplicate('a'), catalog).nodes.at(-1)?.id).not.toBe('a_copy');
});

it('удаляет последний узел и все ссылки на него из форматированного документа', () => {
  const raw = JSON.stringify({ schema_version: 2, nodes: [sql, sink, a] }, null, 2);
  const result = graph(raw, catalog).remove('a');
  expect(graph(result, catalog).nodes[0]?.inputs).toEqual([]);
  expect(result).toContain('\n    {\n      "id": "out"');
});

it('показывает название узла или его ID, исключает неизвестный компонент', () => {
  const model = read([
    a,
    { ...a, id: 'b', properties: { title: 'Заказы' } },
    { ...a, id: 'c', properties: { title: 3 } },
  ]);
  expect(model.nodes.map((node) => node.title)).toEqual(['a', 'Заказы', 'c']);
  expect(() => read([{ ...a, component: 'custom' }])).toThrow(/custom.*JSON/);
});

it('удаляет последний узел из компактного JSON', () => {
  const next = read([sql, a]).remove('a');
  expect(JSON.parse(next).nodes).toEqual([{ ...sql, inputs: [] }]);
});

it('меняет только свойства выбранного узла, сохраняет макет и большие числа', () => {
  const layout = '{"size":1e200000}';
  const text =
    '{"schema_version":2,"nodes":[{"id":"out","component":"snk.report","properties":{"layout":' +
    layout +
    '}}],"x-ui":{"n":9007199254740993}}';
  const next = graph(text, catalog).configure('out', { title: 'Сводка', formats: ['pdf'] });
  expect(next).toContain(layout);
  expect(next).toContain('9007199254740993');
  expect(JSON.parse(next).nodes[0].properties.title).toBe('Сводка');
});

it('переключает HTTP одной правкой, в том числе в неполном узле', () => {
  const first = read([a]).configure('a', { connection: 'api', card_uuid: undefined });
  const next = graph(first, catalog).configure('a', {
    connection: undefined,
    card_uuid: 'https://example.org',
  });
  expect(JSON.parse(next).nodes).toEqual([
    { ...a, properties: { card_uuid: 'https://example.org' } },
  ]);
});

it('добавляет источник с выбранным подключением, не заменяя прежнюю ссылку', () => {
  const prior = { ...a, connection: 'old' };
  const next = read([prior]).add('src.http', 'api');
  expect(JSON.parse(next).nodes).toEqual([
    prior,
    { id: 'src_http', component: 'src.http', connection: 'api', properties: {} },
  ]);
});

it.each(['xf.topn', 'xf.skip'])(
  '@D11.03.3 № 037 · %s получает количество строк из каталога',
  (name) => {
    const component = {
      ...catalog[1]!,
      name,
      properties_schema: { properties: { count: { default: 100 } } },
    };
    const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(name);
    expect(JSON.parse(draft).nodes[0].properties).toEqual({ count: 100 });
  },
);

it.each(['xf.uuid', 'xf.dt.now'])(
  '@D11.08.1 @D11.16.9 № 037 · начальное имя поля %s берётся из каталога только при создании',
  (name) => {
    const component = {
      ...catalog[1]!,
      name,
      properties_schema: { properties: { column: { default: 'event_id' } } },
    };
    const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(component.name);
    const { id, properties } = JSON.parse(draft).nodes[0];
    expect(properties).toEqual({ column: 'event_id' });
    const cleared = graph(draft, [component]).configure(id, { column: '' });
    expect(JSON.parse(cleared).nodes[0].properties.column).toBe('');
  },
);

it('@D11.08.2 № 037 · режим и имя суррогатного ключа берутся из каталога', () => {
  const component = {
    ...catalog[1]!,
    name: 'xf.surrogatekey',
    properties_schema: { properties: { column: { default: 'sk' }, mode: { default: 'sequence' } } },
  };
  const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(component.name);
  expect(JSON.parse(draft).nodes[0].properties).toEqual({ column: 'sk', mode: 'sequence' });
});

it('@D11.09.1 № 037 · размер и зерно выборки берутся из каталога', () => {
  const component = {
    ...catalog[1]!,
    name: 'xf.sample',
    properties_schema: { properties: { count: { default: 10 }, seed: { default: 42 } } },
  };
  const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(component.name);
  expect(JSON.parse(draft).nodes[0].properties).toEqual({ count: 10, seed: 42 });
});

it('@D11.09.2 № 037 · начальный отбор по убыванию с количеством из каталога', () => {
  const component = {
    ...catalog[1]!,
    name: 'xf.rank.filter',
    properties_schema: { properties: { count: { default: 3 } } },
  };
  const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(component.name);
  expect(JSON.parse(draft).nodes[0].properties).toEqual({
    count: 3,
    order_by: [{ column: '', direction: 'desc' }],
  });
});

it('@D11.09.3 № 037 · явная пустая константа и первый ключ порядка', () => {
  for (const name of ['xf.fill_forward', 'xf.fill_backward', 'xf.fill_constant']) {
    const draft = graph('{"schema_version":2,"nodes":[]}', [{ ...catalog[1]!, name }]).add(name);
    expect(JSON.parse(draft).nodes[0].properties).toEqual(
      name === 'xf.fill_constant' ? { value: '' } : { order_by: [{ column: '' }] },
    );
  }
});

it.each(['xf.aggwin', 'xf.cumulative'])(
  '@D11.10.2 № 037 · %s берёт функцию из каталога',
  (name) => {
    const component = {
      ...catalog[1]!,
      name,
      properties_schema: { properties: { func: { default: 'avg' } } },
    };
    const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(name);
    expect(JSON.parse(draft).nodes[0].properties).toEqual(
      name === 'xf.cumulative' ? { func: 'avg', order_by: [{ column: '' }] } : { func: 'avg' },
    );
  },
);

it('@D11.10.3 № 037 · уровень квантиля для нового узла задаёт каталог', () => {
  const name = 'xf.approx.quantile';
  const component = {
    ...catalog[1]!,
    name,
    properties_schema: { properties: { quantile: { default: 0.95 } } },
  };
  const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(name);
  expect(JSON.parse(draft).nodes[0].properties).toEqual({ quantile: 0.95 });
});

it.each([
  ['xf.rownum', {}],
  ['xf.rank', {}],
  ['xf.denserank', {}],
  ['xf.first', {}],
  ['xf.last', {}],
  ['xf.ntile', { buckets: 5 }],
  ['xf.lead', { offset: 2 }],
  ['xf.lag', { offset: 0 }],
] as const)('@D11.12.1 № 037 · %s начинает с ключа и значений каталога', (name, defaults) => {
  const properties = Object.fromEntries(
    Object.entries(defaults).map(([key, value]) => [key, { default: value }]),
  );
  const component = { ...catalog[1]!, name, properties_schema: { properties } };
  const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(name);
  expect(JSON.parse(draft).nodes[0].properties).toEqual({
    order_by: [{ column: '' }],
    ...defaults,
  });
});

it('@D11.15.4 № 037 · дополнение строки получает обязательную длину из каталога', () => {
  const name = 'xf.text.padding';
  const component = {
    ...catalog[1]!,
    name,
    properties_schema: { properties: { length: { default: 10 } } },
  };
  const draft = graph('{"schema_version":2,"nodes":[]}', [component]).add(name);
  expect(JSON.parse(draft).nodes[0].properties).toEqual({ length: 10 });
});

it('переносит и удаляет все выходы узла набора без потери колонок и чужих полей', () => {
  const lua = {
    id: 'lua',
    component: 'xf.lua',
    inputs: ['a'],
    properties: { outputs: [{ name: 'one' }, { name: 'two' }] },
  };
  const outputs = [
    { node: 'lua', table: 'one', columns: [{ name: 'v', type: 'integer' }] },
    { node: 'a', table: 'a' },
    { node: 'lua', table: 'two' },
  ];
  const text = JSON.stringify({
    schema_version: 2,
    nodes: [a, lua],
    outputs,
    'x-ui': { n: 0 },
  }).replace('"n":0', '"n":9007199254740993');
  const model = graph(text, catalog);
  expect(model.affected('lua').join()).toContain('one');
  const renamed = model.rename('lua', 'result');
  expect(JSON.parse(renamed).outputs).toEqual(
    outputs.map((o) => (o.node === 'lua' ? { ...o, node: 'result' } : o)),
  );
  const removed = graph(renamed, catalog).remove('result');
  expect(JSON.parse(removed).outputs).toEqual([outputs[1]]);
  expect(removed).toContain('9007199254740993');
});

it('меняет одну привязку без округления констант и двойной записи', () => {
  const sources = [...catalog, { ...catalog[0]!, name: 'src.dataset' }];
  const start = graph(
    '{"schema_version":2,"nodes":[{"id":"a","component":"src.dataset","properties":{"constants":{"n":9223372036854775807},"references":{"q":"p"}}}]}',
    sources,
  );
  const next = start.bind('a', 'q', 'constants', '9007199254740993');
  expect(next).toContain('9223372036854775807');
  expect(next).toContain('9007199254740993');
  expect(next).not.toContain('references');
  const model = graph(next, sources);
  expect(model.constant('a', 'q')).toBe('9007199254740993');
  expect(model.bind('a', 'q')).not.toContain('"q"');
});
