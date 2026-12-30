import { expect, it, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import type { EditorComponent, EditorDictionaries } from '../../../shared/api';
import { context, incompatible, numericArgument, unsupported } from '../model/components';
import { graph } from '../model/graph';
import { NodeForm } from './NodeForm';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const sql = {
  name: 'xf.sql',
  kind: 'transform',
  properties_schema: { type: 'object', properties: { sql: { type: 'string' } } },
  inputs: { min: 1, max: -1 },
  outputs: { count: 1 },
  connection: { kinds: [] },
} as unknown as EditorComponent;
const lua = {
  ...sql,
  name: 'xf.lua',
  outputs: { count: -1, declaration: 'properties.outputs' },
} as EditorComponent;
const report = {
  schema_version: 2,
  parameters: [{ name: 'region' }],
  nodes: [
    {
      id: 'a',
      component: 'xf.lua',
      properties: { outputs: [{ name: 'orders', columns: [{ name: 'amount' }] }] },
    },
    {
      id: 'b',
      component: 'xf.sql',
      inputs: ['a'],
      properties: { sql: 'select amount from orders' },
    },
    { id: 'c', component: 'xf.sql', inputs: ['b'] },
  ],
};
const { nodes } = graph(JSON.stringify(report), [lua, sql]);

it('предлагает только непосредственные таблицы, известные поля и параметры', () => {
  expect(context(report, nodes, nodes[1]!).hints).toEqual([
    '_params',
    'orders',
    '_params.region',
    '_params.period_from',
    '_params.period_to',
    'orders.amount',
  ]);
  expect(context({ ...report, uses_period: false }, nodes, nodes[2]!).hints).toEqual([
    '_params',
    'b',
    '_params.region',
  ]);
  expect(context(report, nodes, { ...nodes[1]!, component: 'xf.lua' }).hints).toContain(
    'inputs.orders.records[1].amount',
  );
  const html = renderToStaticMarkup(
    <NodeForm
      node={nodes[1]!}
      nodes={nodes}
      report={report}
      component={sql}
      dictionaries={{} as EditorDictionaries}
      readOnly
      onChange={vi.fn()}
    />,
  );
  expect(html).toContain('orders.amount');
  expect(html).toContain('select amount from orders');
  expect(html).toContain('readOnly');
});

it('при расхождении каталога со схемой не редактирует неизвестный ключ', () => {
  const schema = {
    $schema: 'https://json-schema.org/draft/2020-12/schema',
    properties: {
      schema_version: { const: 2 },
      nodes: {
        items: {
          oneOf: [
            {
              type: 'object',
              properties: {
                component: { const: 'xf.sql' },
                id: { type: 'string' },
                properties: { type: 'object', properties: { future: { type: 'string' } } },
              },
            },
          ],
        },
      },
    },
  };
  expect(
    incompatible(
      { nodes: [{ id: 'q', component: 'xf.sql', properties: { future: 'x' } }] },
      schema,
      [sql],
    ),
  ).toBe('Узел q · Неизвестное поле или тип значения.');
});

it('защищает ссылки options_from с неизвестным полем и некорректные параметры', () => {
  const schema = {
    $schema: 'https://json-schema.org/draft/2020-12/schema',
    properties: {
      schema_version: { const: 2 },
      nodes: { items: { oneOf: [] } },
      parameters: {
        type: 'array',
        items: {
          type: 'object',
          properties: {
            name: { type: 'string' },
            options_from: { type: 'object', properties: { node: { type: 'string' } } },
          },
        },
      },
    },
  };
  for (const parameter of [null, { name: {} }, { options_from: { node: 'a', future: 'x' } }]) {
    expect(
      incompatible({ parameters: [parameter] } as unknown as typeof report, schema, []),
    ).toContain('Параметр № 1');
  }
});

it.each(['xf.project', 'xf.dropcol', 'xf.reorder', 'xf.rename', 'xf.cast'])(
  '@D11.01.1 @D11.01.2 @D11.02.1 № 037 · %s сохраняет порядок имён и предлагает поля только выбранной таблицы прямого входа',
  (name) => {
    const cast = name === 'xf.cast';
    const rename = name === 'xf.rename';
    const component = {
      ...sql,
      name,
      properties_schema: {
        type: 'object',
        properties: {
          table: { type: 'string' },
          ...(cast
            ? { casts: { type: 'array', items: { type: 'object' } }, on_error: { type: 'string' } }
            : rename
              ? { mapping: { type: 'array', items: { type: 'object' } } }
              : { fields: { type: 'array', items: { type: 'string' } } }),
        },
      },
    } as EditorComponent;
    const catalog = [lua, sql, component];
    function form(table: string, input: string) {
      const draft = {
        schema_version: 2,
        nodes: [
          {
            id: 'a',
            component: 'xf.lua',
            properties: {
              outputs: [
                { name: 'orders', columns: [{ name: 'amount' }] },
                { name: 'archive', columns: [{ name: 'year' }] },
              ],
            },
          },
          { id: 'b', component: 'xf.sql', inputs: ['a'] },
          {
            id: 'c',
            component: name,
            inputs: [input],
            output: 'result',
            properties: cast
              ? {
                  table,
                  casts: [
                    { column: 'paid', target_type: 'date' },
                    { column: 'id', target_type: 'int64' },
                  ],
                }
              : rename
                ? { table, mapping: [{ from: 'paid', to: 'id' }] }
                : { table, fields: ['paid', 'id'] },
          },
        ],
      };
      const { nodes } = graph(JSON.stringify(draft), catalog);
      return renderToStaticMarkup(
        <NodeForm
          node={nodes[2]!}
          nodes={nodes}
          report={draft}
          component={component}
          dictionaries={{} as EditorDictionaries}
          readOnly={false}
          onChange={vi.fn()}
        />,
      );
    }
    const orders = form('orders', 'a');
    expect(orders).toContain('Входная таблица');
    expect(orders).toContain('<option value="amount"');
    expect(orders).not.toContain('value="year"');
    const archive = form('archive', 'a');
    expect(archive).toContain('<option value="year"');
    expect(archive).not.toContain('value="amount"');
    const manual = form('archive', 'b');
    expect(manual).not.toContain('value="year"');
    expect(manual).toContain('<option value="b"');
    expect(manual).toMatch(/value="archive".*value="paid".*value="id"/);
    expect(manual).toContain('value="result"');
    if (cast) {
      expect(manual).toContain('name="/properties/casts/0/format"');
      expect(manual).not.toContain('name="/properties/casts/0/rounding"');
      expect(manual).toContain('name="/properties/casts/1/rounding"');
      expect(manual).not.toContain('name="/properties/casts/1/format"');
      expect(manual).toContain('value="half_away" selected=""');
      expect(manual).toContain('value="null" selected=""');
      expect(manual).toContain('Добавить правило');
    }
    if (rename) {
      expect(manual).toContain('name="/properties/mapping/0/from"');
      expect(manual).toContain('name="/properties/mapping/0/to"');
      expect(manual).toContain('type="file"');
      expect(manual).toContain('Добавить пару');
      expect(manual).toContain('Удалить пару 1');
      expect(manual).not.toContain('Добавить поле');
    }
  },
);

function renderColumn(name: string, properties: Record<string, unknown>) {
  const component = { ...sql, name, properties_schema: { type: 'object', properties: {} } };
  const draft = {
    schema_version: 2,
    nodes: [report.nodes[0]!, { id: 'calc', component: name, inputs: ['a'], properties }],
  };
  const { nodes } = graph(JSON.stringify(draft), [lua, component]);
  return renderToStaticMarkup(
    <NodeForm
      node={nodes[1]!}
      nodes={nodes}
      report={draft}
      component={component}
      dictionaries={{} as EditorDictionaries}
      readOnly={false}
      onChange={vi.fn()}
    />,
  );
}

it('@D11.02.3 № 037 · два поля используют подсказки выбранной таблицы', () => {
  const values = { left: 'amount', right: 'limit', column: 'over' };
  const form = renderColumn('xf.compare', { ...values, table: 'orders' });
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('value="eq" selected=""');
  for (const op of ['neq', 'lt', 'le', 'gt', 'ge']) expect(form).toContain('value="' + op + '"');
  const manual = renderColumn('xf.compare', { ...values, table: 'other', op: 'unknown' });
  expect(manual).toContain('unknown · недоступно');
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toMatch(/value="amount".*value="limit".*value="over"/);
});

it.each(['xf.addcol', 'xf.coalesce'])(
  '@D11.02.2 № 037 · %s восстанавливает операнды и подсказки',
  (name) => {
    const price = { column: 'amount' };
    const fee = { type: 'decimal', value: '1.23445' };
    const properties = {
      table: 'orders',
      column: 'total',
      target_type: 'decimal',
      ...(name === 'xf.addcol'
        ? {
            expression: {
              op: 'mul',
              left: { op: 'add', left: price, right: fee },
              right: { column: 'qty' },
            },
          }
        : { values: [price, fee] }),
    };
    const html = renderColumn(name, properties);
    expect(html).toContain('<option value="amount"');
    expect(html).toContain('>1.23445</textarea>');
    expect(html).toContain('value="half_away" selected=""');
    expect(html).toContain('value="null" selected=""');
    const path = name === 'xf.addcol' ? 'expression/left/right' : 'values/1';
    expect(html).toContain('name="/properties/' + path + '/value"');
    expect(html).toContain('name="/properties/' + path + '/type"');
  },
);

it('@D11.03.1 № 037 · фильтр сохраняет ввод и связывает условия с путями ошибок', () => {
  const conditions = [
    { column: 'price', op: 'between', values: ['1', '2'] },
    { column: 'id', op: 'is_null' },
    { column: 'status', op: 'in', values: ['a,b', '', 'c'] },
  ];
  const form = renderColumn('xf.filter', { table: 'orders', conditions });
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('value="pass" selected=""');
  expect(form).toContain('value="all" selected=""');
  expect(form).toContain('name="/properties/conditions/0/values/1"');
  expect(form).not.toContain('name="/properties/conditions/1/values/');
  expect(form).toContain('name="/properties/conditions/2/values/2"');
  const manual = renderColumn('xf.filter', {
    table: 'other',
    conditions,
    mode: 'reject',
    match: 'any',
  });
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toContain('value="reject" selected=""');
  expect(manual).toContain('value="any" selected=""');
  expect(manual).toMatch(/value="price".*value="id".*value="status".*>a,b<\/textarea>/);
});

it('@D11.03.1 № 037 · отклоняет несовместимые типы до открытия формы фильтра', () => {
  const schema = {
    type: 'array',
    items: {
      type: 'object',
      properties: { op: { type: 'string' }, values: { type: 'array', items: { type: 'string' } } },
    },
  };
  const path = '/properties/conditions';
  expect(unsupported({}, schema, path)).toBe(path);
  expect(unsupported([null], schema, path)).toBe(path + '/0');
  for (const values of [null, 'text']) {
    expect(unsupported([{ op: 'in', values }], schema, path)).toBe(path + '/0/values');
  }
});

it('@D11.03.2 № 037 · ключи и порядок выбора независимы и используют подсказки входа', () => {
  const values = { columns: ['client'], order_by: ['amount', 'client'] };
  const form = renderColumn('xf.distinct', { table: 'orders', ...values });
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('data-field="/properties/columns"');
  expect(form).toContain('data-field="/properties/order_by"');
  expect(form).toMatch(/name="\/properties\/columns\/0".*value="client"/);
  expect(form).toMatch(/name="\/properties\/order_by\/0".*value="amount".*value="client"/);
  expect(form).not.toContain('Укажите каждое поле один раз.');
  const manual = renderColumn('xf.distinct', { table: 'other', ...values });
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toContain('value="client"');
  const error = renderColumn('xf.distinct', { table: 'orders', order_by: ['id'] });
  expect(error).toContain('Для порядка выбора добавьте ключевое поле.');
});

it('@D11.03.3 № 037 · порядок ключей, настройки NULL и пути ошибок сортировки', () => {
  const order_by = [{ column: 'amount' }, { column: 'client', direction: 'desc', nulls: 'first' }];
  const form = renderColumn('xf.sort', { table: 'orders', order_by });
  expect(form).not.toContain('Количество строк');
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('data-field="/properties/order_by"');
  expect(form).toMatch(/name="\/properties\/order_by\/0\/column".*value="amount".*value="client"/);
  expect(form).toContain('name="/properties/order_by/1/direction"');
  expect(form).toContain('name="/properties/order_by/1/nulls"');
  expect(form).toMatch(
    /value="asc" selected="".*value="last" selected="".*value="desc" selected="".*value="first" selected=""/,
  );
  expect(renderColumn('xf.sort', {})).toContain('Добавьте хотя бы один ключ');
});

it.each(['xf.topn', 'xf.skip'])(
  '@D11.03.3 № 037 · %s допускает ноль и отбор по порядку входа',
  (name) => {
    const form = renderColumn(name, { table: 'other', count: 0 });
    expect(form).not.toContain('<option value="amount"');
    expect(form).toMatch(/name="\/properties\/count".*value="0"/);
    expect(form).toContain('зависит от порядка строк источника');
    expect(unsupported(1.5, { type: 'integer' }, name + '/properties/count')).toBeUndefined();
  },
);

it('@D11.04 № 037 · счётчик всех строк не запрашивает поле', () => {
  const form = renderColumn('xf.count', { table: 'orders' });
  expect(form).toContain('row_count');
  expect(form).toContain('name="/properties/table"');
  expect(form).not.toContain('Добавить');
});

it('@D11.04 № 037 · ключи и показатели сохраняют порядок и различают строки и значения', () => {
  const aggregations = [
    { func: 'count', output: 'rows' },
    { func: 'count', column: 'amount', output: 'filled' },
    { func: 'sum', column: 'price', output: 'total' },
  ];
  const form = renderColumn('xf.groupby', {
    table: 'orders',
    group_by: ['region', 'client'],
    aggregations,
  });
  expect(form).toContain('<option value="amount"');
  expect(form).toMatch(/name="\/properties\/group_by\/0".*value="region".*value="client"/);
  expect(form).toMatch(
    /value="count" selected="".*value="rows".*value="count_values" selected="".*value="filled".*value="sum" selected="".*value="total"/,
  );
  expect(form).not.toContain('name="/properties/aggregations/0/column"');
  expect(form).toContain('name="/properties/aggregations/1/column"');
  expect(form).toContain('Приближённое');
  const manual = renderColumn('xf.groupby', { table: 'other', aggregations });
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toContain('Без ключей');
  expect(manual).toContain('value="price"');
});

it('@D11.04 № 037 · внутренний вариант формы не является функцией DSL', () => {
  const form = renderColumn('xf.groupby', {
    table: 'orders',
    aggregations: [{ func: 'count_values', column: 'amount', output: 'filled' }],
  });
  expect(form).toContain('count_values · недоступно');
});

it.each(['xf.join', 'xf.lookup', 'xf.semi', 'xf.anti'])(
  '@D11.05 № 037 · %s восстанавливает стороны и предлагает поля каждой таблицы отдельно',
  (name) => {
    const component = { ...sql, name, inputs: { ...sql.inputs, min: 2, max: 2 } };
    const properties = {
      left_table: 'orders',
      right_table: 'rates',
      keys: [{ left: 'amount', right: 'price' }],
      ...(name === 'xf.join' && { join_type: 'full' }),
    };
    const draft = {
      schema_version: 2,
      nodes: [
        report.nodes[0]!,
        { id: 'b', component: 'xf.lua' },
        { id: 'calc', component: name, inputs: ['b', 'a'], properties },
      ],
    };
    const { nodes } = graph(JSON.stringify(draft), [lua, component]);
    const html = renderToStaticMarkup(
      <NodeForm
        node={nodes[2]!}
        nodes={nodes}
        report={draft}
        columns={new Map([['b', new Map([['rates', [{ name: 'price', type: 'number' }]]])]])}
        component={component}
        dictionaries={{} as EditorDictionaries}
        readOnly={false}
        onChange={vi.fn()}
      />,
    );
    expect(html).toMatch(/name="\/properties\/left_table".*value="orders"/);
    expect(html).toMatch(/name="\/properties\/right_table".*value="rates"/);
    expect(html).not.toContain('name="/properties/table"');
    expect(html).toContain('<option value="rates"');
    for (const [side, field] of [
      ['left', 'amount'],
      ['right', 'price'],
    ]) {
      const input = html.match(
        new RegExp('<input[^>]*name="/properties/keys/0/' + side + '"[^>]*>'),
      )?.[0];
      expect(input).toContain('value="' + field + '"');
      const list = input?.match(/list="([^"]+)"/)?.[1];
      expect(html).toContain(
        '<datalist id="' + list + '"><option value="' + field + '"></option></datalist>',
      );
    }
    expect(html).toContain('Удалить пару 1');
    expect(html).toContain('data-field="/properties/keys"');
    if (name === 'xf.join') expect(html).toContain('value="full" selected=""');
    else expect(html).not.toContain('name="/properties/join_type"');
  },
);

