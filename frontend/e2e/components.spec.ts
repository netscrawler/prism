import { analysis, editLua, mockLuaAnalysis } from './lua-fixture';
import { accountAction, accountLink } from './account-menu';
import { mock } from './graph-fixture';
import { openEditor, contracts, schema, catalog } from './contracts';
import { expect, test, type Page } from '@playwright/test';

test.beforeEach(mockLuaAnalysis);

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const setOperation = { tables: ['orders', 'archive'], match_by: 'name' };
const crossJoin = {
  left_table: 'orders',
  right_table: 'clients',
};
const join = {
  ...crossJoin,
  keys: [{ left: 'client', right: 'id' }],
};
const group = {
  table: 'orders',
  group_by: ['id'],
  aggregations: [{ func: 'count', output: 'rows' }],
};
const aggregate = { table: 'orders', column: 'amount', func: 'sum', output_column: 'total' };
const position = { table: 'orders', order_by: [{ column: 'id' }], output_column: 'pos' };
const edge = { ...position, column: 'amount' };
const examples: Record<string, Record<string, unknown>> = {
  'src.appmetrica': { card_uuid: 'period' },
  'src.jira': { card_uuid: 'JQL' },
  'src.metabase': { card_uuid: 'abc' },
  'src.grafana_alerts': { query: 'rules' },
  'src.postgres': { query: 'select 1' },
  'src.prometheus': { query: 'up' },
  'src.zabbix': { query: '{}' },
  'src.http': { card_uuid: 'https://example.test/items', options: { format: 'csv' } },
  'xf.sql': { sql: 'select 1' },
  'xf.lua': { script: 'return {}', outputs: [{ name: 'first' }, { name: 'second' }] },
  'xf.project': { table: 'orders', fields: ['paid'] },
  'xf.dropcol': { table: 'orders', fields: ['id'] },
  'xf.reorder': { table: 'orders', fields: ['paid', 'id'] },
  'xf.addcol': {
    table: 'orders',
    column: 'total',
    target_type: 'decimal',
    expression: { column: 'amount' },
  },
  'xf.coalesce': {
    table: 'orders',
    column: 'filled',
    target_type: 'string',
    values: [{ column: 'name' }],
  },
  'xf.groupby': group,
  'xf.rollup': group,
  'xf.cube': group,
  'xf.rownum': position,
  'xf.rank': position,
  'xf.denserank': position,
  'xf.ntile': { ...position, buckets: 2 },
  'xf.first': edge,
  'xf.last': edge,
  'xf.lead': { ...edge, offset: 1 },
  'xf.lag': { ...edge, offset: 0 },
  'xf.split': { table: 'orders', column: 'tags', separator: '|', output_column: 'parts' },
  'xf.regex': { table: 'orders', column: 'tags', pattern: '(A)', replacement: '\\1!' },
  'xf.regex.extract': {
    table: 'orders',
    column: 'tags',
    pattern: '^([A-Z])-([0-9]+)',
    group_names: 'kind, num',
  },
  'xf.regex.match': { table: 'orders', column: 'tags', pattern: '^A[0-9]+' },
  'xf.text.replace': { table: 'orders', column: 'tags', search: ' . ', replacement: '-' },
  'xf.text.match': { table: 'orders', column: 'tags', needle: ' . ', mode: 'starts_with' },
  'xf.text.similarity': { table: 'orders', left_column: 'a', right_column: 'b' },
  'xf.text.base64': { table: 'orders', column: 'body', mode: 'decode' },
  'xf.text.padding': { table: 'orders', column: 'id', length: 5, side: 'right', fill: '0' },
  'xf.url.parse': { table: 'orders', column: 'tags', kind: 'path' },
  'xf.hash': { table: 'orders', column: 'tags', algorithm: 'sha1' },
  'xf.format': { table: 'orders', column: 'tags', pattern: '[%s]' },
  'xf.concat': { table: 'orders', column: 'tags', suffix: ' ! ' },
  'xf.text.reverse': { table: 'orders', column: 'tags' },
  'xf.dt.parse': { table: 'orders', column: 'tags', format: '%d.%m.%Y' },
  'xf.num.round': { table: 'orders', column: 'amount', decimals: -2 },
  'xf.num.mod': { table: 'orders', column: 'amount', divisor: '-2.5' },
  'xf.num.abs': { table: 'orders', column: 'amount' },
  'xf.num.sqrt': { table: 'orders', column: 'amount' },
  'xf.num.bucketize': { table: 'orders', column: 'amount', buckets: 4 },
  'xf.num.power': { table: 'orders', column: 'amount', exponent: -0.5 },
  'xf.num.log': { table: 'orders', column: 'amount', base: 0.5 },
  'xf.dt.epoch': { table: 'orders', column: 'sold', mode: 'to' },
  'xf.dt.bin': { table: 'orders', column: 'sold', count: 7, unit: 'hour' },
  'xf.dt.tz': { table: 'orders', column: 'sold', timezone: 'America/New_York' },
  'xf.dt.trunc': { table: 'orders', column: 'created', unit: 'week' },
  'xf.dt.add': { table: 'orders', column: 'created', amount: -1, unit: 'week' },
  'xf.dt.diff': { table: 'orders', start_column: 'opened', end_column: 'closed', unit: 'minute' },
  'xf.dt.extract': { table: 'orders', column: 'tags', unit: 'week' },
  'xf.dt.format': { table: 'orders', column: 'tags', format: '%d.%m.%Y' },
  'xf.text.slug': { table: 'orders', column: 'tags' },
  'xf.text.strip_html': { table: 'orders', column: 'tags' },
  'xf.text.tocolumns': { table: 'orders', column: 'tags', delimiter: '|', output_columns: 'a, b' },
  'xf.text.repeat': { table: 'orders', column: 'tags', count: 0 },
  'xf.trim': { table: 'orders', column: 'tags' },
  'xf.case': { table: 'orders', column: 'tags', mode: 'title' },
  'xf.length': { table: 'orders', column: 'tags', unit: 'bytes' },
  'xf.substring': { table: 'orders', column: 'tags', start: 5, length: -2 },
  'xf.sessionize': { table: 'orders', time_column: 'ts', gap: 30 },
  'xf.aggwin': aggregate,
  'xf.approx.quantile': {
    table: 'orders',
    column: 'amount',
    quantile: 0.5,
    output_column: 'median',
  },
  'xf.cumulative': { ...aggregate, order_by: [{ column: 'id' }] },
  'xf.map': {
    main_table: 'orders',
    lookups: [{ table: 'clients', keys: join.keys }],
    fields: [{ table: 'clients', field: 'id', name: 'client_id' }],
  },
  'xf.join': { ...join, join_type: 'inner' },
  'xf.join.cross': crossJoin,
  'xf.lookup': join,
  'xf.semi': join,
  'xf.anti': join,
  'xf.union': setOperation,
  'xf.unionall': setOperation,
  'xf.intersect': setOperation,
  'xf.except': setOperation,
  'xf.count': { table: 'orders' },
  'xf.surrogatekey': { table: 'orders', fields: ['id'], column: 'surrogate_key' },
  'xf.uuid': { table: 'orders', column: 'row_id' },
  'xf.dt.now': { table: 'orders', column: 'loaded_at' },
  'xf.sort': { table: 'orders', order_by: [{ column: 'amount' }] },
  'xf.fill_forward': { table: 'orders', column: 'amount', order_by: [{ column: 'id' }] },
  'xf.fill_backward': { table: 'orders', column: 'amount', order_by: [{ column: 'id' }] },
  'xf.fill_constant': { table: 'orders', column: 'amount', value: '0' },
  'xf.rank.filter': {
    table: 'orders',
    count: 2,
    group_by: ['region'],
    order_by: [{ column: 'amount' }],
  },
  'xf.topn': { table: 'orders', count: 10 },
  'xf.skip': { table: 'orders', count: 0 },
  'xf.sample': { table: 'orders', count: 2, seed: 42 },
  'xf.distinct': { table: 'orders', columns: ['id'], order_by: ['amount'] },
  'xf.filter': { table: 'orders', conditions: [{ column: 'amount', op: 'gt', values: ['2'] }] },
  'xf.compare': { table: 'orders', left: 'amount', op: 'gt', right: 'limit', column: 'over' },
  'xf.cast': { table: 'orders', casts: [{ column: 'id', target_type: 'int64' }] },
  'xf.rename': { table: 'orders', mapping: [{ from: 'id', to: 'order_id' }] },
  'qa.assert': { sql: 'select true ok', on_fail: 'warn' },
  'snk.report': { title: 'Итоги', formats: ['pdf'] },
};
async function open(page: Page, nodes: unknown[], role = 'editor') {
  await contracts(page);
  await page.route('**/api/v1/secrets?*', (r) =>
    r.fulfill({
      json: {
        total: 2,
        items: [
          { name: 'orders', host: 'example.test' },
          { name: 'other', host: 'other.test' },
        ],
      },
    }),
  );
  await openEditor(page, nodes, false, {}, role);
  await button(page, 'Схема').click();
}
test('@D06 № 125, 126 имя таблицы Lua перед столбцами, дубль в форме и JSON', async ({ page }) => {
  const columns = [{ name: 'value', type: 'integer' }];
  const outputs = [
    { name: 'summary', columns },
    { name: 'details', columns },
  ];
  const nodes = [
    { id: 'data', component: 'src.http', properties: examples['src.http'] },
    {
      id: 'lua',
      component: 'xf.lua',
      inputs: ['data'],
      properties: { script: 'return {}', outputs },
    },
    { id: 'sql', component: 'xf.sql', properties: examples['xf.sql'] },
  ];
  let requests = 0;
  await page.route('**/reports/42/validate', (r) => {
    requests++;
    return r.fulfill({ json: { valid: true, fields: [] } });
  });
  await open(page, nodes);
  await button(page, 'Выбрать lua').click();
  const names = page.getByLabel('Имя таблицы', { exact: true });
  const second = names.nth(1);
  for (const index of [0, 1]) {
    await names.nth(index).focus();
    do {
      await page.keyboard.press('Tab');
    } while (await page.locator('button:focus').count());
    await expect(page.getByLabel('Имя столбца', { exact: true }).nth(index)).toBeFocused();
  }
  const input = page.getByLabel('Добавить вход', { exact: true });
  const issue = page.locator('ol button').filter({ hasText: /lua.*summary/ });
  for (const viaJson of [false, true]) {
    if (viaJson) {
      await button(page, 'JSON').click();
      const json = page.getByLabel('JSON отчёта');
      await json.fill((await json.inputValue()).replace('"details"', '"summary"'));
      await button(page, 'Применить').click();
    } else {
      await second.fill('summary');
      await expect(page.getByText('Таблица 2 · summary', { exact: true })).toBeVisible();
      await button(page, 'Выбрать sql').click();
      await expect(input.locator('option[value=lua]')).toHaveCount(0);
    }
    await button(page, 'Проверить').click();
    await issue.press('Enter');
    await expect(second).toBeFocused();
    await expect(second).toHaveAttribute('aria-invalid', 'true');
    await expect(names.first()).toHaveAttribute('aria-invalid', 'false');
    expect(requests).toBe(0);
    await second.fill('details');
    await expect(issue).toHaveCount(0);
    await expect(page.getByText('Таблица 2 · details', { exact: true })).toBeVisible();
  }
  await button(page, 'Выбрать sql').click();
  await input.selectOption('lua');
  await expect(button(page, 'Удалить вход lua')).toBeVisible();
  await button(page, 'Проверить').click();
  await expect(page.getByText(/Проверка пройдена/)).toBeVisible();
  expect(requests).toBe(1);
});

