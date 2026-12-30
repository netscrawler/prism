import { expect, it, vi } from 'vitest';
import { apiError } from '../../../shared/api';
import { reportIssues, unchangedIssues } from './reportIssues';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('@D06 № 125 правка столбца сохраняет ошибку дубля, исправление первого имени снимает её', () => {
  const snapshot = (name: string, column: string) =>
    JSON.stringify({
      nodes: [
        {
          id: 'lua',
          component: 'xf.lua',
          properties: { outputs: [{ name, columns: [{ name: column }] }, { name: 'summary' }] },
        },
      ],
    });
  const errors = [{ path: '/nodes/0/properties/outputs/1/name', code: 'duplicate_output_name' }];
  const original = snapshot('summary', 'id');
  expect(unchangedIssues(original, snapshot('summary', 'value'), errors)).toEqual(errors);
  expect(unchangedIssues(original, snapshot('details', 'id'), errors)).toEqual([]);
});

it('@G01 № 053 при замене блока и исправлении источника сохраняется только независимая ошибка', () => {
  const text = (type: string, options: object) =>
    JSON.stringify({
      nodes: [
        { id: 'out', properties: { layout: { rows: [{ blocks: [{ id: 'main', type }] }] } } },
      ],
      parameters: [{ name: 'a', options_from: { node: 'out' }, ...options }],
    });
  const title = { path: '/title', code: 'required' };
  const issues = [
    title,
    { path: '/dsl/nodes/0/properties/layout/rows/0/blocks/0/kind', code: 'required' },
    { path: '/parameters/0/options_from', code: 'parameter_options_conflict' },
  ];
  expect(unchangedIssues(text('chart', { enum: ['a'] }), text('table', {}), issues)).toEqual([
    title,
  ]);
});

it('@G01 подпись параметра не снимает ошибки ограничений', () => {
  const snapshot = (title: string, pattern: string) =>
    JSON.stringify({ parameters: [{ name: 'a', title, pattern, default: 'abc' }] });
  const errors = [
    { path: '/parameters/0/default', code: 'param_pattern' },
    { path: '/parameters/0/options_from', code: 'parameter_options_conflict' },
  ];
  const original = snapshot('A', '^x');
  expect(unchangedIssues(original, snapshot('Б', '^x'), errors)).toEqual(errors);
  expect(unchangedIssues(original, snapshot('Б', '^a'), errors)).toEqual([errors[1]]);
});

it('@D05 № 147 смена макета снимает ошибку формата только своего выхода', () => {
  const snapshot = (type: string) =>
    JSON.stringify({
      nodes: ['first', 'second'].map((id) => ({
        id,
        component: 'snk.report',
        properties: {
          formats: ['csv', 'text'],
          layout: { rows: [{ blocks: [{ type: id === 'first' ? 'table' : type }] }] },
        },
      })),
    });
  const errors = [0, 1].map((i) => ({
    path: `/nodes/${i}/properties/formats/1`,
    code: 'format_empty',
  }));
  expect(unchangedIssues(snapshot('table'), snapshot('text'), errors)).toEqual([errors[0]]);
});

it('@D11.03.2 № 037 исправление ключей снимает ошибку порядка выбора и только устранённые дубли', () => {
  const snapshot = (properties: object) =>
    JSON.stringify({ nodes: [{ id: 'unique', component: 'xf.distinct', properties }] });
  const order = [{ path: '/dsl/nodes/0/properties/order_by', code: 'invalid_schema' }];
  const original = snapshot({ order_by: ['id'] });
  expect(unchangedIssues(original, snapshot({ columns: ['id'], order_by: ['id'] }), order)).toEqual(
    [],
  );
  const duplicates = ['columns', 'order_by'].map((key) => ({
    path: '/nodes/0/properties/' + key + '/1',
    code: 'duplicate_reference',
  }));
  const repeated = ['id', 'id'];
  const both = snapshot({ columns: repeated, order_by: repeated });
  const fixed = ['amount', 'id'];
  expect(
    unchangedIssues(both, snapshot({ columns: fixed, order_by: repeated }), duplicates),
  ).toEqual([duplicates[1]]);
  expect(
    unchangedIssues(both, snapshot({ columns: repeated, order_by: fixed }), duplicates),
  ).toEqual([duplicates[0]]);
});

