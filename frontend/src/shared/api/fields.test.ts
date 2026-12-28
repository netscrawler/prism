import { expect, it } from 'vitest';
import { apiError, remainingFailure } from './errors';
import { fieldLabel, fieldReason } from './fields';

it('@G01 № 053 связывает ошибки со снимком без вывода пути и серверного текста', () => {
  const fields = [
    {
      path: '/dsl/nodes/1/properties/script',
      code: 'lua_compile',
      message: 'Ошибка синтаксиса Lua, строка 2. Проверьте код.',
    },
    { path: '/parameters/0/pattern', code: 'param_pattern' },
    { path: '/SECRET', code: 'SECRET', message: 'SELECT SECRET' },
  ];
  const failure = apiError({ response: new Response(null, { status: 422 }), error: { fields } });
  const labels = failure.fields.map((f) =>
    fieldLabel(f, [{ id: 'xf_sql' }, { id: 'xf_lua' }], [{ name: 'region' }]),
  );
  expect(labels).toEqual(['Узел xf_lua · Код Lua', 'Параметр region · Шаблон RE2', 'Документ']);
  expect(failure.fields[0]?.message).toContain('строка 2');
  expect(failure.fields[1]?.message).toContain('RE2');
  expect(failure.fields[2]).toMatchObject({
    ...fields[2],
    message: 'Проверьте значение и повторите проверку.',
  });
});

it('@G01 № 053 исправление адресата сохраняет ошибку копии', () => {
  const fields = ['dest', 'copy'].map((key) => ({ path: '/email/' + key, code: 'invalid' }));
  const failure = apiError({ error: { fields }, response: new Response(null, { status: 422 }) });
  const input = { dest: 'a', copy: 'b' };
  const rest = remainingFailure(failure, input, { ...input, dest: 'c' });
  expect(rest?.fields).toEqual([failure.fields[1]]);
  expect(remainingFailure(rest, input, { ...input, copy: 'd' })).toBeUndefined();
});

it('@G01 отличает параметр days от срока хранения и сохраняет координаты без текста запроса', () => {
  const fields = [
    { path: '/params/days', code: 'param_type' },
    { path: '/nodes/1/properties/sql', code: 'invalid', message: 'line 2:3 SECRET' },
  ];
  const { fields: issues } = apiError({
    response: new Response(null, { status: 422 }),
    error: { fields },
  });
  expect(fieldLabel(fields[0]!, [], [{ name: 'days', title: 'Длительность' }])).toBe(
    'Параметр Длительность',
  );
  expect(issues[0]?.message).toContain('тип значения');
  expect(issues[1]?.message).toBe('Ошибка синтаксиса SQL, строка 2, столбец 3. Проверьте код.');
});

it('@D11.01.2 указывает пару с ошибкой и не меняет подпись периода', () => {
  const nodes = [{ id: 'orders' }];
  const mapping = '/dsl/nodes/0/properties/mapping/';
  expect(fieldLabel({ path: mapping + '1/to' }, nodes)).toBe('Узел orders · Новое имя 2');
  expect(fieldLabel({ path: mapping + '0/from' }, nodes)).toBe('Узел orders · Исходное имя 1');
  expect(fieldLabel({ path: '/period/from' })).toBe('Документ');
});

it('@D11.02.1 указывает номер правила и ошибочную настройку смены типа', () => {
  const path = '/dsl/nodes/0/properties/casts/1/rounding';
  expect(fieldLabel({ path }, [{ id: 'cast' }])).toBe('Узел cast · Округление 2');
});

it('@D11.02.2 различает вложенные части выражения и позиции подстановок', () => {
  const label = (path: string) =>
    fieldLabel({ path: '/dsl/nodes/0/properties/' + path }, [{ id: 'calc' }]);
  expect(label('expression/left/right/column')).toBe('Узел calc · Поле 1.2');
  expect(label('values/1/value')).toBe('Узел calc · Константа 2');
});

it('@D11.02.2 объясняет ошибки конструктора без перехода к JSON', () => {
  const fields = ['values', 'expression/right/op'].map((key) => ({
    path: '/dsl/nodes/0/properties/' + key,
    code: 'invalid_schema',
    message: 'SECRET',
  }));
  const failure = apiError({ error: { fields }, response: new Response(null, { status: 422 }) });
  expect(fieldLabel(fields[0]!, [{ id: 'fill' }])).toBe('Узел fill · Значения для подстановки');
  expect(failure.fields.map((f) => f.message)).toEqual([
    'Укажите от 1 до 32 значений.',
    'Выберите поле, константу или операцию.',
  ]);
});

