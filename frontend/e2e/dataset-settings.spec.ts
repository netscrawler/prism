import { expect, test } from '@playwright/test';
import { session, id } from './lua-fixture';
import { contracts } from './contracts';
import { button } from './graph-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1' + path;
const definition = {
  schema_version: 2,
  parameters: [{ name: 'region', type: 'string', required: false }],
  nodes: [
    {
      id: 'src',
      component: 'src.postgres',
      connection: 'db',
      properties: { sql: 'select 1 as id' },
    },
  ],
  outputs: ['orders', 'total'].map((table) => ({
    table,
    node: 'src',
    columns: [{ name: 'id', type: 'integer' }],
  })),
};

test('Обновление в общем черновике, история, источники и загрузка по выходам', async ({ page }) => {
  await session(page);
  await contracts(page);
  await page.route(api, (r) =>
    r.fulfill({ json: { id, name: 'Заказы', level: 'edit', published: false } }),
  );
  let raw = JSON.stringify({ name: 'Заказы', definition });
  let revision = 1;
  const etag = () => '"dataset:' + id + ':' + revision + '"';
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ body: raw, contentType: 'application/json', headers: { ETag: etag() } });
    expect(r.request().headers()['if-match']).toBe(etag());
    raw = r.request().postData()!;
    revision++;
    return r.fulfill({ status: 204, headers: { ETag: etag() } });
  });
  await page.goto(path + '/refresh');
  const field = (label: string) => page.getByLabel(label);
  const mode = field('Режим');
  const save = async () => {
    await button(page, 'Сохранить черновик').click();
    await expect(page.getByText('Черновик сохранён.')).toBeVisible();
    return JSON.parse(raw).definition;
  };
  await mode.selectOption('cache');
  await field('TTL, с').fill('');
  await page.getByRole('link', { name: 'Параметры' }).click();
  await page.getByRole('link', { name: 'Обновление' }).click();
  await expect(field('TTL, с')).toHaveValue('');
  await expect(page.getByText('Укажите TTL от', { exact: false })).toBeVisible();
  await field('TTL, с').fill('60');
  await field('При сбое').selectOption('last_success');
  await field('Предельный возраст, с').fill('60');
  await button(page, 'Сохранить черновик').click();
  await expect(page.getByRole('alert')).toContainText('превышать TTL');
  expect(revision).toBe(1);
  await field('Предельный возраст, с').fill('90');
  await field('Максимум версий').fill('4');
  await field('Срок хранения, с').fill('3600');
  await field('Хранилище').selectOption('db');
  await expect(field('Хранилище').locator('option')).toHaveCount(2);
  const storage = {
    storage_connection: 'db',
    retention: { max_versions: 4, max_age_seconds: 3600 },
  };
  expect(await save()).toEqual({
    ...definition,
    ...storage,
    cache: { ttl_seconds: 60, on_error: 'last_success', max_age_seconds: 90 },
  });
  await mode.selectOption('materialization');
  const cron = '0 6 * * *';
  await field('Расписание cron').fill(cron);
  const combinations = field('Комбинации параметров (JSON)');
  await expect(combinations).toHaveValue('[{}]');
  await combinations.fill('[{');
  await page.getByRole('link', { name: 'Редактор' }).click();
  await field('Описание').fill('Сводка');
  await page.getByRole('link', { name: 'Параметры' }).click();
  await expect(field('Имя параметра')).toHaveValue('region');
  await page.getByRole('link', { name: 'Обновление' }).click();
  await expect(combinations).toHaveValue('[{');
  await combinations.fill('[{"region":"Север"}]');
  const strategy = field('Таблица orders');
  await strategy.selectOption('upsert');
  await field('Колонка позиции · orders').selectOption('id');
  await field('Ключ · orders').selectOption('id');
  await expect(page.getByText('_params.last_value')).toBeVisible();
  expect(await save()).toEqual({
    ...definition,
    ...storage,
    materialization: {
      cron,
      combinations: [{ region: 'Север' }],
      incremental: { orders: { mode: 'upsert', cursor: 'id', key: 'id' } },
    },
  });
  expect(JSON.parse(raw).description).toBe('Сводка');
  await page.reload();
  await expect(strategy).toHaveValue('upsert');
  await expect(field('Таблица total')).toHaveValue('full');
  await expect(field('Расписание cron')).toHaveValue(cron);
  await strategy.selectOption('append');
  await expect(field('Ключ · orders')).toHaveCount(0);
  const source = field('Источник комбинаций');
  await source.selectOption('dictionary');
  const rows = '[{"area":"Север","seq":9007199254740993}]';
  await field('Строки справочника (JSON)').fill(rows);
  await field('Колонка для region').fill('area');
  expect((await save()).materialization).toEqual({
    cron,
    incremental: { orders: { mode: 'append', cursor: 'id' } },
    dictionary: { rows: JSON.parse(rows), columns: { region: 'area' } },
  });
  expect(raw).toContain(rows);
  await strategy.selectOption('full');
  const other = '00000000-0000-4000-8000-000000000022';
  await page.route('**/api/v1/datasets?*', (r) =>
    r.fulfill({
      json: { total: 1, items: [{ id: other, name: 'Регионы', published: true, level: 'use' }] },
    }),
  );
  await page.route('**/api/v1/datasets/' + other + '/source*', (r) =>
    r.fulfill({ json: { version: 3, tables: ['Продажи  за день'], parameters: [] } }),
  );
  await source.selectOption('dataset');
  await page
    .getByRole('combobox', { name: 'Набор данных', exact: true })
    .selectOption({ label: 'Регионы' });
  await field('Версия (пусто — последняя)').fill('3');
  await field('Таблица источника').selectOption('Продажи  за день');
  await field('Колонка для region').fill('area');
  expect((await save()).materialization).toEqual({
    cron,
    dataset: {
      dataset_id: other,
      table: 'Продажи  за день',
      version: 3,
      columns: { region: 'area' },
    },
  });
  await mode.selectOption('live');
  expect(await save()).toEqual(definition);
});