test('@F21 свойства компонентов и возврат из JSON', async ({ page }) => {
  const nodes = Object.entries(examples).map(([component, properties], i) => ({
    id: 'n' + i,
    component,
    properties,
  }));
  nodes.push(
    { id: 'library', component: 'xf.lua', properties: { script_name: 'daily' } },
    { id: 'named', component: 'src.http', properties: {} },
  );
  await open(page, nodes);
  for (const node of nodes) {
    await button(page, 'Выбрать ' + node.id).click();
    await expect(page.getByRole('region', { name: 'Свойства компонента' })).toBeVisible();
  }
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes).toEqual(nodes);
  await button(page, 'Схема').click();
  await button(page, 'Выбрать n9').click();
  await expect(page.locator('input[value=second]')).toBeVisible();
});
test('@F21 неизвестное свойство защищено', async ({ page }) => {
  await open(page, [{ id: 'src', component: 'xf.sql', properties: { future: true } }]);
  await expect(button(page, 'Удалить узел')).toBeDisabled();
  const issue = page.getByRole('alert').filter({ hasText: 'Узел src' });
  await expect(issue).toContainText('JSON');
  await expect(issue).not.toContainText('xf.sql/properties/future');
});

test('@F21 @R03 @D11.12.1 @D11.12.2 @D11.13.1 @D11.13.2 @D11.13.3 @D11.13.4 @D11.14.1 @D11.14.2 @D11.14.3 @D11.14.4 @D11.14.5 @D11.15.1 @D11.15.2 @D11.15.3 @D11.15.4 @D11.15.6 @D11.15.9 @D11.16.1 @D11.16.2 @D11.16.3 @D11.16.4 @D11.16.5 @D11.16.6 @D11.16.7 @D11.16.8 @D11.16.9 @D11.16.10 @D11.17.1 @D11.17.2 @D11.17.3 @D11.17.4 @D11.17.5 @D11.17.6 @D11.17.7 № 037 создание из каталога, доступность полей всех компонентов', async ({
  page,
}) => {
  await contracts(page);
  const connections = catalog.flatMap((c) =>
    c.connection.kinds.map((kind) => ({ kind, name: 'test-' + kind })),
  );
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections,
        http_secrets: {},
        secrets: [],
        scripts: ['daily'],
        script_actions: { daily: { view: true, use: true, edit: false, manage: false } },
        export_formats: ['text', 'csv', 'html', 'png', 'pdf', 'xlsx'],
      },
    }),
  );
  await page.route('**/api/v1/datasets?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await openEditor(page, []);
  await button(page, 'Схема').click();
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const common = ['Подключение', 'Выходная таблица', 'Имя параметра'];
  for (const component of catalog) {
    await button(page, 'Добавить').click();
    const kind = component.kind === 'source' && component.connection.kinds[0];
    if (kind) {
      await button(page, 'Добавить test-' + kind + ' · ' + kind + ' · Личное').click();
      await expect(field('Подключение')).toHaveValue('test-' + kind);
    } else await button(page, 'Добавить ' + component.name).click();
    const form = page.getByRole('region', { name: 'Свойства компонента' });
    const tables = ['Таблица 1', 'Таблица 2', 'Выходная таблица'];
    const fill = ['Входная таблица', 'Заполняемое поле', 'Поле сортировки 1', 'Выходная таблица'];
    const aggregateFields = ['Входная таблица', 'Поле', 'Имя результата', 'Выходная таблица'];
    const windowFields = [
      'Входная таблица',
      'Имя результата',
      'Выходная таблица',
      'Поле сортировки 1',
    ];
    const sides = ['Левая таблица', 'Правая таблица', 'Выходная таблица'];
    const expected: Record<string, string[]> = {
      'src.http': [
        'Способ подключения',
        'Секрет',
        'Запрос',
        'Авторизация',
        'Имя заголовка',
        'Разделитель',
        'Формат',
        'Корневой элемент',
        'Лист',
        'Тайм-аут, с',
      ],
      'src.postgres': ['SQL'],
      'src.dataset': ['Выходная таблица'],
      'xf.sql': ['SQL', 'Выходная таблица'],
      'xf.lua': ['Режим Lua', 'Lua'],
      'xf.project': ['Входная таблица', 'Выходная таблица'],
      'xf.dropcol': ['Входная таблица', 'Выходная таблица'],
      'xf.reorder': ['Входная таблица', 'Выходная таблица'],
      'xf.addcol': ['Входная таблица', 'Новое поле', 'Выражение', 'Выходная таблица'],
      'xf.coalesce': ['Входная таблица', 'Новое поле', 'Выходная таблица'],
      'xf.groupby': ['Входная таблица', 'Выходная таблица'],
      'xf.rollup': ['Входная таблица', 'Выходная таблица'],
      'xf.cube': ['Входная таблица', 'Выходная таблица'],
      'xf.rownum': windowFields,
      'xf.rank': windowFields,
      'xf.denserank': windowFields,
      'xf.ntile': [...windowFields, 'Число частей'],
      'xf.first': [...windowFields, 'Поле'],
      'xf.last': [...windowFields, 'Поле'],
      'xf.lead': [...windowFields, 'Поле', 'Смещение'],
      'xf.lag': [...windowFields, 'Поле', 'Смещение'],
      'xf.split': ['Входная таблица', 'Поле', 'Разделитель', 'Имя результата'],
      'xf.regex': [...aggregateFields, 'Регулярное выражение', 'Чем заменить'],
      'xf.regex.extract': [
        ...aggregateFields,
        'Регулярное выражение',
        'Номер группы',
        'Имена групп',
      ],
      'xf.regex.match': [...aggregateFields, 'Регулярное выражение'],
      'xf.text.replace': [...aggregateFields, 'Что искать', 'Чем заменить'],
      'xf.text.match': [...aggregateFields, 'Что искать'],
      'xf.text.similarity': [
        'Входная таблица',
        'Левое поле',
        'Правое поле',
        'Имя результата',
        'Выходная таблица',
      ],
      'xf.text.base64': aggregateFields,
      'xf.text.padding': [...aggregateFields, 'Длина', 'Заполнитель'],
      'xf.url.parse': aggregateFields,
      'xf.hash': aggregateFields,
      'xf.format': [...aggregateFields, 'Шаблон'],
      'xf.concat': [...aggregateFields, 'Суффикс'],
      'xf.text.reverse': aggregateFields,
      'xf.dt.parse': aggregateFields,
      'xf.dt.format': aggregateFields,
      'xf.num.round': [...aggregateFields, 'Точность'],
      'xf.num.mod': [...aggregateFields, 'Делитель'],
      'xf.num.abs': aggregateFields,
      'xf.num.sqrt': aggregateFields,
      'xf.num.bucketize': [
        ...aggregateFields,
        'Нижняя граница',
        'Верхняя граница',
        'Число интервалов',
      ],
      'xf.num.power': [...aggregateFields, 'Показатель степени'],
      'xf.num.log': [...aggregateFields, 'Основание'],
      'xf.dt.epoch': aggregateFields,
      'xf.dt.extract': aggregateFields,
      'xf.dt.trunc': aggregateFields,
      'xf.dt.bin': [...aggregateFields, 'Размер интервала'],
      'xf.dt.tz': [...aggregateFields, 'Часовой пояс'],
      'xf.dt.add': [...aggregateFields, 'Количество'],
      'xf.dt.diff': [
        'Входная таблица',
        'Начальное поле',
        'Конечное поле',
        'Имя результата',
        'Выходная таблица',
      ],
      'xf.text.slug': aggregateFields,
      'xf.text.strip_html': aggregateFields,
      'xf.text.tocolumns': [
        'Входная таблица',
        'Поле',
        'Разделитель',
        'Имена полей',
        'Удалить исходное поле',
        'Выходная таблица',
      ],
      'xf.text.repeat': [...aggregateFields, 'Число повторов'],
      'xf.trim': aggregateFields,
      'xf.case': aggregateFields,
      'xf.length': aggregateFields,
      'xf.substring': [...aggregateFields, 'Начальная позиция', 'Длина'],
      'xf.sessionize': [
        'Входная таблица',
        'Время события',
        'Порог паузы',
        'Поле номера сессии',
        'Нумеровать события в сессии',
        'Поле номера события',
        'Выходная таблица',
      ],
      'xf.aggwin': aggregateFields,
      'xf.approx.quantile': [...aggregateFields, 'Уровень квантиля'],
      'xf.cumulative': [...aggregateFields, 'Поле сортировки 1'],
      'xf.map': ['Основная таблица', 'Выходная таблица'],
      'xf.join': sides,
      'xf.join.cross': sides,
      'xf.lookup': sides,
      'xf.semi': sides,
      'xf.anti': sides,
      'xf.union': tables,
      'xf.unionall': tables,
      'xf.intersect': tables,
      'xf.except': tables,
      'xf.count': ['Входная таблица', 'Выходная таблица'],
      'xf.surrogatekey': ['Входная таблица', 'Новое поле', 'Выходная таблица'],
      'xf.uuid': ['Входная таблица', 'Новое поле', 'Выходная таблица'],
      'xf.dt.now': ['Входная таблица', 'Новое поле', 'Выходная таблица'],
      'xf.sort': ['Входная таблица', 'Выходная таблица'],
      'xf.fill_forward': fill,
      'xf.fill_backward': fill,
      'xf.fill_constant': ['Входная таблица', 'Заполняемое поле', 'Константа', 'Выходная таблица'],
      'xf.rank.filter': [
        'Входная таблица',
        'Количество строк',
        'Поле сортировки 1',
        'Выходная таблица',
      ],
      'xf.topn': ['Входная таблица', 'Количество строк', 'Выходная таблица'],
      'xf.skip': ['Входная таблица', 'Количество строк', 'Выходная таблица'],
      'xf.sample': ['Входная таблица', 'Количество строк', 'Зерно выборки', 'Выходная таблица'],
      'xf.distinct': ['Входная таблица', 'Выходная таблица'],
      'xf.filter': ['Входная таблица', 'Выходная таблица'],
      'xf.compare': [
        'Входная таблица',
        'Левое поле',
        'Правое поле',
        'Новое поле',
        'Выходная таблица',
      ],
      'xf.cast': ['Входная таблица', 'Выходная таблица'],
      'xf.rename': ['Входная таблица', 'Выходная таблица'],
      'qa.assert': ['SQL', 'При нарушении'],
      'snk.report': [
        'Заголовок',
        'Имя файла без расширения',
        'CSV',
        'HTML',
        'PDF',
        'PNG',
        'TEXT',
        'XLSX',
      ],
    };
    const labels = expected[component.name] ?? [
      Object.hasOwn(examples[component.name]!, 'query') ? 'Запрос' : 'Идентификатор',
    ];
    for (const name of kind ? [...common, ...labels] : labels)
      await expect(form.getByLabel(name, { exact: true })).toBeVisible();
    if (component.name === 'src.dataset')
      await expect(form.getByRole('combobox', { name: 'Набор данных', exact: true })).toBeVisible();
    if (component.name === 'xf.case')
      await expect(form.getByRole('combobox', { name: 'Регистр', exact: true })).toHaveValue(
        'upper',
      );
    if (component.name === 'xf.text.match')
      await expect(form.getByRole('combobox', { name: 'Где искать', exact: true })).toHaveValue(
        'contains',
      );
    if (component.name === 'xf.text.repeat') await expect(field('Число повторов')).toHaveValue('2');
    if (component.name === 'xf.text.padding') {
      await expect(field('Длина')).toHaveValue('10');
      await expect(form.getByRole('combobox', { name: 'Сторона', exact: true })).toHaveValue(
        'left',
      );
      await expect(field('Заполнитель')).toHaveValue('');
    }
    if (component.name === 'xf.text.base64')
      await expect(form.getByRole('combobox', { name: 'Режим', exact: true })).toHaveValue(
        'encode',
      );
    if (component.name === 'xf.dt.diff' || component.name === 'xf.dt.add')
      await expect(
        form.getByRole('combobox', { name: 'Единица времени', exact: true }),
      ).toHaveValue('day');
    if (component.name === 'xf.num.bucketize')
      await expect(form.getByRole('combobox', { name: 'Разбиение', exact: true })).toHaveValue(
        'equal',
      );
    if (component.name === 'xf.num.mod')
      await expect(
        form.getByRole('combobox', { name: 'При нехватке точности', exact: true }),
      ).toHaveValue('stop');
    if (component.name === 'xf.num.round') await expect(field('Точность')).toHaveValue('0');
    if (component.name === 'xf.dt.epoch')
      await expect(form.getByRole('combobox', { name: 'Направление', exact: true })).toHaveValue(
        'to',
      );
    if (component.name === 'xf.dt.bin') {
      await expect(field('Размер интервала')).toHaveValue('5');
      await expect(
        form.getByRole('combobox', { name: 'Единица времени', exact: true }),
      ).toHaveValue('minute');
    }
    if (component.name === 'xf.dt.tz') await expect(field('Часовой пояс')).toHaveValue('');
    if (component.name === 'xf.dt.trunc')
      await expect(form.getByRole('combobox', { name: 'Период', exact: true })).toHaveValue('day');
    if (component.name === 'xf.dt.extract')
      await expect(form.getByRole('combobox', { name: 'Часть даты', exact: true })).toHaveValue(
        'day',
      );
    if (component.name === 'xf.dt.parse' || component.name === 'xf.dt.format')
      await expect(form.getByRole('combobox', { name: 'Формат', exact: true })).toHaveValue(
        '%Y-%m-%d',
      );
    if (component.name === 'xf.url.parse')
      await expect(form.getByRole('combobox', { name: 'Часть URL', exact: true })).toHaveValue(
        'host',
      );
    if (component.name === 'xf.hash' || component.name === 'xf.text.similarity')
      await expect(form.getByRole('combobox', { name: 'Алгоритм', exact: true })).toHaveValue(
        component.name === 'xf.hash' ? 'md5' : 'levenshtein',
      );
    if (component.name === 'xf.length')
      await expect(form.getByRole('combobox', { name: 'Единица длины', exact: true })).toHaveValue(
        'characters',
      );
    if (component.name === 'xf.sessionize') {
      await expect(field('Порог паузы')).toHaveValue('30');
      await expect(
        form.getByRole('combobox', { name: 'Единица времени', exact: true }),
      ).toHaveValue('minutes');
      await expect(field('Поле номера сессии')).toHaveValue('session_id');
      await expect(field('Нумеровать события в сессии')).toBeChecked();
      await expect(field('Поле номера события')).toHaveValue('session_seq');
    }
    if (component.name === 'xf.ntile') await expect(field('Число частей')).toHaveValue('4');
    if (component.name === 'xf.lead' || component.name === 'xf.lag')
      await expect(field('Смещение')).toHaveValue('1');
    if (component.name === 'xf.approx.quantile')
      await expect(field('Уровень квантиля')).toHaveValue('0.5');
    if (component.name === 'xf.aggwin' || component.name === 'xf.cumulative')
      await expect(form.getByRole('combobox', { name: 'Функция', exact: true })).toHaveValue('sum');
    if (component.name === 'xf.join')
      await expect(
        form.getByRole('combobox', { name: 'Вид соединения', exact: true }),
      ).toBeVisible();
    if (component.name === 'xf.surrogatekey') {
      await expect(field('Новое поле')).toHaveValue('surrogate_key');
      await expect(form.getByRole('combobox', { name: 'Тип ключа', exact: true })).toHaveValue(
        'hash',
      );
      await expect(form.getByText('Укажите поля ключа.')).toBeVisible();
    }
    if (component.name === 'xf.dt.now') await expect(field('Новое поле')).toHaveValue('loaded_at');
    if (component.name === 'xf.uuid') await expect(field('Новое поле')).toHaveValue('row_id');
    if (component.name === 'xf.rank.filter') {
      await expect(field('Количество строк')).toHaveValue('10');
      await expect(form.getByRole('combobox', { name: 'Направление 1', exact: true })).toHaveValue(
        'desc',
      );
      await expect(
        form.getByRole('combobox', { name: 'Положение NULL 1', exact: true }),
      ).toHaveValue('last');
      await expect(form.getByText(/Без ключей группировки/)).toBeVisible();
    }
    if (component.name === 'xf.sample') {
      await expect(field('Количество строк')).toHaveValue('100');
      await expect(field('Зерно выборки')).toHaveValue('0');
    }
    if (component.name === 'xf.topn' || component.name === 'xf.skip') {
      await expect(field('Количество строк')).toHaveValue('100');
      await expect(form.getByText(/Без ключей результат зависит/)).toBeVisible();
    }
    if (component.name === 'xf.addcol' || component.name === 'xf.coalesce')
      await expect(
        form.getByRole('combobox', { name: 'Тип результата', exact: true }),
      ).toBeVisible();
    if (['xf.cast', 'xf.addcol', 'xf.coalesce'].includes(component.name))
      await expect(form.getByRole('combobox', { name: 'При ошибке', exact: true })).toHaveValue(
        'null',
      );
    if (component.name === 'xf.lua') {
      await button(page, 'Добавить таблицу').click();
      await field('Имя таблицы').fill('sales');
      await button(page, 'Добавить столбец').click();
      await field('Имя столбца').fill('total');
      await field('Тип').selectOption('integer');
      await button(page, 'Добавить таблицу').click();
      await field('Имя таблицы').last().fill('extra');
      await button(page, 'Поднять таблицу 2').click();
      await field('Lua').fill('return {}');
      await field('Режим Lua').selectOption('script_name');
      await button(page, 'Отмена').click();
      await expect(field('Lua')).toHaveValue('return {}');
      await field('Режим Lua').selectOption('script_name');
      await button(page, 'Переключить').click();
      await field('Скрипт библиотеки').selectOption('daily');
    }
  }
  await button(page, 'JSON').click();
  const nodes = JSON.parse(await field('JSON отчёта').inputValue()).nodes;
  expect(nodes.map((n: { component: string }) => n.component)).toEqual(catalog.map((c) => c.name));
  expect(nodes.find((n: { component: string }) => n.component === 'xf.lua').properties).toEqual({
    script_name: 'daily',
    outputs: [{ name: 'extra' }, { name: 'sales', columns: [{ name: 'total', type: 'integer' }] }],
  });
});