it('@D11.03.3 № 037 · пустой порядок сортировки не требует ключей удаления дублей', () => {
  const snapshot = (order_by: object[]) =>
    JSON.stringify({
      nodes: [{ id: 'sort', component: 'xf.sort', properties: { order_by } }],
    });
  const errors = [{ path: '/dsl/nodes/0/properties/order_by', code: 'invalid_schema' }];
  expect(reportIssues(snapshot([]), errors)[0]?.message).toBe(
    'Добавьте хотя бы один ключ сортировки.',
  );
  expect(unchangedIssues(snapshot([]), snapshot([{ column: 'amount' }]), errors)).toEqual([]);
});

it('@D11.04 № 037 · ошибка поля снимается при выборе подсчёта строк', () => {
  const snapshot = (func: string) =>
    JSON.stringify({
      nodes: [{ id: 'group', component: 'xf.groupby', properties: { aggregations: [{ func }] } }],
    });
  const errors = [
    'group_by/0',
    'aggregations/0/func',
    'aggregations/0/column',
    'aggregations/0/output',
  ].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(snapshot('sum'), errors).map((issue) => issue.label)).toEqual([
    'Узел group · Ключ 1',
    'Узел group · Функция 1',
    'Узел group · Поле 1',
    'Узел group · Имя результата 1',
  ]);
  expect(unchangedIssues(snapshot('sum'), snapshot('count'), errors)).toEqual([
    errors[0],
    errors[3],
  ]);
});

it('@D11.05 № 037 · исправление первой пары и левой таблицы снимает только связанные ошибки', () => {
  const snapshot = (left_table: string, left: string) =>
    JSON.stringify({
      nodes: [
        {
          id: 'join',
          component: 'xf.join',
          properties: {
            left_table,
            right_table: 'orders',
            keys: [
              { left, right: 'id' },
              { left: 'order', right: 'id' },
            ],
          },
        },
      ],
    });
  const errors = ['right_table', 'keys/1/left', 'keys/1/right'].map((path) => ({
    path: '/dsl/nodes/0/properties/' + path,
    code: 'duplicate_reference',
  }));
  const original = snapshot('orders', 'order');
  expect(unchangedIssues(original, snapshot('orders', 'client'), errors)).toEqual([
    errors[0],
    errors[2],
  ]);
  expect(unchangedIssues(original, snapshot('clients', 'order'), errors)).toEqual(errors.slice(1));
});

it.each(['xf.join', 'xf.join.cross'])('@D11.05 @D11.11 № 037 · входы %s', (component) => {
  const snapshot = (output: string, name: string, column = 'id', other = 'elsewhere') =>
    JSON.stringify({
      nodes: [
        { id: 'a', component: 'src.postgres', output },
        {
          id: 'b',
          component: 'xf.lua',
          properties: { outputs: [{ name, columns: [{ name: column }] }] },
        },
        { id: 'c', component: 'src.postgres', output: other },
        {
          id: 'join',
          component,
          inputs: ['b', 'a'],
          properties: { left_table: 'orders', right_table: 'regions' },
        },
      ],
    });
  const errors = ['left_table', 'right_table'].map((side) => ({
    path: '/dsl/nodes/3/properties/' + side,
    code: 'unknown_table',
  }));
  const original = snapshot('sales', 'cities');
  expect(unchangedIssues(original, snapshot('orders', 'cities'), errors)).toEqual([errors[1]]);
  expect(unchangedIssues(original, snapshot('sales', 'regions'), errors)).toEqual([errors[0]]);
  expect(unchangedIssues(original, snapshot('sales', 'cities', 'title', 'orders'), errors)).toEqual(
    errors,
  );
});