it('@D11.05 № 037 · без схемы сохраняет ручной ввод и показывает неизвестный вид', () => {
  const html = renderColumn('xf.join', {
    left_table: 'a',
    right_table: 'b',
    join_type: 'cross',
    keys: [{ left: 'id', right: 'key' }],
  });
  expect(html).toContain('cross · недоступно');
  expect(html).toMatch(/value="id".*value="key"/);
  expect(html).not.toContain('<option value="amount"');
});

it.each(['xf.union', 'xf.unionall', 'xf.intersect', 'xf.except'])(
  '@D11.06 № 037 · %s сохраняет порядок, предлагает входы и допускает ручной ввод',
  (name) => {
    const html = renderColumn(name, {
      tables: ['manual', 'orders', 'other'],
      match_by: 'position',
    });
    expect(html).toMatch(/name="\/properties\/tables\/0".*value="manual"/);
    expect(html).toContain('<option value="orders"');
    expect(html).toContain('value="position" selected=""');
    expect(html).toContain('aria-label="Таблица 3"');
    expect(html).toContain('data-field="/properties/tables"');
    const bad = renderColumn(name, { tables: ['x', 'x'], match_by: 'other' });
    expect(bad).toContain('Укажите каждую таблицу один раз.');
    expect(bad).toContain('other · недоступно');
  },
);