test('@B03 № 127, 128 параметры HTTP, секунды и возврат к формату', async ({ page }) => {
  const options = {
    format: 'csv',
    delimiter: ';',
    auth: 'header',
    auth_header: 'X-Auth',
    timeout: '1500ms',
  };
  await open(page, [
    { id: 'src', component: 'src.http', connection: 'api', properties: { options } },
  ]);
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const timeout = field('Тайм-аут, с');
  await expect(timeout).toHaveValue('1.5');
  await field('Авторизация').selectOption('__absent');
  await expect(field('Заголовок авторизации')).toHaveCount(0);
  await field('Авторизация').selectOption('bearer');
  await field('Авторизация').selectOption('header');
  await expect(field('Заголовок авторизации')).toHaveValue('X-Auth');
  await field('Авторизация').selectOption('bearer');
  await field('Формат').selectOption('json');
  for (const name of ['Разделитель', 'Лист', 'Заголовок авторизации'])
    await expect(field(name)).toHaveCount(0);
  await field('Корневой элемент').fill('data');
  await button(page, 'JSON').click();
  const saved = async () =>
    JSON.parse(await field('JSON отчёта').inputValue()).nodes[0].properties.options;
  expect(await saved()).toEqual({
    format: 'json',
    root: 'data',
    auth: 'bearer',
    timeout: '1500ms',
  });
  await button(page, 'Схема').click();
  await field('Формат').selectOption('xlsx');
  await field('Лист').fill('Продажи');
  await field('Формат').selectOption('csv');
  await field('Разделитель').fill(';');
  await field('Формат').selectOption('xlsx');
  await expect(field('Лист')).toHaveValue('Продажи');
  await field('Формат').selectOption('csv');
  await expect(field('Разделитель')).toHaveValue(';');
  await timeout.fill('xx');
  await timeout.press('Backspace');
  await expect(timeout).toHaveValue('x');
  await timeout.fill('30');
  await button(page, 'JSON').click();
  expect((await saved()).timeout).toBe('30s');
  await button(page, 'Схема').click();
  await timeout.clear();
  await button(page, 'JSON').click();
  expect(await saved()).not.toHaveProperty('timeout');
});

