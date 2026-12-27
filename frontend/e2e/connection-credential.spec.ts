import { expect, test, type Page, type Request } from '@playwright/test';
import { button } from './graph-fixture';
import { session } from './lua-fixture';

const id = '00000000-0000-4000-8000-000000000033';
const secretID = '00000000-0000-4000-8000-000000000034';
const path = '/connections/' + id;
const text = { type: 'string' };
const hidden = { ...text, 'x-secret': true };
const actions = { view: true, use: true, edit: true, manage: false };
const properties = { base_url: 'https://service.test/api', auth: 'bearer' };
const http = {
  type: 'object',
  properties: {
    auth: text,
    base_url: text,
    user: text,
    token: hidden,
    password: hidden,
    auth_header: text,
  },
};

async function card(page: Page, editable: boolean) {
  await session(page);
  const puts: Request[] = [];
  const reads: string[] = [];
  const secret = { id: secretID, name: 'Team', host: 'service.test', actions, usages: [] };
  const connection = {
    id,
    actions,
    name: 'DemoHTTP',
    kind: 'http',
    source: 'db',
    properties,
    secrets: {},
    http_credential: { linked: true, id: secretID, name: 'Team' },
  };
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: [],
        connection_schemas: { http },
        secrets: ['Team'],
        secret_ids: { Team: secretID },
      },
    }),
  );
  await page.route('**/api/v1/secrets?*', (r) =>
    r.fulfill({ json: { items: editable ? [secret] : [], total: editable ? 1 : 0 } }),
  );
  await page.route('**/api/v1/secrets/' + secretID, (r) => {
    reads.push(r.request().method());
    const revision = puts.length + 4;
    return r.fulfill({
      json: { ...secret, revision },
      headers: { ETag: '"secret-' + revision + '"' },
    });
  });
  await page.route('**/api/v1' + path, (r) => {
    if (r.request().method() === 'PUT') {
      puts.push(r.request());
      if (editable && puts.length === 1)
        return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    }
    const revision = puts.length + 1;
    return r.fulfill({
      json: { ...connection, revision },
      headers: { ETag: '"connection-' + revision + '"' },
    });
  });
  await page.goto(path);
  await expect(page.locator('[name="http_credential"]')).toBeVisible();
  return {
    puts,
    reads,
    action: page.locator('[name="http_credential"]'),
    save: button(page, 'Сохранить'),
  };
}

test('@B02 использование без просмотра не открывает карточку и не разрешает общую замену', async ({
  page,
}) => {
  const { puts, reads, action, save } = await card(page, false);
  await action.selectOption('use');
  await page.getByLabel('Существующая авторизация *').selectOption({ label: 'Team' });
  await expect(page.locator('input[type=password]')).toHaveCount(0);
  await save.click();
  await expect.poll(() => puts.length).toBe(1);
  expect(puts[0]!.postDataJSON()).toEqual({
    kind: 'http',
    name: 'DemoHTTP',
    properties,
    http_credential: { action: 'use', id: secretID },
  });
  await expect(action.locator('option[value=replace]')).toHaveCount(0);
  expect(reads).toEqual([]);
});

test('@B02 общая замена после конфликта требует переноса и нового подтверждения', async ({
  page,
}) => {
  const { puts, action, save } = await card(page, true);
  await action.selectOption('replace');
  const confirm = page.getByRole('checkbox', { name: 'Подтверждаю замену для всех потребителей' });
  const value = 'private-credential';
  const token = page.locator('input[name=token]');
  await token.fill(value);
  await save.click();
  await expect(page.getByText('Подтвердите замену для всех потребителей.')).toBeVisible();
  expect(puts).toHaveLength(0);
  await confirm.check();
  await save.click();
  const apply = button(page, 'Применить перенос');
  await expect(apply).toBeDisabled();
  await expect(page.locator('main')).not.toContainText(value);
  await page.getByLabel('Вариант · Авторизация').selectOption('local');
  await apply.click();
  await expect(token).toHaveValue(value);
  await expect(confirm).not.toBeChecked();
  await expect(page.locator('[name="http_credential.etag"]')).toHaveValue('"secret-5"');
  expect(puts).toHaveLength(1);
  await confirm.check();
  await save.click();
  await expect.poll(() => puts.length).toBe(2);
  for (const [index, request] of puts.entries()) {
    expect(request.headers()['if-match']).toBe('"connection-' + (index + 1) + '"');
    expect(request.postDataJSON()).toEqual({
      kind: 'http',
      name: 'DemoHTTP',
      properties,
      http_credential: {
        action: 'replace',
        id: secretID,
        host: 'service.test',
        value,
        confirm_all: true,
        etag: '"secret-' + (index + 4) + '"',
      },
    });
  }
  await expect(token).toHaveCount(0);
});
