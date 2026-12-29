import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1' + path;
const connection = {
  id: id.slice(0, -1) + '3',
  name: 'Заказы',
  kind: 'postgres',
  properties: { read_only: false },
  postgres: { host: 'db', port: 5432, database: 'orders' },
};
const detail = '**/api/v1/connections/' + connection.id;
const consent = api + '/connections/' + connection.id;

async function open(page: Page, role = 'editor') {
  await session(page, role);
  await page.route(api, (r) =>
    r.fulfill({ json: { id, name: 'Продажи', level: 'view' }, headers: { ETag: '"1"' } }),
  );
  await page.route('**/api/v1/connections?*', (r) => {
    const mine = new URL(r.request().url()).searchParams.get('mine');
    expect(mine).toBe(role === 'admin' ? null : 'true');
    return r.fulfill({ json: { items: [connection], total: 1 } });
  });
  await page.goto(path + '/access');
  await page
    .getByRole('combobox', { name: 'Подключение', exact: true })
    .selectOption(connection.id);
}

test('Владелец с просмотром согласует источник и запись отдельно, отзывает оба разрешения', async ({
  page,
}) => {
  const calls: string[] = [];
  await page.route(detail, (r) => r.fulfill({ json: connection, headers: { ETag: '"7"' } }));
  await page.route(consent + '*', (r) => {
    const request = r.request();
    expect(request.headers()['if-match']).toBe(request.method() === 'PUT' ? '"7"' : undefined);
    calls.push(request.method() + new URL(request.url()).search);
    return r.fulfill({ status: 204 });
  });
  await open(page);
  await expect(page.getByText(/db:5432/)).toBeVisible();
  await page.getByRole('button', { name: 'Разрешить публикацию' }).click();
  await expect(page.getByText('Публикация разрешена.')).toBeVisible();
  await page.getByRole('button', { name: 'Разрешить запись' }).click();
  await expect(page.getByText('Запись разрешена.')).toBeVisible();
  const revoke = page.getByRole('button', { name: 'Отозвать разрешения' });
  await revoke.click();
  const cancel = page.getByRole('button', { name: 'Отмена' });
  await expect(cancel).toBeFocused();
  await cancel.click();
  expect(calls).toEqual(['PUT', 'PUT?write=true']);
  await revoke.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Отозвать' }).click();
  await expect(page.getByText('Разрешения отозваны.')).toBeVisible();
  expect(calls).toEqual(['PUT', 'PUT?write=true', 'DELETE']);
});

test('После конфликта администратор проверяет новый сервер и заново подтверждает публикацию', async ({
  page,
}) => {
  let writes = 0;
  await page.route(detail, (r) =>
    r.fulfill({
      json: {
        ...connection,
        properties: { read_only: true },
        postgres: { ...connection.postgres, host: writes ? 'new' : 'old' },
      },
      headers: { ETag: writes ? '"8"' : '"7"' },
    }),
  );
  await page.route(consent, (r) => {
    expect(r.request().headers()['if-match']).toBe(writes ? '"8"' : '"7"');
    return ++writes === 1
      ? r.fulfill({ status: 409, json: { error: 'version_conflict' } })
      : r.fulfill({ status: 204 });
  });
  await open(page, 'admin');
  const publish = page.getByRole('button', { name: 'Разрешить публикацию' });
  await publish.click();
  await expect(page.getByRole('button', { name: 'Разрешить запись' })).toHaveCount(0);
  await expect(publish).toBeDisabled();
  await page.route(detail, (r) => r.fulfill({ status: 503, json: {} }), { times: 1 });
  await page.getByRole('button', { name: 'Перечитать подключение' }).click();
  await expect(page.getByText(/Не удалось получить ответ/)).toBeVisible();
  await expect(publish).toHaveCount(0);
  await expect(page.getByText(/old:5432/)).toHaveCount(0);
  await page.getByRole('button', { name: 'Повторить' }).click();
  await expect(page.getByText(/new:5432/)).toBeVisible();
  expect(writes).toBe(1);
  await publish.click();
  await expect(page.getByText('Публикация разрешена.')).toBeVisible();
  expect(writes).toBe(2);
});

test('Без ревизии подключения согласие недоступно до успешного повторного чтения', async ({
  page,
}) => {
  await page.route(detail, (r) => r.fulfill({ json: connection, headers: { ETag: '"7"' } }));
  await page.route(detail, (r) => r.fulfill({ json: connection }), { times: 1 });
  await open(page);
  await expect(page.getByText(/Сервер не вернул версию подключения/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Разрешить публикацию' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Повторить' }).click();
  await expect(page.getByRole('button', { name: 'Разрешить публикацию' })).toBeVisible();
});

test('До подтверждения видны сервер и фактическая база или источник Grafana', async ({ page }) => {
  const sources = [
    { kind: 'jira', properties: { JiraHost: 'jira.local' }, address: 'jira.local' },
    { kind: 'metabase', properties: { domain: 'metabase.local' }, address: 'metabase.local' },
    {
      kind: 'prometheus',
      properties: { url: '', grafana: 'monitor', datasource_uid: 'metrics' },
      address: 'monitor / metrics',
    },
    {
      ...connection,
      postgres: { ...connection.postgres, database: '', user: 'reader' },
      address: 'db:5432 / reader',
    },
  ];
  for (const { address, ...source } of sources) {
    await page.route(
      detail,
      (r) =>
        r.fulfill({
          json: { id: connection.id, name: connection.name, ...source },
          headers: { ETag: '"7"' },
        }),
      { times: 1 },
    );
    await open(page);
    await expect(page.getByText('Заказы · ' + address, { exact: true })).toBeVisible();
  }
});