test('@B03 № 128 сохраняет переопределение заголовка при наследовании', async ({ page }) => {
  await open(page, [
    {
      id: 'src',
      component: 'src.http',
      connection: 'api',
      properties: { options: { auth_header: 'X-Custom' } },
    },
  ]);
  const auth = page.getByLabel('Авторизация', { exact: true });
  const header = page.getByLabel('Заголовок авторизации', { exact: true });
  await auth.selectOption('bearer');
  await expect(header).toHaveCount(0);
  await auth.selectOption('__absent');
  await expect(header).toHaveValue('X-Custom');
  await auth.selectOption('');
  await expect(header).toHaveValue('X-Custom');
  await auth.selectOption('header');
  await header.fill('X-Explicit');
  await auth.selectOption('basic');
  await expect(header).toHaveCount(0);
  await auth.selectOption('');
  await expect(header).toHaveValue('X-Custom');
  await button(page, 'JSON').click();
  expect(
    JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes[0].properties.options,
  ).toEqual({ auth: '', auth_header: 'X-Custom' });
});

test('@B03 № 127, 129 точная ошибка тайм-аута и повтор заголовка', async ({ page }) => {
  await page.route('**/api/v1/reports/42/validate', (r) =>
    r.fulfill({
      status: 422,
      json: {
        fields: [
          {
            path: '/nodes/0/properties/options/timeout',
            message: 'Укажите положительный тайм-аут.',
            code: 'invalid_options',
          },
        ],
      },
    }),
  );
  await open(page, [
    {
      id: 'src',
      component: 'src.http',
      connection: 'api',
      properties: { options: { timeout: '0s', headers: { 'X-Review': 'ok' } } },
    },
  ]);
  await button(page, 'Проверить').click();
  await page.locator('ol li button').click();
  await expect(page.getByLabel('Тайм-аут, с', { exact: true })).toBeFocused();
  const header = page.getByLabel('Имя заголовка', { exact: true });
  await header.fill('x-review');
  await expect(header).toHaveAttribute('aria-invalid', 'true');
  await expect(button(page, 'Добавить заголовок')).toBeDisabled();
  await expect(page.getByLabel('Значение X-Review', { exact: true })).toHaveValue('ok');
  await page.getByLabel('Имя заголовка X-Review', { exact: true }).fill('X-REVIEW');
  await expect(button(page, 'Переименовать заголовок X-Review')).toBeEnabled();
  const param = page.getByLabel('Имя параметра', { exact: true });
  await param.fill('lang');
  await button(page, 'Добавить параметр').click();
  await param.fill('LANG');
  await expect(button(page, 'Добавить параметр')).toBeEnabled();
});