it('@D11.07 · подсказки ключей и полей зависят от таблицы, имена результата уникальны', () => {
  const html = renderColumn('xf.map', {
    main_table: 'orders',
    lookups: [
      { table: 'manual', keys: [{ left: 'amount', right: 'id' }] },
      { table: 'cities', join_type: 'inner' },
      { table: 'tags', join_type: 'cross' },
    ],
    fields: [
      { table: 'manual', field: 'id', name: 'ID' },
      { table: 'orders', field: 'amount', name: 'id' },
    ],
  });
  const hints = (path: string) => {
    const input = html.match(new RegExp('<input[^>]*name="/properties/' + path + '"[^>]*>'))?.[0];
    const id = input?.match(/list="([^"]+)"/)?.[1];
    return html.match(new RegExp('<datalist id="' + id + '">(.*?)</datalist>'))?.[1];
  };
  expect(html).toMatch(
    /<button[^>]*aria-label="Удалить справочник 3"[^>]*data-field="\/properties\/lookups"/,
  );
  expect(html).toContain('Переместить справочник 3 вверх');
  expect(html).toContain('Переместить пару 1.1 вниз');
  expect(hints('lookups/0/keys/0/left')).toContain('value="amount"');
  expect(hints('lookups/0/keys/0/right')).toBe('');
  expect(hints('fields/0/field')).toBe('');
  expect(hints('fields/1/field')).toContain('value="amount"');
  expect(html).toContain('value="left" selected=""');
  expect(html).toContain('value="inner" selected=""');
  expect(html).toContain('cross · недоступно');
  expect(html).toContain('Задайте разные имена полей результата.');
});

it.each([
  ['xf.uuid', 'при каждой пробе и запуске'],
  ['xf.dt.now', 'одно время расчёта в UTC'],
])(
  '@D11.08.1 @D11.16.9 № 037 · %s поясняет расчёт и показывает ошибку пустого имени',
  (name, hint) => {
    const form = renderColumn(name, { table: 'orders', column: 'event_id' });
    expect(form).toContain(hint);
    expect(form).toMatch(/name="\/properties\/column".*value="event_id"/);
    expect(form).not.toContain('role="alert"');
    for (const column of ['', '  ']) {
      const invalid = renderColumn(name, { table: 'orders', column });
      expect(invalid).toContain('aria-invalid="true"');
      expect(invalid).toContain('Укажите имя нового поля.');
    }
  },
);