it('@D11.06 № 037 · исправление порядка и источников снимает связанные ошибки таблиц', () => {
  const snapshot = (name: string, output: string, inputs = ['a', 'b']) =>
    JSON.stringify({
      nodes: [
        {
          id: 'a',
          component: 'xf.lua',
          properties: { outputs: [{ name: 'one' }, { name: 'two' }] },
        },
        { id: 'b', component: 'src.postgres', output },
        { id: 'set', component: 'xf.except', inputs, properties: { tables: [name, 'two'] } },
      ],
    });
  const errors = [
    { path: '/dsl/nodes/2/properties/tables/1', code: 'duplicate_reference' },
    { path: '/dsl/nodes/2/properties/match_by', code: 'invalid_schema' },
  ];
  const original = snapshot('one', 'three');
  expect(reportIssues(original, errors).map((issue) => issue.label)).toEqual([
    'Узел set · Таблица 2',
    'Узел set · Сопоставление столбцов',
  ]);
  expect(unchangedIssues(original, snapshot('three', 'three'), errors)).toEqual([errors[1]]);
  const unknown = [{ path: '/nodes/2/properties/tables/0', code: 'unknown_table' }];
  expect(unchangedIssues(snapshot('three', 'other'), snapshot('three', 'three'), unknown)).toEqual(
    [],
  );
  const count = [{ path: '/nodes/2/properties/tables', code: 'input_count' }];
  expect(unchangedIssues(snapshot('one', 'three', ['a']), original, count)).toEqual([]);
});

it('@D11.06 · замена третьей таблицы не исправляет совпадение первых двух источников', () => {
  const snapshot = (last: string) =>
    JSON.stringify({
      nodes: [
        {
          id: 'a',
          component: 'xf.lua',
          properties: { outputs: [{ name: 'one' }, { name: 'two' }] },
        },
        { id: 'b' },
        { id: 'c' },
        {
          id: 'set',
          component: 'xf.except',
          inputs: ['a', 'b', 'c'],
          properties: { tables: ['one', 'two', last] },
        },
      ],
    });
  const errors = [{ path: '/dsl/nodes/3/properties/tables/1', code: 'duplicate_reference' }];
  expect(unchangedIssues(snapshot('b'), snapshot('c'), errors)).toEqual(errors);
});

it('@D11.07 · правки основной таблицы, ключей и имён снимают только связанные ошибки', () => {
  const snapshot = (main_table: string, left: string, name: string) =>
    JSON.stringify({
      nodes: [
        { id: 'a', component: 'src.postgres', output: 'orders' },
        { id: 'b', component: 'src.postgres', output: 'cities' },
        {
          id: 'mapped',
          component: 'xf.map',
          inputs: ['a', 'b'],
          properties: {
            main_table,
            lookups: [
              {
                table: 'cities',
                keys: [
                  { left, right: 'city' },
                  { left: 'id', right: 'id' },
                ],
              },
            ],
            fields: [
              { table: 'orders', field: 'id', name },
              { table: 'cities', field: 'id', name: 'id' },
            ],
          },
        },
      ],
    });
  const errors = [
    'lookups/0/table',
    'lookups/0/keys/1/left',
    'fields/1/name',
    'fields/0/table',
  ].map((path, i) => ({
    path: '/dsl/nodes/2/properties/' + path,
    code: i === 3 ? 'unknown_table' : 'duplicate_reference',
  }));
  const original = snapshot('cities', 'id', 'ID');
  expect(reportIssues(original, errors).map((issue) => issue.label)).toEqual([
    'Узел mapped · Справочник 1',
    'Узел mapped · Основное поле 1.2',
    'Узел mapped · Имя результата 2',
    'Узел mapped · Таблица поля 1',
  ]);
  expect(unchangedIssues(original, snapshot('orders', 'id', 'ID'), errors)).toEqual(
    errors.slice(1, 3),
  );
  expect(unchangedIssues(original, snapshot('cities', 'code', 'order_id'), errors)).toEqual([
    errors[0],
    errors[3],
  ]);
});

it('@D11.09.2 № 037 · отбор по группам требует порядок и хотя бы одну строку', () => {
  const draft = JSON.stringify({ nodes: [{ id: 'ranked', component: 'xf.rank.filter' }] });
  const errors = ['order_by', 'count'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(draft, errors)).toMatchObject([
    { label: 'Узел ranked · Ключи сортировки', message: 'Добавьте хотя бы один ключ сортировки.' },
    {
      label: 'Узел ranked · Количество строк',
      message: 'Введите целое число от 1 до 2 147 483 647.',
    },
  ]);
});