test('@R03 именованный HTTP использует только разрешённые имена без чтения настроек', async ({
  page,
}) => {
  const requests: string[] = [];
  page.on('request', (r) => {
    if (/\/api\/v1\/(connections|secrets)\b/.test(r.url())) requests.push(r.url());
  });
  await open(page, [
    { id: 'http', component: 'src.http', connection: 'api', properties: { secret: 'orders' } },
  ]);
  const secret = page.getByRole('combobox', { name: 'Секрет' });
  await expect(secret).toHaveValue('orders');
  await expect(secret.locator('option[value=orders]')).toBeDisabled();
  await expect(secret.locator('option[value=other]')).toBeEnabled();
  await secret.selectOption('other');
  await expect(page.locator('a[href="/connections"]')).toHaveCount(0);
  expect(requests).toEqual([]);
});

test('@F21 фильтр по хосту, смена режима, свободные ключи и неподходящий вид', async ({ page }) => {
  await open(page, [
    { id: 'db', component: 'src.postgres', connection: 'monitor' },
    { id: 'a', component: 'src.http', properties: { card_uuid: 'https://example.test/items' } },
  ]);
  const field = (name: string) => page.getByLabel(name, { exact: true });
  await expect(page.getByText(/неподходящий вид/)).toBeVisible();
  await field('Подключение').selectOption('db');
  await button(page, 'Выбрать a').click();
  const secret = page.getByRole('combobox', { name: 'Секрет' });
  await secret.selectOption('orders');
  await expect(secret).not.toContainText('other.test');
  await field('Имя параметра').fill('lang');
  await button(page, 'Добавить параметр').click();
  await field('Значение lang').fill('ru');
  await field('Имя параметра').fill('lang');
  await expect(page.getByText('Такое имя уже есть.')).toBeVisible();
  const mode = page.getByRole('combobox', { name: 'Способ подключения' });
  await mode.selectOption('named');
  await button(page, 'Отмена').click();
  await expect(field('Прямой URL')).toHaveValue('https://example.test/items');
  await mode.selectOption('named');
  await button(page, 'Переключить').click();
  await button(page, 'Отменить').click();
  await expect(field('Прямой URL')).toHaveValue('https://example.test/items');
  await mode.selectOption('named');
  await button(page, 'Переключить').click();
  await field('Подключение').selectOption('api');
  await secret.selectOption('other');
  await button(page, 'JSON').click();
  expect(JSON.parse(await field('JSON отчёта').inputValue()).nodes[1]).toEqual({
    id: 'a',
    component: 'src.http',
    connection: 'api',
    properties: { params: { lang: 'ru' }, secret: 'other' },
  });
});
test('@F21 неизвестная версия схемы и повтор после ошибки', async ({ page }) => {
  await open(page, [{ id: 'a', component: 'xf.sql' }]);
  await page.route('**/api/v1/schema/report', (r) =>
    r.fulfill({ json: { ...schema, $schema: 'future' } }),
  );
  await page.route(
    '**/api/v1/dictionaries',
    (r) => r.fulfill({ status: 500, json: { error: 'internal_error' } }),
    { times: 1 },
  );
  await page.reload();
  await button(page, 'Схема').click();
  await page.getByRole('alert').getByRole('button', { name: 'Повторить' }).click();
  await expect(page.getByText(/Неизвестная версия схемы/)).toBeVisible();
  await expect(button(page, 'Удалить узел')).toBeDisabled();
});