it('@D11.08.2 № 037 · ключ объясняет режим и проверяет поля', () => {
  const values = { table: 'orders', column: 'sk', fields: ['amount', 'id'] };
  const form = renderColumn('xf.surrogatekey', values);
  expect(form).toContain('value="hash" selected=""');
  expect(form).toContain('одинаковый хеш');
  expect(form).toContain('<option value="amount"');
  expect(form).not.toContain('role="alert"');
  const sequence = renderColumn('xf.surrogatekey', { ...values, mode: 'sequence' });
  expect(sequence).toContain('value="sequence" selected=""');
  expect(sequence).toContain('входной порядок');
  for (const fields of [[], ['  ']]) {
    const invalid = renderColumn('xf.surrogatekey', { ...values, column: '', fields });
    expect(invalid).toContain('Укажите имя нового поля.');
    expect(invalid).toContain('Укажите поля ключа.');
  }
});

it('@D11.09.1 № 037 · выборка допускает нули и не предлагает сортировку', () => {
  expect(unsupported(1.5, { type: 'integer' }, 'xf.sample/properties/seed')).toBeUndefined();
  const form = renderColumn('xf.sample', { table: 'orders', count: 0, seed: 0 });
  expect(form).toMatch(/name="\/properties\/count"[^>]*value="0"/);
  expect(form).toMatch(/name="\/properties\/seed"[^>]*value="0"/);
  expect(form).toContain('порядок строк');
  expect(form).not.toContain('Ключи сортировки');
});

it('@D11.09.2 № 037 · отбор по группе, пропущенное направление и пустые ключи', () => {
  const form = renderColumn('xf.rank.filter', {
    table: 'orders',
    count: 1,
    group_by: ['client'],
    order_by: [{ column: 'amount' }],
  });
  expect(form).toContain('name="/properties/group_by/0"');
  expect(form).toMatch(/min="1".*name="\/properties\/count"/);
  expect(form).toMatch(/value="asc" selected="".*value="last" selected=""/);
  expect(form).toContain('Добавить ключ сортировки');
  expect(renderColumn('xf.rank.filter', {})).toContain('Добавьте хотя бы один ключ сортировки.');
});

it('@D11.09.3 № 037 · заполнение в группе и константа', () => {
  const values = { table: 'orders', column: 'amount' };
  for (const [component, direction] of [
    ['xf.fill_forward', 'предыдущее'],
    ['xf.fill_backward', 'следующее'],
  ] as const) {
    const form = renderColumn(component, {
      ...values,
      group_by: ['id'],
      order_by: [{ column: 'id' }],
    });
    expect(form).toContain(direction);
    expect(form).toContain('name="/properties/group_by/0"');
    expect(form).toMatch(/value="asc" selected="".*value="last" selected=""/);
    expect(form).toContain('Добавить ключ сортировки');
    expect(form).not.toContain('Количество строк');
    expect(form).not.toContain('Константа');
  }
  const form = renderColumn('xf.fill_constant', { ...values, value: ' 0 ' });
  expect(form).toContain('> 0 </textarea>');
  expect(form).not.toContain('Ключи');
  expect(renderColumn('xf.fill_constant', values)).toContain('Использовать пустую строку');
  expect(renderColumn('xf.fill_constant', { ...values, value: '' })).not.toContain(
    'Использовать пустую строку',
  );
});

it.each(['xf.rollup', 'xf.cube'])(
  '@D11.10.1 № 037 · %s поясняет подытоги и ограничивает ключи',
  (name) => {
    const form = renderColumn(name, {
      table: 'orders',
      group_by: ['region', 'city', 'year', 'month', 'day', 'client'],
      aggregations: [{ func: 'sum', column: 'amount', output: 'total' }],
    });
    expect(form).toContain(name === 'xf.rollup' ? 'по иерархии' : 'по всем сочетаниям');
    expect(form).toContain('Имя grouping_id занято');
    expect(form).toContain('включая NULL');
    expect(form).toContain('100 000');
    expect(form).toContain('<option value="amount"');
    expect(form).toContain('value="total"');
    expect(form).toMatch(/<button disabled="" id="add-\/properties\/group_by"/);
    expect(renderColumn(name, {})).toContain('Добавьте хотя бы один ключ группировки.');
  },
);

it.each(['xf.aggwin', 'xf.cumulative'])(
  '@D11.10.2 № 037 · %s сохраняет поле и для count',
  (name) => {
    const form = renderColumn(name, {
      table: 'orders',
      func: 'count',
      column: 'amount',
      output_column: 'n',
    });
    expect(form).toContain('value="count" selected=""');
    expect(form).toContain('<option value="amount"');
    expect(form).toMatch(/name="\/properties\/column"[^>]*value="amount"/);
    expect(form).toMatch(/name="\/properties\/output_column"[^>]*value="n"/);
    expect(form).toContain('100 000');
    expect(form).not.toContain('Количество строк');
    expect(form.includes('Добавьте хотя бы один ключ сортировки.')).toBe(name === 'xf.cumulative');
  },
);

it('@D11.10.3 № 037 · форма поясняет приближение, группировку и границы', () => {
  const form = renderColumn('xf.approx.quantile', {
    table: 'orders',
    column: 'amount',
    quantile: 0,
    output_column: 'estimate',
  });
  expect(form).toContain('Результат приближённый');
  expect(form).toContain('0,5 — медиана');
  expect(form).toContain('0,95');
  expect(form).toContain('10 000 групп');
  expect(form).toContain('100 000 строк');
  expect(form).toContain('<option value="amount"');
  expect(form).toMatch(/name="\/properties\/quantile"[^>]*value="0"/);
  expect(form).not.toContain('Ключи сортировки');
});

it('@D11.11 № 037 · все пары строк без ключей с подсказкой о размере', () => {
  const html = renderColumn('xf.join.cross', { left_table: 'orders', right_table: 'days' });
  expect(html).toContain('<option value="orders"');
  expect(html).toMatch(/name="\/properties\/left_table".*value="orders"/);
  expect(html).toMatch(/name="\/properties\/right_table".*value="days"/);
  expect(html).toContain('100 000 строк');
  expect(html).not.toContain('Пары ключей');
  expect(html).not.toContain('name="/properties/join_type"');
});

it.each([
  ['xf.rownum', false, false],
  ['xf.rank', false, false],
  ['xf.denserank', false, false],
  ['xf.ntile', false, false],
  ['xf.first', true, false],
  ['xf.last', true, false],
  ['xf.lead', true, true],
  ['xf.lag', true, true],
] as const)('@D11.12.1 № 037 · %s показывает только свои настройки', (name, column, offset) => {
  const form = renderColumn(name, {});
  expect(form.includes('name="/properties/column"')).toBe(column);
  expect(form.includes('name="/properties/offset"')).toBe(offset);
  expect(form.includes('name="/properties/buckets"')).toBe(name === 'xf.ntile');
  expect(form).not.toContain('name="/properties/func"');
  expect(form).toContain('name="/properties/output_column"');
  expect(form).toContain('100 000');
  expect(form).toContain('Добавьте хотя бы один ключ сортировки.');
});