it('@D11.09.3 № 037 · ошибки заполнения привязаны к полям', () => {
  const draft = JSON.stringify({
    nodes: [
      { id: 'a', component: 'xf.fill_forward' },
      { id: 'b', component: 'xf.fill_constant' },
    ],
  });
  expect(
    reportIssues(draft, [
      { path: '/nodes/0/properties/order_by', code: 'invalid_schema' },
      { path: '/nodes/0/properties/column', code: 'required_field' },
      { path: '/nodes/1/properties/value', code: 'required_field' },
    ]),
  ).toMatchObject([
    { label: 'Узел a · Ключи сортировки', message: 'Добавьте хотя бы один ключ сортировки.' },
    { label: 'Узел a · Заполняемое поле' },
    { label: 'Узел b · Константа' },
  ]);
});

it.each(['xf.rollup', 'xf.cube'])(
  '@D11.10.1 № 037 · %s поясняет ограничения ключей при проверке',
  (component) => {
    const text = JSON.stringify({ nodes: [{ id: 'totals', component }] });
    const fields = ['invalid_schema', 'required_field'].map((code) => ({
      path: '/dsl/nodes/0/properties/group_by',
      code,
    }));
    for (const issue of reportIssues(text, fields)) expect(issue.message).toContain('от 1 до 6');
  },
);

it('@D11.10.2 № 037 · ошибки окна указывают на свойства узла', () => {
  const text = JSON.stringify({ nodes: [{ id: 'win', component: 'xf.cumulative' }] });
  const errors = ['func', 'output_column', 'order_by'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'required_field',
  }));
  expect(reportIssues(text, errors)).toMatchObject([
    { label: 'Узел win · Функция' },
    { label: 'Узел win · Имя результата' },
    { label: 'Узел win · Ключи сортировки', message: 'Добавьте хотя бы один ключ сортировки.' },
  ]);
});

it('@D11.10.3 № 037 · ошибка уровня квантиля указывает допустимый диапазон', () => {
  const text = JSON.stringify({ nodes: [{ id: 'q', component: 'xf.approx.quantile' }] });
  const path = '/dsl/nodes/0/properties/quantile';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел q · Уровень квантиля', message: 'Введите число от 0 до 1 включительно.' },
  ]);
});

it('@D11.12.1 № 037 · ошибки порядка, смещения и числа частей ведут к полям', () => {
  const text = JSON.stringify({
    nodes: [
      { id: 'prev', component: 'xf.lag' },
      { id: 'tile', component: 'xf.ntile' },
    ],
  });
  expect(
    reportIssues(text, [
      { path: '/nodes/0/properties/order_by', code: 'required_field' },
      { path: '/nodes/0/properties/offset', code: 'invalid_schema' },
      { path: '/nodes/1/properties/buckets', code: 'required_field' },
    ]),
  ).toMatchObject([
    { label: 'Узел prev · Ключи сортировки', message: 'Добавьте хотя бы один ключ сортировки.' },
    { label: 'Узел prev · Смещение', message: 'Введите целое число от 0 до 100 000.' },
    { label: 'Узел tile · Число частей', message: 'Введите целое число от 1 до 100 000.' },
  ]);
});

it('@D11.12.2 № 037 · ошибка порога ведёт к настройке паузы', () => {
  const text = JSON.stringify({ nodes: [{ id: 'events', component: 'xf.sessionize' }] });
  const path = '/dsl/nodes/0/properties/gap';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел events · Порог паузы', message: 'Введите число больше нуля.' },
  ]);
});

it('@D11.13.1 № 037 · ошибка разделителя ведёт к полю узла', () => {
  const text = JSON.stringify({ nodes: [{ id: 'parts', component: 'xf.split' }] });
  const path = '/dsl/nodes/0/properties/separator';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел parts · Разделитель' },
  ]);
});