test('@F21 подсветка по запросу, точка ошибки и локальная отмена', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (r) => requests.push(r.url()));
  await page.route('**/api/v1/reports/42/validate', (r) =>
    r.fulfill({
      status: 422,
      json: {
        fields: [
          { path: '/nodes/1/properties/sql', message: 'Ошибка line 2, column 2', code: 'invalid' },
        ],
      },
    }),
  );
  await open(page, [
    {
      id: 'src',
      component: 'xf.lua',
      properties: {
        script: 'return {}',
        outputs: [{ name: 'data', columns: [{ name: 'total', type: 'integer' }] }],
      },
    },
    { id: 'q', component: 'xf.sql', inputs: ['src'], properties: { sql: 'select\nfrom data' } },
  ]);
  await expect(button(page, 'Развернуть Lua')).toBeVisible();
  await expect(page.locator('[data-language=lua] [data-token=keyword]').first()).toBeVisible();
  await button(page, 'Проверить').click();
  await page.locator('ol li button').click();
  const dialog = page.getByRole('dialog');
  const code = dialog.getByLabel('SQL', { exact: true });
  await expect(code).toBeFocused();
  await expect(code).toHaveJSProperty('selectionStart', 8);
  await expect(dialog.locator('[data-token=keyword]').first()).toBeVisible();
  await expect(button(page, 'data.total')).toBeVisible();
  await code.press('x');
  await code.press('Control+z');
  await expect(code).toHaveValue('select\nfrom data');
  await code.press('Escape');
  await expect(button(page, 'Развернуть SQL')).toBeFocused();
  await button(page, 'Выбрать src').click();
  await button(page, 'Развернуть Lua').click();
  await expect(dialog.locator('[data-token=keyword]').first()).toBeVisible();
  await checkCodeWindow(page);
  await dialog.getByLabel('Lua', { exact: true }).press('Tab');
  await expect(dialog.getByLabel('Lua', { exact: true })).not.toBeFocused();
  await page.keyboard.press('Escape');
  expect(requests.every((url) => url.startsWith(new URL(page.url()).origin))).toBe(true);
});
test('@F21 CEL в параметрах источника сохраняется строкой без вычисления', async ({ page }) => {
  await open(page, [
    { id: 'src', component: 'src.jira', properties: { params: { when: '=true' } } },
  ]);
  await button(page, 'Развернуть Значение when').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.locator('[data-token=keyword]').first()).toBeVisible();
  await expect(button(page, 'period_from')).toBeVisible();
  await checkCodeWindow(page);
  await dialog.getByLabel('Значение when').fill('=false');
  await button(page, 'Свернуть').click();
  await button(page, 'JSON').click();
  expect(
    JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes[0].properties.params,
  ).toEqual({ when: '=false' });
});

test('@R03 @F32 возврат из справочника обновляет варианты и сохраняет правку узла', async ({
  page,
}) => {
  await open(
    page,
    [{ id: 'db', component: 'src.postgres', connection: 'db', properties: { query: 'select 1' } }],
    'admin',
  );
  await button(page, 'Выбрать db').click();
  const output = page.getByLabel('Выходная таблица', { exact: true });
  await output.fill('changed');
  await output.blur();
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections: [{ name: 'fresh', kind: 'postgres' }] } }),
  );
  await page.route('**/api/v1/connections?*', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await accountLink(page, 'Подключения');
  await expect(page.getByText('Подключений пока нет.')).toBeVisible();
  await page.goBack();
  await expect(button(page, 'Выбрать db')).toHaveAttribute('aria-pressed', 'true');
  await expect(output).toHaveValue('changed');
  await expect(
    page.getByLabel('Подключение', { exact: true }).locator('option[value=fresh]'),
  ).toHaveCount(1);
});

test('@R03 прямой URL сохраняет ввод при ошибке метаданных и повторе', async ({ page }) => {
  await open(page, [
    { id: 'http', component: 'src.http', properties: { card_uuid: '', secret: 'orders' } },
  ]);
  await page.route(
    '**/api/v1/secrets?*',
    (r) => r.fulfill({ status: 500, json: { error: 'internal_error' } }),
    { times: 1 },
  );
  const address = page.getByLabel('Прямой URL', { exact: true });
  await address.fill('https://example.test/items');
  await address.blur();
  await page.getByRole('alert').getByRole('button', { name: 'Повторить' }).click();
  const secret = page.getByRole('combobox', { name: 'Секрет' });
  await expect(secret.locator('option[value=orders]')).toBeEnabled();
  await expect(address).toHaveValue('https://example.test/items');
  await address.fill('https://other.test/items');
  await address.blur();
  await expect(secret.locator('option[value=orders]')).toBeDisabled();
  await expect(secret).toHaveValue('orders');
});

test('@R03 повторное чтение совместимости для имени __proto__', async ({ page }) => {
  await contracts(page);
  let name = 'first';
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: [{ name: '__proto__', kind: 'http' }],
        secrets: ['first', 'second'],
        http_secrets: { ['__proto__']: [name] },
      },
    }),
  );
  await openEditor(page, [{ id: 'http', component: 'src.http', connection: '__proto__' }]);
  await button(page, 'Схема').click();
  const secret = page.getByRole('combobox', { name: 'Секрет' });
  await secret.selectOption('first');
  name = 'second';
  const refresh = page.waitForResponse('**/api/v1/dictionaries');
  await button(page, 'Сохранить').click();
  await refresh;
  await page.getByRole('dialog').getByRole('button', { name: 'Отмена' }).click();
  await expect(secret.locator('option[value=second]')).toBeEnabled();
  await expect(secret.locator('option[value=first]')).toBeDisabled();
});

async function checkCodeWindow(page: Page) {
  const dialog = page.getByRole('dialog');
  for (const focused of [true, false]) {
    const collapse = button(page, 'Свернуть');
    await (focused ? dialog.locator('textarea') : collapse).focus();
    const box = await collapse.evaluate((button) => {
      const dialog = button.closest('dialog')!;
      const editor = dialog.querySelector('textarea')!.parentElement!;
      const outline = getComputedStyle(editor);
      const title = dialog.querySelector('h3')!.getBoundingClientRect();
      const action = button.getBoundingClientRect();
      const frame = dialog.getBoundingClientRect();
      const field = editor.getBoundingClientRect();
      const top = button.parentElement!.getBoundingClientRect().bottom;
      const bottom = dialog.lastElementChild!.getBoundingClientRect().bottom;
      return {
        centers: title.y + title.height / 2 - action.y - action.height / 2,
        edges: [title.left - field.left, action.right - field.right],
        sides: field.left - frame.left - (frame.right - field.right),
        vertical: field.top - top - (frame.bottom - dialog.clientTop - bottom),
        outline:
          outline.outlineStyle === 'none'
            ? 'none'
            : outline.outlineStyle + ' ' + outline.outlineWidth,
      };
    });
    expect(box).toEqual({
      centers: expect.closeTo(0, 1),
      edges: [0, 0],
      sides: 0,
      vertical: 0,
      outline: focused ? 'solid 2px' : 'none',
    });
  }
}