it('@D11.12.2 № 037 · сессии по времени с необязательным номером события', () => {
  const props = { table: 'orders', time_column: 'ts', gap: 0.5 };
  const form = renderColumn('xf.sessionize', props);
  expect(form).toContain('<option value="amount"');
  expect(form).toMatch(/name="\/properties\/time_column"[^>]*value="ts"/);
  expect(form).toMatch(/name="\/properties\/gap"[^>]*value="0.5"/);
  expect(form).toContain('value="session_id"');
  expect(form).toContain('value="session_seq"');
  expect(form).toContain('100 000');
  expect(form).not.toContain('Ключи сортировки');
  expect(renderColumn('xf.sessionize', { ...props, emit_seq: false })).not.toContain(
    'name="/properties/seq_column"',
  );
});

it('@D11.13.1 № 037 · разбиение сохраняет буквальный разделитель и подсказки выбранной таблицы', () => {
  const values = { table: 'orders', column: 'amount', separator: ' |\n ', output_column: 'parts' };
  const form = renderColumn('xf.split', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain(' |\n </textarea>');
  expect(form).toContain('value="parts"');
  const manual = renderColumn('xf.split', { table: 'other', column: 'tags' });
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toContain('value="tags"');
  expect(manual).toContain('по символам');
  expect(manual).toContain('заменит');
});

it('@D11.13.2 № 037 · строковые операции сохраняют параметры и подсказки выбранной таблицы', () => {
  const values = { table: 'orders', column: 'amount' };
  const trim = renderColumn('xf.trim', values);
  expect(trim).toContain('<option value="amount"');
  expect(trim).toContain('заменит');
  expect(trim).not.toContain('Разделитель');
  const concat = renderColumn('xf.concat', { ...values, suffix: ' !\n ' });
  expect(concat).toContain(' !\n </textarea>');
  expect(concat).toContain('NULL');
  expect(renderColumn('xf.case', values)).toContain('value="upper" selected=""');
  expect(renderColumn('xf.case', { ...values, mode: 'title' })).toContain(
    'value="title" selected=""',
  );
  expect(renderColumn('xf.length', values)).toContain('value="characters" selected=""');
  expect(renderColumn('xf.length', { ...values, unit: 'bytes' })).toContain(
    'value="bytes" selected=""',
  );
  expect(renderColumn('xf.length', { ...values, unit: 'unknown' })).toContain(
    'unknown · недоступно',
  );
  const part = renderColumn('xf.substring', { ...values, start: 5, length: -2 });
  expect(part).toMatch(/value="5".*value="-2"/);
  expect(unsupported(1.5, { type: 'integer' }, 'xf.substring/properties/length')).toBeUndefined();
});

it('@D11.13.3 № 037 · шаблон сохраняет пробелы, переносы и подсказки поля', () => {
  const form = renderColumn('xf.format', {
    table: 'orders',
    column: 'amount',
    pattern: ' %.2f\n ',
  });
  expect(form).toContain('<option value="amount"');
  expect(form).toContain(' %.2f\n </textarea>');
  expect(form).toContain('заменит');
  expect(form).toContain('%04d');
  for (const pattern of ['', 'a'.repeat(4094) + '%s'])
    expect(renderColumn('xf.format', { table: 'orders', column: 'amount', pattern })).not.toContain(
      'role="alert"',
    );
});

it('@D11.13.4 № 037 · хеш добавляет поле и сохраняет исходное значение', () => {
  const values = { table: 'orders', column: 'amount' };
  const form = renderColumn('xf.hash', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('value="md5" selected=""');
  expect(form).toContain('amount_hash');
  expect(form).not.toContain('заменит');
  expect(form).toContain('шестнадцатерич');
  const hash = renderColumn('xf.hash', { ...values, algorithm: 'hash' });
  expect(hash).toContain('десятич');
  expect(hash).toContain('NULL');
  expect(renderColumn('xf.hash', { ...values, algorithm: 'sha512' })).toContain(
    'sha512 · недоступно',
  );
});

it('@D11.14.1 № 037 · поиск добавляет признак и сохраняет буквальный текст', () => {
  const values = { table: 'orders', column: 'amount', needle: ' .%_\n ' };
  const form = renderColumn('xf.text.match', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('value="contains" selected=""');
  expect(form).toContain('amount_contains');
  expect(form).toContain(' .%_\n </textarea>');
  expect(form).not.toContain('заменит');
  expect(renderColumn('xf.text.match', { ...values, mode: 'starts_with' })).toContain(
    'amount_starts_with',
  );
  expect(renderColumn('xf.text.match', { ...values, mode: 'like' })).toContain('like · недоступно');
  for (const needle of ['', 'a\0', '🌐'.repeat(1025)])
    expect(renderColumn('xf.text.match', { ...values, needle })).toContain('role="alert"');
  for (const needle of [' ', '🌐'.repeat(1024)])
    expect(renderColumn('xf.text.match', { ...values, needle })).not.toContain('role="alert"');
});

it('@D11.14.2 № 037 · замена допускает удаление и проверяет длину обоих полей в символах', () => {
  const values = { table: 'orders', column: 'amount', search: ' .%_\n ' };
  const form = renderColumn('xf.text.replace', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain(' .%_\n </textarea>');
  expect(form).toContain('заменит');
  expect(form).not.toContain('role="alert"');
  expect(renderColumn('xf.text.replace', { ...values, replacement: '' })).not.toContain(
    'role="alert"',
  );
  expect(renderColumn('xf.text.replace', { ...values, search: '' })).toContain('role="alert"');
  for (const key of ['search', 'replacement']) {
    for (const value of ['a\0', '🌐'.repeat(1025)])
      expect(renderColumn('xf.text.replace', { ...values, [key]: value })).toContain(
        'role="alert"',
      );
    for (const value of [' ', '🌐'.repeat(1024)])
      expect(renderColumn('xf.text.replace', { ...values, [key]: value })).not.toContain(
        'role="alert"',
      );
  }
});

it('@D11.14.3 № 037 · регулярное выражение сохраняет пробелы, переносы и экранирование', () => {
  const values = { table: 'orders', column: 'amount' };
  const form = renderColumn('xf.regex.match', { ...values, pattern: ' \\d+%\n ' });
  expect(form).toContain('<option value="amount"');
  expect(form).toContain(' \\d+%\n </textarea>');
  expect(form).toContain('заменит');
  expect(form).toContain('логический');
  for (const pattern of ['', 'a\0', '🌐'.repeat(1025)])
    expect(renderColumn('xf.regex.match', { ...values, pattern })).toContain('role="alert"');
  for (const pattern of [' ', '🌐'.repeat(1024)])
    expect(renderColumn('xf.regex.match', { ...values, pattern })).not.toContain('role="alert"');
});

it('@D11.14.4 № 037 · извлечение предлагает поле, номер и имена групп', () => {
  const values = {
    table: 'orders',
    column: 'amount',
    pattern: ' (\\d+)\\.(\\d+)\n ',
    group_index: 2,
    group_names: 'whole, cents',
  };
  const form = renderColumn('xf.regex.extract', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain(values.pattern + '</textarea>');
  expect(form).toContain('name="/properties/group_index"');
  expect(form).toContain('min="0" max="9"');
  expect(form).toContain('whole, cents');
  expect(form).toContain('заменит');
  expect(form).not.toContain('role="alert"');
  for (const invalid of [{ pattern: '' }, { pattern: 'a\0' }, { group_names: '🌐'.repeat(1025) }])
    expect(renderColumn('xf.regex.extract', { ...values, ...invalid })).toContain('role="alert"');
});

it('@D11.14.5 № 037 · замена по выражению сохраняет подстановки и допускает удаление', () => {
  const values = {
    table: 'orders',
    column: 'amount',
    pattern: ' (\\d+)\n ',
    replacement: ' \\1\n ',
  };
  const form = renderColumn('xf.regex', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain(values.pattern + '</textarea>');
  expect(form).toContain(values.replacement + '</textarea>');
  expect(form).toContain('1 МиБ');
  for (const replacement of ['', '🌐'.repeat(1024)])
    expect(renderColumn('xf.regex', { ...values, replacement })).not.toContain('role="alert"');
  for (const invalid of [
    { pattern: '' },
    { replacement: 'a\0' },
    { replacement: '🌐'.repeat(1025) },
  ])
    expect(renderColumn('xf.regex', { ...values, ...invalid })).toContain('role="alert"');
});

it('@D11.15.1 № 037 · разбор URL добавляет выбранную часть справа', () => {
  const values = { table: 'orders', column: 'url' };
  const form = renderColumn('xf.url.parse', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('Часть URL');
  expect(form).toContain('value="host" selected=""');
  expect(form).toContain('url_host');
  expect(form).not.toContain('заменит');
  for (const kind of ['scheme', 'host', 'port', 'path', 'query', 'fragment']) {
    const selected = renderColumn('xf.url.parse', { ...values, kind });
    expect(selected).toContain('value="' + kind + '" selected=""');
    expect(selected).toContain('url_' + kind);
  }
  expect(renderColumn('xf.url.parse', { ...values, kind: 'domain' })).toContain(
    'domain · недоступно',
  );
});

it('@D11.15.2 № 037 · два текстовых поля и имя результата для каждой метрики', () => {
  const values = { table: 'orders', left_column: 'a', right_column: 'b' };
  const form = renderColumn('xf.text.similarity', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('value="levenshtein" selected=""');
  expect(form).toContain('a_b_levenshtein_score');
  expect(form).toContain('1024');
  expect(form).not.toContain('заменит');
  for (const algorithm of ['damerau_levenshtein', 'jaccard', 'jaro_winkler']) {
    const selected = renderColumn('xf.text.similarity', { ...values, algorithm });
    expect(selected).toContain('value="' + algorithm + '" selected=""');
    expect(selected).toContain('a_b_' + algorithm + '_score');
  }
  const manual = renderColumn('xf.text.similarity', {
    ...values,
    table: 'other',
    algorithm: 'unknown',
  });
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toContain('unknown · недоступно');
});

it('@D11.15.3 № 037 · Base64 добавляет текстовое поле с именем по режиму', () => {
  const values = { table: 'orders', column: 'body' };
  const form = renderColumn('xf.text.base64', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('value="encode" selected=""');
  expect(form).toContain('body_encode');
  expect(form).not.toContain('заменит');
  const decode = renderColumn('xf.text.base64', { ...values, table: 'other', mode: 'decode' });
  expect(decode).not.toContain('<option value="amount"');
  expect(decode).toContain('value="decode" selected=""');
  expect(decode).toContain('body_decode');
  expect(decode).toContain('UTF-8');
});

it('@D11.15.4 № 037 · длина и заполнитель считаются по кодовым точкам', () => {
  const values = { table: 'orders', column: 'id', length: 10 };
  const form = renderColumn('xf.text.padding', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('value="left" selected=""');
  expect(form).toContain('обрезается с конца');
  expect(form).toContain('Без имени он заменит');
  for (const fill of ['', ' ', '🌐'.repeat(1024)])
    expect(renderColumn('xf.text.padding', { ...values, fill })).not.toContain('role="alert"');
  for (const fill of ['\0', '🌐'.repeat(1025)])
    expect(renderColumn('xf.text.padding', { ...values, fill })).toContain('role="alert"');
  const manual = renderColumn('xf.text.padding', { ...values, table: 'other', side: 'future' });
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toContain('future · недоступно');
});

it.each(['xf.text.reverse', 'xf.text.slug', 'xf.text.strip_html'])(
  '@D11.15.5 @D11.15.7 @D11.15.8 № 037 · %s предлагает поля выбранной таблицы и ручной ввод',
  (component) => {
    const values = { table: 'orders', column: 'amount' };
    const form = renderColumn(component, values);
    expect(form).toContain('<option value="amount"');
    expect(form).toContain('Без имени он заменит');
    const manual = renderColumn(component, {
      table: 'other',
      column: 'code',
      output_column: 'transformed',
    });
    expect(manual).not.toContain('<option value="amount"');
    expect(manual).toContain('value="code"');
    expect(manual).toContain('value="transformed"');
  },
);

it('@D11.15.6 № 037 · повтор строки различает пропуск числа повторов и ноль', () => {
  const values = { table: 'orders', column: 'amount' };
  const form = renderColumn('xf.text.repeat', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('Без имени он заменит');
  expect(form).toContain('1 048 576 байт UTF-8');
  expect(form).toContain('placeholder="2"');
  expect(form).toContain('min="0"');
  expect(form).toContain('max="1048576"');
  const zero = renderColumn('xf.text.repeat', { ...values, table: 'other', count: 0 });
  expect(zero).not.toContain('<option value="amount"');
  expect(zero).toMatch(/name="\/properties\/count"[^>]*value="0"/);
});

it('@D11.15.9 № 037 · разбиение на поля сохраняет разделитель и порядок имён', () => {
  const values = {
    table: 'orders',
    column: 'amount',
    delimiter: ' |\n ',
    output_columns: 'lat, lon',
  };
  const form = renderColumn('xf.text.tocolumns', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain(' |\n </textarea>');
  expect(form).toContain('lat, lon</textarea>');
  expect(form).not.toContain('Имя результата');
  expect(form).not.toContain('role="alert"');
  const manual = renderColumn('xf.text.tocolumns', {
    ...values,
    table: 'other',
    column: 'coords',
    drop_source: true,
  });
  expect(manual).not.toContain('<option value="amount"');
  expect(manual).toContain('value="coords"');
  expect(manual).toContain('checked=""');
  for (const invalid of [
    { delimiter: '' },
    { delimiter: '\0' },
    { output_columns: '🌐'.repeat(1025) },
  ])
    expect(renderColumn('xf.text.tocolumns', { ...values, ...invalid })).toContain('role="alert"');
});

it('@D11.16.1 № 037 · дата по умолчанию, локальное время и момент со смещением', () => {
  const values = { table: 'orders', column: 'amount' };
  const form = renderColumn('xf.dt.parse', values);
  expect(form).toContain('name="/properties/format"');
  expect(form).toContain('value="%Y-%m-%d" selected=""');
  expect(form).toContain('28.12.2026');
  expect(form).toContain('28/12/2026');
  expect(form).toContain('2026-12-28 00:15:00');
  expect(form).toContain('2026-12-28 00:15:00+03:00');
  expect(form).toContain('заменит');
  expect(renderColumn('xf.dt.parse', { ...values, format: '%Y-%m-%dT%H:%M:%S%z' })).toContain(
    'value="%Y-%m-%dT%H:%M:%S%z" selected="">2026-12-28T00:15:00+03:00',
  );
  expect(renderColumn('xf.dt.parse', { ...values, format: '%Q' })).toContain('%Q · недоступно');
});

it('@D11.16.2 № 037 · вывод момента в UTC', () => {
  const values = { table: 'orders', column: 'created' };
  const form = renderColumn('xf.dt.format', values);
  expect(form).toContain('value="%Y-%m-%d" selected=""');
  expect(form).toContain('UTC');
  expect(form).toContain('только для моментов');
  expect(form).toContain('2026-12-28 00:15:00+00:00');
  expect(form).not.toContain('+03:00');
  expect(renderColumn('xf.dt.format', { ...values, format: '%Y-%m-%dT%H:%M:%S%z' })).toContain(
    'value="%Y-%m-%dT%H:%M:%S%z" selected="">2026-12-28T00:15:00+00:00',
  );
});

it('@D11.16.3 № 037 · часть даты и нумерация дней недели', () => {
  const values = { table: 'orders', column: 'created' };
  const form = renderColumn('xf.dt.extract', values);
  expect(form).toContain('value="day" selected="">День месяца');
  expect(form).toContain('value="dayofweek">День недели (вс = 0)');
  expect(form).toContain('value="isodow">День недели ISO (вс = 7)');
  expect(form).toContain('Секунды Unix');
  expect(form).toContain('UTC');
  expect(renderColumn('xf.dt.extract', { ...values, unit: 'decade' })).toContain(
    'decade · недоступно',
  );
});

it('@D11.16.4 № 037 · два поля даты и единицы разности', () => {
  const values = { table: 'orders', start_column: 'opened', end_column: 'closed' };
  const form = renderColumn('xf.dt.diff', values);
  expect(form).toContain('name="/properties/start_column"');
  expect(form).toContain('name="/properties/end_column"');
  expect(form).toContain('value="day" selected="">Дни');
  for (const key of ['dayofweek', 'isodow', 'dayofyear'])
    expect(form).toContain('value="' + key + '">Дни (' + key + ')');
  expect(form).toContain('value="epoch">Секунды (epoch)');
  expect(form).toContain('UTC');
  expect(form).toContain('placeholder="date_diff"');
  expect(form).not.toContain('заменит');
  expect(renderColumn('xf.dt.diff', { ...values, unit: 'decade' })).toContain(
    'decade · недоступно',
  );
});

it('@D11.16.5 № 037 · сдвиг на целое число единиц времени', () => {
  const values = { table: 'orders', column: 'created' };
  const form = renderColumn('xf.dt.add', values);
  expect(form).toContain('name="/properties/amount"');
  expect(form).toContain('placeholder="1"');
  expect(form).toContain('value="day" selected="">Дни');
  expect(form).toContain('value="week">Недели');
  expect(form).not.toContain('epoch');
  expect(form).toContain('UTC');
  expect(form).toContain('заменит');
  for (const amount of [-1, 0])
    expect(renderColumn('xf.dt.add', { ...values, amount })).toContain('value="' + amount + '"');
  expect(renderColumn('xf.dt.add', { ...values, unit: 'epoch' })).toContain('epoch · недоступно');
});

it('@D11.16.6 № 037 · начало периода и обозначения дня и секунды', () => {
  const values = { table: 'orders', column: 'created' };
  const form = renderColumn('xf.dt.trunc', values);
  expect(form).toContain('value="day" selected="">День');
  for (const unit of ['dayofweek', 'isodow', 'dayofyear'])
    expect(form).toContain('value="' + unit + '">День (' + unit + ')');
  expect(form).toContain('value="epoch">Секунда (epoch)');
  expect(form).toContain('понедельника');
  expect(form).toContain('UTC');
  expect(renderColumn('xf.dt.trunc', { ...values, unit: 'decade' })).toContain(
    'decade · недоступно',
  );
});

it('@D11.16.7 № 037 · направление перевода времени зависит от типа поля', () => {
  const values = { table: 'orders', column: 'sold' };
  const form = renderColumn('xf.dt.tz', values);
  expect(form).toContain('Часовой пояс');
  expect(form).toContain('name="/properties/timezone"');
  expect(form).toContain('placeholder="America/New_York"');
  expect(form).toContain('полночь');
  expect(form).toContain('в момент');
  expect(form).toContain('в местное время');
  expect(form).toContain('Без имени он заменит');
  expect(renderColumn('xf.dt.tz', { ...values, timezone: 'Europe/Moscow' })).toContain(
    'value="Europe/Moscow"',
  );
});

it('@D11.16.8 № 037 · размер интервала и фиксированные единицы времени', () => {
  const values = { table: 'orders', column: 'created' };
  const form = renderColumn('xf.dt.bin', values);
  expect(form).toContain('placeholder="5"');
  expect(form).toContain('value="minute" selected="">Минуты');
  for (const unit of ['second', 'hour', 'day']) expect(form).toContain('value="' + unit + '"');
  expect(form).toContain('1 января 1970');
  expect(form).toContain('UTC');
  expect(form).toContain('заменит');
  const custom = renderColumn('xf.dt.bin', { ...values, count: 7, unit: 'month' });
  expect(custom).toContain('value="7"');
  expect(custom).toContain('month · недоступно');
});

it('@D11.16.10 № 037 · направление преобразования времени Unix', () => {
  const values = { table: 'events', column: 'sec' };
  const form = renderColumn('xf.dt.epoch', values);
  expect(form).toContain('name="/properties/mode"');
  expect(form).toContain('value="to" selected="">В секунды Unix');
  expect(form).toContain('1 января 1970 года');
  expect(form).toContain('UTC');
  expect(form).toContain('заменит');
  expect(renderColumn('xf.dt.epoch', { ...values, mode: 'from' })).toContain(
    'value="from" selected="">Из секунд Unix',
  );
  expect(renderColumn('xf.dt.epoch', { ...values, mode: 'ms' })).toContain('ms · недоступно');
});

it('@D11.17.1 № 037 · точность округления и замена исходного поля', () => {
  const values = { table: 'orders', column: 'amount' };
  const form = renderColumn('xf.num.round', values);
  expect(form).toContain('name="/properties/decimals"');
  expect(form).toContain('min="-18" max="18" placeholder="0"');
  expect(form).toContain('до десятков');
  expect(form).toContain('заменит');
  expect(renderColumn('xf.num.round', { ...values, decimals: -2 })).toContain('value="-2"');
});

it('@D11.17.2 № 037 · точный делитель и выбор поведения при нехватке точности', () => {
  const values = { table: 'orders', column: 'amount', divisor: '-9007199254740993.25' };
  const form = renderColumn('xf.num.mod', values);
  expect(form).toContain('name="/properties/divisor"');
  expect(form).toContain('value="-9007199254740993.25"');
  expect(form).toContain('через точку');
  expect(form).toContain('name="/properties/on_precision_loss"');
  expect(form).toContain('value="stop" selected="">Остановить');
  expect(renderColumn('xf.num.mod', { ...values, on_precision_loss: 'round' })).toContain(
    'value="round" selected="">Округлить',
  );
  for (const divisor of ['-0.00', '1e2', '1,2', '1'.repeat(39)])
    expect(renderColumn('xf.num.mod', { ...values, divisor })).toContain('aria-invalid="true"');
  for (const divisor of ['+0.01', '9'.repeat(38)])
    expect(renderColumn('xf.num.mod', { ...values, divisor })).not.toContain('aria-invalid="true"');
});

it.each(['xf.num.abs', 'xf.num.sqrt'])(
  '@D11.17.3 @D11.17.6 № 037 · %s предлагает поля таблицы без дополнительных параметров',
  (component) => {
    const form = renderColumn(component, { table: 'orders', column: 'amount' });
    expect(form).toContain('<option value="amount"');
    expect(form).toContain('name="/properties/output_column"');
    expect(form).toContain('заменит');
    expect(form).not.toMatch(/divisor|decimals|on_precision_loss|\/properties\/base|exponent/);
  },
);

it('@D11.17.4 № 037 · логарифм по умолчанию и ошибка основания', () => {
  const values = { table: 'orders', column: 'amount' };
  const form = renderColumn('xf.num.log', values);
  expect(form).toContain('name="/properties/base"');
  expect(form).toContain('натуральный логарифм');
  expect(form).not.toContain('aria-invalid="true"');
  for (const base of [null, 0, -2, 1, '2', '1e-', '1e309'])
    expect(renderColumn('xf.num.log', { ...values, base })).toContain('aria-invalid="true"');
  for (const base of [0.5, 1e-20, 1.0000000000000002]) {
    const html = renderColumn('xf.num.log', { ...values, base });
    expect(html).toContain('value="' + base + '"');
    expect(html).not.toContain('aria-invalid="true"');
  }
});

it('@D11.17.4 № 037 · @D11.17.5 ввод основания и показателя без округления и очистка', () => {
  expect(numericArgument('')).toBeUndefined();
  expect(unsupported('1e-', { type: 'number' }, 'xf.num.log/properties/base')).toBeUndefined();
  expect(
    unsupported('1e-', { type: 'number' }, 'xf.num.power/properties/exponent'),
  ).toBeUndefined();
  for (const input of ['-', '-.', '1e-', '1e309', '1e-400', '-1E-400', '0x10', 'NaN'])
    expect(numericArgument(input)).toBe(input);
  for (const input of ['0', '0e-400', '-0.5', '-2', '0.5', '1e-20', '1.0000000000000002', '5e-324'])
    expect(numericArgument(input)).toBe(Number(input));
});

it('@D11.17.5 № 037 · возведение в квадрат и явный показатель степени', () => {
  const values = { table: 'orders', column: 'amount' };
  const form = renderColumn('xf.num.power', values);
  expect(form).toContain('<option value="amount"');
  expect(form).toContain('name="/properties/exponent"');
  expect(form).toContain('Показатель степени');
  expect(form).toContain('в квадрат');
  expect(form).toContain('name="/properties/output_column"');
  expect(form).not.toContain('aria-invalid="true"');
  for (const exponent of [null, '2', '1e-', '1e309']) {
    const html = renderColumn('xf.num.power', { ...values, exponent });
    expect(html).toContain('aria-invalid="true"');
    expect(html).toContain('Недопустимый показатель');
    expect(html).toContain('value="' + exponent + '"');
  }
  for (const exponent of [0, 1, -0.5, 1.0000000000000002]) {
    const html = renderColumn('xf.num.power', { ...values, exponent });
    expect(html).toContain('value="' + exponent + '"');
    expect(html).not.toContain('aria-invalid="true"');
  }
});

it('@D11.17.7 № 037 · режимы разбиения сохраняют поле и меняют только настройки интервалов', () => {
  const values = { table: 'orders', column: 'amount', output_column: 'group_name' };
  const form = (args: Record<string, unknown>) =>
    renderColumn('xf.num.bucketize', { ...values, ...args });
  const equal = form({});
  expect(equal).toContain('<option value="amount"');
  expect(equal).toContain('name="/properties/low"');
  expect(equal).toContain('placeholder="100"');
  expect(equal).not.toContain('name="/properties/bounds"');
  expect(unsupported('1e-', { type: 'number' }, 'xf.num.bucketize/properties/low')).toBeUndefined();
  expect(
    unsupported('1e-', { type: 'integer' }, 'xf.num.bucketize/properties/buckets'),
  ).toBeUndefined();
  expect(form({ buckets: numericArgument('') })).toEqual(equal);
  expect(form({ buckets: numericArgument('1e-') })).toContain('value="1e-"');
  for (const args of [
    { low: '1e-' },
    { low: 2, high: 2 },
    { buckets: '1e-' },
    { buckets: 0 },
    { buckets: 1.5 },
    { buckets: 101 },
    { bounds: '' },
    { bounds: '1,,2' },
    { bounds: '1,1' },
    { bounds: '0,1e-400' },
    { bounds: '18,65', labels: 'a,b' },
    { bounds: '18', labels: 'a, ' },
  ]) {
    expect(form(args)).toContain('aria-invalid="true"');
  }
  const manual = form({ bounds: '18, 65', labels: 'Дети, Взрослые, Старшие' });
  expect(manual).toContain('name="/properties/labels"');
  expect(manual).toContain('value="group_name"');
  expect(manual).not.toContain('aria-invalid="true"');
  expect(manual).not.toContain('name="/properties/low"');
});