it('@D11.13.2 № 037 · ошибки указывают на параметры строковых операций', () => {
  const nodes = ['concat', 'case', 'length', 'substring'].map((id) => ({
    id,
    component: 'xf.' + id,
  }));
  const fields = ['suffix', 'mode', 'unit', 'start', 'length'].map((key, i) => ({
    path: '/dsl/nodes/' + Math.min(i, 3) + '/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(JSON.stringify({ nodes }), fields)).toMatchObject([
    { label: 'Узел concat · Суффикс' },
    { label: 'Узел case · Регистр' },
    { label: 'Узел length · Единица длины' },
    { label: 'Узел substring · Начальная позиция' },
    { label: 'Узел substring · Длина' },
  ]);
});

it('@D11.13.3 № 037 · шаблон значения отличается от шаблона параметра', () => {
  const text = JSON.stringify({ nodes: [{ id: 'label', component: 'xf.format' }] });
  const path = '/dsl/nodes/0/properties/pattern';
  const { fields } = apiError({
    error: { fields: [{ path, code: 'invalid_schema' }] },
    response: new Response(null, { status: 422 }),
  });
  expect(reportIssues(text, fields)).toMatchObject([
    { path, label: 'Узел label · Шаблон', message: expect.stringContaining('1024') },
  ]);
});

it('@D11.13.4 № 037 · ошибка алгоритма ведёт к полю узла', () => {
  const text = JSON.stringify({ nodes: [{ id: 'key', component: 'xf.hash' }] });
  const path = '/dsl/nodes/0/properties/algorithm';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел key · Алгоритм' },
  ]);
});

it('@D11.14.1 № 037 · ошибки поиска ведут к тексту и режиму', () => {
  const text = JSON.stringify({ nodes: [{ id: 'check', component: 'xf.text.match' }] });
  for (const [key, label] of Object.entries({ needle: 'Что искать', mode: 'Где искать' })) {
    const path = '/dsl/nodes/0/properties/' + key;
    expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
      { path, label: 'Узел check · ' + label },
    ]);
  }
});

it('@D11.14.2 № 037 · ошибки замены ведут к поиску и замене', () => {
  const text = JSON.stringify({ nodes: [{ id: 'check', component: 'xf.text.replace' }] });
  for (const [key, label] of Object.entries({
    search: 'Что искать',
    replacement: 'Чем заменить',
  })) {
    const path = '/dsl/nodes/0/properties/' + key;
    expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
      { path, label: 'Узел check · ' + label },
    ]);
  }
});

it('@D11.14.3 № 037 · ошибка выражения ведёт к полю без подсказки для форматирования', () => {
  const text = JSON.stringify({ nodes: [{ id: 'check', component: 'xf.regex.match' }] });
  const path = '/dsl/nodes/0/properties/pattern';
  const { fields } = apiError({
    error: { fields: [{ path, code: 'invalid_schema', message: 'private-marker' }] },
    response: new Response(null, { status: 422 }),
  });
  expect(reportIssues(text, fields)).toMatchObject([
    { path, label: 'Узел check · Регулярное выражение', message: expect.stringContaining('RE2') },
  ]);
});

it('@D11.14.4 № 037 · ошибки групп зависят от выражения и приоритета имён', () => {
  const snapshot = (pattern: string, group_names?: string) =>
    JSON.stringify({
      nodes: [
        {
          id: 'part',
          component: 'xf.regex.extract',
          properties: { pattern, group_index: 2, group_names },
        },
      ],
    });
  const errors = ['pattern', 'group_index', 'group_names'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  const text = snapshot('(a)');
  expect(reportIssues(text, errors)).toMatchObject([
    { label: 'Узел part · Регулярное выражение', message: expect.stringContaining('RE2') },
    { label: 'Узел part · Номер группы', message: expect.stringContaining('9') },
    { label: 'Узел part · Имена групп', message: expect.stringContaining('запятую') },
  ]);
  expect(unchangedIssues(text, snapshot('(a)(b)'), errors)).toEqual([]);
  expect(unchangedIssues(text, snapshot('(a)', 'letter'), errors)).toEqual([errors[0]]);
});

it('@D11.14.5 № 037 · исправление выражения снимает ошибку ссылки на группу', () => {
  const snapshot = (pattern: string) =>
    JSON.stringify({
      nodes: [{ id: 'code', component: 'xf.regex', properties: { pattern, replacement: '\\2' } }],
    });
  const errors = ['pattern', 'replacement'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  const text = snapshot('(a)');
  expect(reportIssues(text, errors)).toMatchObject([
    { label: 'Узел code · Регулярное выражение', message: expect.stringContaining('RE2') },
    { label: 'Узел code · Чем заменить', message: expect.stringContaining('групп') },
  ]);
  expect(unchangedIssues(text, snapshot('(a)(b)'), errors)).toEqual([]);
});

it('@D11.15.1 № 037 · ошибка выбора части URL ведёт к полю узла', () => {
  const text = JSON.stringify({ nodes: [{ id: 'page', component: 'xf.url.parse' }] });
  const path = '/dsl/nodes/0/properties/kind';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел page · Часть URL' },
  ]);
});