it('@D11.02.3 указывает сторону сравнения и оператор', () => {
  for (const [key, label] of Object.entries({
    left: 'Левое поле',
    right: 'Правое поле',
    op: 'Сравнение',
  })) {
    expect(fieldLabel({ path: '/dsl/nodes/0/properties/' + key }, [{ id: 'compare' }])).toBe(
      'Узел compare · ' + label,
    );
  }
});

it('@D11.03.1 указывает номер условия и значения фильтра', () => {
  const path = '/dsl/nodes/0/properties/conditions/1/';
  for (const [key, label] of Object.entries({
    column: 'Поле 2',
    op: 'Оператор 2',
    'values/0': 'Значение 2.1',
  })) {
    expect(fieldLabel({ path: path + key }, [{ id: 'filtered' }])).toBe('Узел filtered · ' + label);
  }
});

it('@D11.03.2 № 037 · различает ошибки ключей и порядка выбора', () => {
  const label = (name: string) =>
    fieldLabel({ path: '/dsl/nodes/0/properties/' + name }, [{ id: 'unique' }]);
  expect(label('columns/0')).toBe('Узел unique · Ключевое поле 1');
  expect(label('order_by/1')).toBe('Узел unique · Поле порядка 2');
  expect(label('order_by')).toBe('Узел unique · Порядок выбора');
  expect(
    fieldReason({ path: '/nodes/0/properties/order_by', code: 'invalid_schema' }, undefined),
  ).toBe('Укажите порядок выбора списком полей и добавьте хотя бы одно ключевое поле.');
});

it('@D11.03.3 № 037 · указывает номер ключа и свойство сортировки', () => {
  const label = (name: string) =>
    fieldLabel({ path: '/dsl/nodes/0/properties/' + name }, [
      { id: 'ordered', component: 'xf.topn' },
    ]);
  expect(label('count')).toBe('Узел ordered · Количество строк');
  expect(label('order_by')).toBe('Узел ordered · Ключи сортировки');
  expect(label('order_by/1/column')).toBe('Узел ordered · Поле сортировки 2');
  expect(label('order_by/0/direction')).toBe('Узел ordered · Направление 1');
  expect(label('order_by/0/nulls')).toBe('Узел ordered · Положение NULL 1');
  const reason = (key: string) =>
    fieldReason(
      { path: '/dsl/nodes/0/properties/order_by/0/' + key, code: 'invalid_schema' },
      undefined,
    );
  expect(reason('direction')).toBe('Выберите направление сортировки.');
  expect(reason('nulls')).toBe('Выберите положение NULL.');
});

it.each([
  ['aggregations', 'Добавьте хотя бы один показатель.'],
  ['aggregations/0/func', 'Выберите функцию.'],
  ['group_by', 'Укажите ключи группировки списком полей.'],
  ['group_by/0', 'Укажите имя поля.'],
])('@D11.04 № 037 · исправление %s в форме группировки', (key, reason) => {
  expect(
    fieldReason({ path: '/dsl/nodes/0/properties/' + key, code: 'invalid_schema' }, undefined),
  ).toBe(reason);
});

it('@D11.05 № 037 · указывает сторону и номер пары в ошибках соединения', () => {
  const label = (name: string) =>
    fieldLabel({ path: '/dsl/nodes/0/properties/' + name }, [{ id: 'join' }]);
  expect(label('left_table')).toBe('Узел join · Левая таблица');
  expect(label('right_table')).toBe('Узел join · Правая таблица');
  expect(label('keys/0/left')).toBe('Узел join · Левое поле 1');
  expect(label('keys/1/right')).toBe('Узел join · Правое поле 2');
  expect(label('join_type')).toBe('Узел join · Вид соединения');
  expect(fieldReason({ path: '/nodes/0/properties/keys', code: 'invalid_schema' }, undefined)).toBe(
    'Добавьте хотя бы одну пару полей.',
  );
});

it('@D11.08.2 № 037 · различает режимы ключа и фильтра и называет позицию поля', () => {
  const nodes = [
    { id: 'key', component: 'xf.surrogatekey' },
    { id: 'filter', component: 'xf.filter' },
  ];
  const label = (path: string) => fieldLabel({ path: '/dsl/nodes/' + path }, nodes);
  expect(label('0/properties/mode')).toBe('Узел key · Тип ключа');
  expect(label('0/properties/fields/1')).toBe('Узел key · Поле 2');
  expect(label('1/properties/mode')).toBe('Узел filter · Оставить строки');
});

it('@D11.09.1 № 037 · ошибка зерна выборки указывает поле и диапазон', () => {
  const field = { path: '/dsl/nodes/0/properties/seed', code: 'invalid_schema' };
  expect(fieldLabel(field, [{ id: 'picked', component: 'xf.sample' }])).toBe(
    'Узел picked · Зерно выборки',
  );
  expect(fieldReason(field, undefined)).toBe('Введите целое число от 0 до 2 147 483 647.');
});