for (const theme of ['Тёмная', 'Светлая'] as const) {
  test('@R18 окно SQL · ' + theme, async ({ page }) => {
    await page.setViewportSize({ width: 1338, height: 1040 });
    await mock(page, {
      tables: [
        { name: 'a', columns: [{ name: 'value', type: 'integer' }], rows: [[1]], row_count: 1 },
      ],
    });
    await open(page, [
      {
        id: 'a',
        component: 'src.postgres',
        connection: 'db',
        properties: { query: 'SELECT 1 AS value' },
      },
    ]);
    await accountAction(page, theme);
    await button(page, 'Развернуть SQL').click();
    await expect(page.getByRole('dialog').locator('[data-token=keyword]').first()).toBeVisible();
    await checkCodeWindow(page);
    await page.setViewportSize({ width: 1280, height: 720 });
    await checkCodeWindow(page);
    await button(page, 'Выполнить запрос').click();
    await expect(page.getByRole('dialog').getByRole('cell')).toHaveText('1');
    await checkCodeWindow(page);
    await page.setViewportSize({ width: 1338, height: 1040 });
    await checkCodeWindow(page);
  });
}

const completion = '**/api/v1/editor/postgres/completions';
const source = { id: 'a', component: 'src.postgres', connection: 'db', properties: { query: '' } };

for (const theme of ['Тёмная', 'Светлая'] as const) {
  test('@R19 автодополнение PostgreSQL · ' + theme, async ({ page }) => {
    const runs = await mock(page, {});
    await page.route(completion, (route) => {
      const request = route.request();
      const { connection, query, cursor } = request.postDataJSON();
      expect(request.method()).toBe('POST');
      expect(request.headers()['x-csrf-token']).toBe('csrf');
      expect(connection).toBe('db');
      expect(cursor).toBe(query.length);
      const labels =
        new Map([
          ['SEL', ['SELECT']],
          ['SELECT * FROM ', ['sales', 'customers']],
          ['SELECT * FROM sales.', ['orders']],
          ['SELECT * FROM sales.orders AS o WHERE o.', ['id', 'total']],
        ]).get(query) ?? [];
      const items = labels.map((label) => ({ label, insert: label }));
      return route.fulfill({ json: { from: query === 'SEL' ? 0 : cursor, to: cursor, items } });
    });
    await open(page, [source]);
    await accountAction(page, theme);
    await button(page, 'Развернуть SQL').click();
    const dialog = page.getByRole('dialog');
    const sql = dialog.getByRole('textbox');
    const options = dialog.getByRole('option');
    const empty = page.waitForResponse(completion);
    await sql.fill('SELECT');
    await empty;
    await expect(options).toHaveCount(0);
    await sql.press('Enter');
    await expect(sql).toHaveValue('SELECT\n');
    await sql.fill('');
    const box = await sql.boundingBox();
    await sql.pressSequentially('SEL');
    await expect(options).toHaveText(['SELECT']);
    expect(await sql.boundingBox()).toEqual(box);
    const list = await dialog.getByRole('listbox').boundingBox();
    expect(list!.y - box!.y).toBeCloseTo(28, 0);
    await sql.press('Enter');
    await expect(sql).toHaveValue('SELECT');
    await sql.pressSequentially(' * FROM ');
    await expect(options).toHaveText(['sales', 'customers']);
    await sql.press('Escape');
    await expect(options).toHaveCount(0);
    await expect(sql).toBeFocused();
    await sql.pressSequentially('sales.');
    await dialog.getByRole('option', { name: 'orders' }).click();
    await expect(sql).toBeFocused();
    await expect(sql).toHaveValue('SELECT * FROM sales.orders');
    await sql.pressSequentially(' AS o WHERE o.');
    await expect(options).toHaveText(['id', 'total']);
    await sql.press('ArrowDown');
    await expect(dialog.getByRole('option', { selected: true })).toHaveText('total');
    await sql.press('Enter');
    await expect(sql).toHaveValue('SELECT * FROM sales.orders AS o WHERE o.total');
    await sql.press('Control+z');
    await expect(sql).toHaveValue('SELECT * FROM sales.orders AS o WHERE o.');
    await expect(options).toHaveText(['id', 'total']);
    await sql.press('Tab');
    await expect(sql).not.toBeFocused();
    await expect(options).toHaveCount(0);
    expect(runs).toEqual([]);
  });
}

test('@R19 позиция курсора, правка в середине SQL и недоступность сервера', async ({ page }) => {
  const calls = await mock(page, { tables: [] });
  await open(page, [source]);
  await button(page, 'Развернуть SQL').click();
  const dialog = page.getByRole('dialog');
  const sql = dialog.getByRole('textbox');
  const options = dialog.getByRole('option');
  const prefix = '/* 🛒 заказ */ ';
  await page.route(completion, (r) => {
    const { cursor } = r.request().postDataJSON();
    return r.fulfill({
      json: { from: prefix.length, to: cursor, items: [{ label: 'SELECT', insert: 'SELECT' }] },
    });
  });
  await sql.fill(prefix + 'SEL');
  await expect(options).toHaveText(['SELECT']);
  await sql.press('ArrowLeft');
  await expect(options).toHaveCount(0);
  await sql.fill(prefix + 'SE 1');
  await sql.press('ArrowLeft');
  await sql.press('ArrowLeft');
  await sql.press('L');
  await expect(options).toHaveText(['SELECT']);
  await sql.press('Enter');
  await expect(sql).toHaveValue(prefix + 'SELECT 1');
  await sql.fill('-- комментарий\n'.repeat(90) + 'SEL');
  await expect(options).toHaveText(['SELECT']);
  const list = await dialog.getByRole('listbox').boundingBox();
  const box = await sql.boundingBox();
  expect(list!.y).toBeGreaterThan(box!.y);
  expect(list!.y + list!.height).toBeLessThan(box!.y + box!.height);
  await page.route(completion, (r) => r.fulfill({ status: 503 }));
  const failed = page.waitForResponse((response) => response.status() === 503);
  await sql.fill('SELECT 2');
  await failed;
  await expect(options).toHaveCount(0);
  await expect(sql).toHaveValue('SELECT 2');
  await button(page, 'Выполнить запрос').click();
  await expect.poll(() => calls.length).toBe(1);
});

for (const theme of ['Тёмная', 'Светлая'] as const)
  test('@R27 правка встроенного Lua в обоих размерах · ' + theme, async ({ page }) => {
    await page.setViewportSize({ width: 1338, height: 1040 });
    await open(page, [{ id: 'src', component: 'xf.lua', properties: examples['xf.lua'] }]);
    await accountAction(page, theme);
    await editLua(page, 'Lua');
  });