it('@D11.15.2 № 037 · ошибки сравнения ведут к соответствующим полям', () => {
  const text = JSON.stringify({ nodes: [{ id: 'score', component: 'xf.text.similarity' }] });
  for (const [key, label] of Object.entries({
    left_column: 'Левое поле',
    right_column: 'Правое поле',
    algorithm: 'Алгоритм',
    output_column: 'Имя результата',
  })) {
    const path = '/dsl/nodes/0/properties/' + key;
    expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
      { path, label: 'Узел score · ' + label },
    ]);
  }
});

it('@D11.15.3 № 037 · ошибка режима Base64 ведёт к списку режимов', () => {
  const text = JSON.stringify({ nodes: [{ id: 'body', component: 'xf.text.base64' }] });
  const path = '/dsl/nodes/0/properties/mode';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел body · Режим' },
  ]);
});

it('@D11.15.4 № 037 · ошибки дополнения строки ведут к полям формы', () => {
  const text = JSON.stringify({ nodes: [{ id: 'pad', component: 'xf.text.padding' }] });
  for (const [key, label] of Object.entries({
    length: 'Длина',
    side: 'Сторона',
    fill: 'Заполнитель',
  })) {
    const path = '/dsl/nodes/0/properties/' + key;
    expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
      { path, label: 'Узел pad · ' + label },
    ]);
  }
});

it('@D11.15.6 № 037 · ошибка count ведёт к числу повторов', () => {
  const text = JSON.stringify({ nodes: [{ id: 'repeat', component: 'xf.text.repeat' }] });
  const path = '/dsl/nodes/0/properties/count';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    {
      path,
      label: 'Узел repeat · Число повторов',
      message: 'Введите целое число от 0 до 1 048 576.',
    },
  ]);
});

it('@D11.15.9 № 037 · ошибки разделителя, имён и удаления исходного поля', () => {
  const text = JSON.stringify({ nodes: [{ id: 'parts', component: 'xf.text.tocolumns' }] });
  const errors = ['delimiter', 'output_columns', 'drop_source'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(text, errors)).toMatchObject([
    { label: 'Узел parts · Разделитель', message: expect.stringContaining('1024') },
    { label: 'Узел parts · Имена полей', message: expect.stringContaining('запятую') },
    { label: 'Узел parts · Удалить исходное поле' },
  ]);
});

it.each(['xf.dt.parse', 'xf.dt.format'])(
  '@D11.16.1 @D11.16.2 № 037 · ошибка формата %s ведёт к выбору образца даты',
  (component) => {
    const text = JSON.stringify({ nodes: [{ id: 'day', component }] });
    const path = '/dsl/nodes/0/properties/format';
    expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
      { path, label: 'Узел day · Формат' },
    ]);
  },
);

it('@D11.16.3 № 037 · ошибка unit ведёт к выбору части даты', () => {
  const text = JSON.stringify({ nodes: [{ id: 'part', component: 'xf.dt.extract' }] });
  const path = '/dsl/nodes/0/properties/unit';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел part · Часть даты' },
  ]);
});

it('@D11.16.4 № 037 · ошибки разности дат ведут к полям и единице времени', () => {
  const text = JSON.stringify({ nodes: [{ id: 'diff', component: 'xf.dt.diff' }] });
  for (const [key, label] of Object.entries({
    start_column: 'Начальное поле',
    end_column: 'Конечное поле',
    unit: 'Единица времени',
  })) {
    const path = '/dsl/nodes/0/properties/' + key;
    expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
      { path, label: 'Узел diff · ' + label },
    ]);
  }
});

it('@D11.16.5 № 037 · ошибки сдвига даты ведут к количеству и единице времени', () => {
  const text = JSON.stringify({ nodes: [{ id: 'shift', component: 'xf.dt.add' }] });
  for (const [key, label] of Object.entries({ amount: 'Количество', unit: 'Единица времени' })) {
    const path = '/dsl/nodes/0/properties/' + key;
    expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
      { path, label: 'Узел shift · ' + label },
    ]);
  }
});