test('@R27 смена узла отменяет дополнение даже при одинаковом коде', async ({ page }) => {
  const properties = { script: 'return string.up' };
  const calls: string[] = [];
  await page.route(analysis, async (route) => {
    const { cursor, code } = route.request().postDataJSON();
    calls.push(code);
    if (cursor) await expect(page.getByLabel('Lua', { exact: true })).not.toBeFocused();
    await route.fulfill({
      json: { from: 14, to: 16, items: [{ label: 'upper', insert: 'upper' }] },
    });
  });
  await open(page, [
    { id: 'a', component: 'xf.lua', properties: { script: 'return {}' } },
    { id: 'b', component: 'xf.lua', properties },
    { id: 'c', component: 'xf.sql', properties: { sql: 'select 1' } },
    { id: 'd', component: 'src.jira', properties: { params: { when: '=true' } } },
  ]);
  const field = page.getByLabel('Lua', { exact: true });
  await field.fill(properties.script);
  await expect.poll(() => calls).toContain(properties.script);
  await button(page, 'Выбрать b').click();
  await expect(field).toHaveValue(properties.script);
  await expect.poll(() => calls.filter((code) => code === properties.script)).toHaveLength(2);
  await expect(page.getByRole('listbox', { name: 'Подсказки Lua' })).toHaveCount(0);
  await button(page, 'Выбрать c').click();
  await page.getByLabel('SQL', { exact: true }).fill('select 2');
  await button(page, 'Выбрать d').click();
  await button(page, 'Развернуть Значение when').click();
  await page.getByRole('dialog').getByRole('textbox').fill('=false');
  await expect(page.getByRole('dialog').locator('[data-token=keyword]').first()).toBeVisible();
  expect(calls.every((code) => code.startsWith('return'))).toBe(true);
});

test('@R28 встроенный Lua выполняется только по команде с отдельными входами', async ({ page }) => {
  const calls: unknown[] = [];
  let raw = '';
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/editor/lua/trial', async (route) => {
    calls.push(route.request().postDataJSON());
    raw = route.request().postData()!;
    if (calls.length === 1) await gate;
    await route.fulfill({ json: { outputs: {} } });
  });
  await open(page, [{ id: 'src', component: 'xf.lua', properties: examples['xf.lua'] }]);
  await button(page, 'Развернуть Lua').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Lua', { exact: true }).fill('return { }');
  await button(page, 'Данные для пробы').click();
  const run = button(page, 'Выполнить скрипт');
  for (const n of [1, 2]) {
    await button(page, 'Добавить входную таблицу').click();
    await dialog.getByLabel('Имя таблицы ' + n).fill('a');
    await dialog.getByLabel('Записи ' + n).fill('[{"n":' + n + '}]');
  }
  await run.click();
  await expect(dialog.getByRole('alert')).toContainText('повторяется');
  await dialog.getByLabel('Имя таблицы 2').fill('b');
  const params = dialog.getByLabel('Параметры (JSON)');
  await params.fill('{');
  await run.click();
  await expect(dialog.getByRole('alert')).toContainText('Параметры');
  await params.fill('{"k":2}');
  expect(calls).toEqual([]);
  await run.click();
  await expect
    .poll(() => calls)
    .toEqual([{ code: 'return { }', inputs: { a: [{ n: 1 }], b: [{ n: 2 }] }, params: { k: 2 } }]);
  await button(page, 'Отменить выполнение').click();
  release();
  await expect(params).toHaveValue('{"k":2}');
  await expect(dialog.getByText('Нет выходных таблиц.')).toHaveCount(0);
  await params.fill('{"k":9007199254740993}');
  await dialog.getByLabel('Записи 2').fill('[{"n":9007199254740995}]');
  await run.click();
  await expect(dialog.getByText('Нет выходных таблиц.')).toBeVisible();
  expect(raw).toContain('9007199254740993');
  expect(raw).toContain('9007199254740995');
  await page.keyboard.press('Escape');
  await expect(button(page, 'Развернуть Lua')).toBeFocused();
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes[0].properties).toEqual(
    { ...examples['xf.lua'], script: 'return { }' },
  );
});

test('@G11 выбор секрета без просмотра у прямого URL не раскрывает хост', async ({ page }) => {
  await open(page, [
    { id: 'http', component: 'src.http', properties: { card_uuid: 'https://example.test/items' } },
  ]);
  await page.route('**/api/v1/secrets?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  const select = page.getByRole('combobox', { name: 'Секрет' });
  await expect(select.locator('option[value=orders]')).toContainText('хост проверит сервер');
  await select.selectOption('orders');
  await expect(select).toHaveValue('orders');
});

test('@G11 отзыв использования обновляет справочники при прежнем профиле', async ({ page }) => {
  await open(page, [{ id: 'http', component: 'src.http', connection: 'api' }]);
  const select = page.getByRole('combobox', { name: 'Секрет' });
  await expect(select.locator('option[value=other]')).toBeEnabled();
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections: [], secrets: [], http_secrets: {}, secret_ids: {} } }),
  );
  const refresh = page.waitForResponse('**/api/v1/dictionaries');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refresh;
  await expect(select.locator('option[value=other]')).toHaveCount(0);
  await expect(
    page.getByRole('combobox', { name: 'Подключение' }).locator('option[value=api]'),
  ).toBeDisabled();
});

for (const formats of [
  ['csv', 'text'],
  ['text', 'csv'],
]) {
  test(
    '@D05 № 147 несовместимый TEXT второго выхода при порядке ' + formats.join(', '),
    async ({ page }) => {
      const path = '/nodes/1/properties/formats/' + formats.indexOf('text');
      await page.route('**/api/v1/reports/42/validate', (r) => {
        const selected = r.request().postDataJSON().dsl.nodes[1].properties.formats;
        return selected.includes('text')
          ? r.fulfill({
              status: 422,
              json: {
                fields: [
                  {
                    path,
                    code: 'format_empty',
                    message: 'Формат text не поддерживает ни одного блока отчёта.',
                  },
                ],
              },
            })
          : r.fulfill({ json: { valid: true } });
      });
      const layout = {
        page: { orientation: 'portrait' },
        rows: [{ blocks: [{ id: 'sales', type: 'table', table: 'data', w: 12 }] }],
      };
      await open(
        page,
        ['first', 'second'].map((id) => ({
          id,
          component: 'snk.report',
          properties: { title: id, formats: id === 'first' ? ['csv'] : formats, layout },
        })),
      );
      await button(page, 'Проверить').click();
      const issue = page.locator('ol li button');
      await expect(issue).toContainText('second');
      await expect(issue).toContainText('TEXT');
      await issue.click();
      const text = page.getByRole('checkbox', { name: /TEXT/ });
      await expect(text).toBeFocused();
      await expect(text).toBeInViewport();
      await expect(text).toHaveAccessibleDescription(/TEXT/);
      const csv = page.getByRole('checkbox', { name: 'CSV' });
      expect((await text.boundingBox())?.width).toBe((await csv.boundingBox())?.width);
      expect((await page.locator('#editor-field-error').boundingBox())!.y).toBeGreaterThan(
        (await text.boundingBox())!.y,
      );
      await expect(csv).not.toHaveAttribute('aria-invalid', 'true');
      await text.uncheck();
      await expect(text).not.toHaveAttribute('aria-invalid', 'true');
      await expect(page.locator('#editor-field-error')).toHaveCount(0);
      await expect(issue).toHaveCount(0);
      await button(page, 'Проверить').click();
      await expect(page.getByText(/Проверка пройдена/)).toBeVisible();
    },
  );
}