it('@D11.16.6 № 037 · ошибка unit ведёт к выбору периода', () => {
  const text = JSON.stringify({ nodes: [{ id: 'monday', component: 'xf.dt.trunc' }] });
  const path = '/dsl/nodes/0/properties/unit';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел monday · Период' },
  ]);
});

it('@D11.16.7 № 037 · ошибка зоны ведёт к полю часового пояса', () => {
  const text = JSON.stringify({ nodes: [{ id: 'local', component: 'xf.dt.tz' }] });
  const path = '/dsl/nodes/0/properties/timezone';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел local · Часовой пояс' },
  ]);
});

it('@D11.16.8 № 037 · ошибки размера интервала и единицы времени', () => {
  const text = JSON.stringify({ nodes: [{ id: 'bin', component: 'xf.dt.bin' }] });
  const errors = ['count', 'unit'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(text, errors)).toMatchObject([
    { label: 'Узел bin · Размер интервала', message: 'Введите целое число от 1 до 100 000 000.' },
    { label: 'Узел bin · Единица времени' },
  ]);
});

it('@D11.16.10 № 037 · ошибка mode ведёт к выбору направления', () => {
  const text = JSON.stringify({ nodes: [{ id: 'epoch', component: 'xf.dt.epoch' }] });
  const path = '/dsl/nodes/0/properties/mode';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел epoch · Направление' },
  ]);
});

it('@D11.17.1 № 037 · ошибка decimals ведёт к точности округления', () => {
  const text = JSON.stringify({ nodes: [{ id: 'round', component: 'xf.num.round' }] });
  const path = '/dsl/nodes/0/properties/decimals';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел round · Точность' },
  ]);
});

it('@D11.17.2 № 037 · ошибки остатка от деления ведут к настройкам узла', () => {
  const text = JSON.stringify({ nodes: [{ id: 'mod', component: 'xf.num.mod' }] });
  const errors = ['divisor', 'on_precision_loss'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(text, errors)).toMatchObject([
    { label: 'Узел mod · Делитель' },
    { label: 'Узел mod · При нехватке точности' },
  ]);
});

it.each(['xf.num.abs', 'xf.num.sqrt'])(
  '@D11.17.3 @D11.17.6 № 037 · ошибки %s ведут к таблице и полю',
  (component) => {
    const text = JSON.stringify({ nodes: [{ id: 'value', component }] });
    const errors = ['table', 'column'].map((key) => ({
      path: '/dsl/nodes/0/properties/' + key,
      code: 'invalid_schema',
    }));
    expect(reportIssues(text, errors)).toMatchObject([
      { path: errors[0]!.path, label: 'Узел value · Таблица' },
      { path: errors[1]!.path, label: 'Узел value · Поле' },
    ]);
  },
);

it('@D11.17.4 № 037 · ошибка основания ведёт к настройке логарифма', () => {
  const text = JSON.stringify({ nodes: [{ id: 'log', component: 'xf.num.log' }] });
  const path = '/dsl/nodes/0/properties/base';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел log · Основание' },
  ]);
});

it('@D11.17.5 № 037 · ошибка показателя ведёт к настройке степени', () => {
  const text = JSON.stringify({ nodes: [{ id: 'power', component: 'xf.num.power' }] });
  const path = '/dsl/nodes/0/properties/exponent';
  expect(reportIssues(text, [{ path, code: 'invalid_schema' }])).toMatchObject([
    { path, label: 'Узел power · Показатель степени' },
  ]);
});

it('@D11.17.7 № 037 · ошибки разбиения ведут к настройкам границ и подписей', () => {
  const text = JSON.stringify({ nodes: [{ id: 'age', component: 'xf.num.bucketize' }] });
  const errors = ['low', 'high', 'buckets', 'bounds', 'labels'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
  }));
  expect(reportIssues(text, errors)).toMatchObject(
    ['Нижняя граница', 'Верхняя граница', 'Число интервалов', 'Пороги', 'Подписи'].map(
      (title, i) => ({ path: errors[i]!.path, label: 'Узел age · ' + title }),
    ),
  );
});
