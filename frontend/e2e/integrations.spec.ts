import { expect, test } from '@playwright/test';
import { session } from './lua-fixture';

const mail = {
  enabled: true,
  host: 'mail.test',
  port: '465',
  email: 'ops@example.com',
  has_password: true,
};
const smtp = '**/api/v1/integrations/smtp';
const etag = '"integration:smtp:1"';

test('@G14 SMTP проверяет изменённое назначение, сохраняет замену без раскрытия пароля', async ({
  page,
}) => {
  await session(page, 'admin');
  const sent: unknown[] = [];
  await page.route(smtp + '**', (r) => {
    const req = r.request();
    if (req.method() === 'GET')
      return r.fulfill({ json: { revision: 1, active: mail, pending: null }, headers: { etag } });
    expect(req.headers()['if-match']).toBe(etag);
    expect(req.headers()['x-csrf-token']).toBe('csrf');
    sent.push(req.postDataJSON());
    if (req.method() === 'POST') return r.fulfill({ status: 204 });
    return r.fulfill({
      json: { revision: 2, active: mail, pending: { ...mail, host: 'new.test' } },
      headers: { etag: '"integration:smtp:2"' },
    });
  });
  await page.goto('/integrations');
  const save = page.getByRole('button', { name: 'Сохранить', exact: true });
  const check = page.getByRole('button', { name: 'Проверить', exact: true });
  const password = page.getByLabel('Пароль', { exact: true });
  await check.click();
  await expect(page.getByRole('status').filter({ hasText: 'Проверка пройдена' })).toBeVisible();
  await page.getByLabel('Сервер SMTP').fill('new.test');
  await expect(save).toBeDisabled();
  await expect(password).toHaveAttribute('required', '');
  await password.fill('never-show-this');
  await check.click();
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByText('Ожидает перезапуска', { exact: true })).toBeVisible();
  await expect(page.getByText('new.test', { exact: true })).toBeVisible();
  await expect(password).toHaveValue('');
  await expect(page.locator('body')).not.toContainText('never-show-this');
  const original = { enabled: true, host: 'mail.test', port: '465', email: 'ops@example.com' };
  const change = { ...original, host: 'new.test', password: 'never-show-this' };
  expect(sent).toEqual([original, change, change]);
});

test('@G14 SMB объясняет сбой и сравнивает версии без пароля и повторной записи', async ({
  page,
}) => {
  await session(page, 'admin');
  const active = {
    enabled: true,
    address: 'smb.test:445',
    user: 'anna',
    domain: 'EX',
    share: 'reports',
    has_password: true,
  };
  let revision = 1;
  let writes = 0;
  await page.route('**/api/v1/integrations/smb**', (r) => {
    const req = r.request();
    if (req.method() === 'GET')
      return r.fulfill({
        json: {
          revision,
          active,
          pending: { ...active, share: 'next-' + revision },
          error_code: 'check_failed',
        },
        headers: { etag: '"integration:smb:' + revision + '"' },
      });
    if (req.method() === 'POST') return r.fulfill({ status: 204 });
    writes++;
    revision++;
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto('/integrations?channel=smb');
  await expect(page.getByRole('alert')).toContainText('Канал не работает');
  await expect(page.getByText('Ожидает перезапуска', { exact: true })).toBeVisible();
  await page.getByLabel('Сетевая папка').fill('local');
  await page.getByLabel('Пароль', { exact: true }).fill('not-in-review');
  await page.getByRole('link', { name: /SMTP/ }).click();
  await page.getByRole('button', { name: 'Остаться' }).click();
  await page.getByRole('button', { name: 'Проверить' }).click();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Мой вариант').first()).toBeVisible();
  await expect(page.locator('body')).not.toContainText('not-in-review');
  const choice = page.getByLabel('Вариант · Сетевая папка');
  await choice.selectOption('local');
  revision++;
  await page.getByRole('button', { name: 'Обновить' }).click();
  await expect(page.getByText('next-3', { exact: true }).first()).toBeVisible();
  await expect(choice).toHaveValue('');
  await expect(page.getByRole('button', { name: 'Применить перенос' })).toBeDisabled();
  await choice.selectOption('local');
  await page.getByRole('button', { name: 'Применить перенос' }).click();
  await expect(page.getByLabel('Сетевая папка')).toHaveValue('local');
  await expect(page.getByLabel('Пароль', { exact: true })).toHaveValue('');
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeDisabled();
  expect(writes).toBe(1);
});

test('@G14 отключение не передаёт поля и пароль, до перезапуска канал работает', async ({
  page,
}) => {
  await session(page, 'admin');
  await page.route(smtp + '**', (r) => {
    const req = r.request();
    if (req.method() === 'GET')
      return r.fulfill({ json: { revision: 1, active: mail, pending: null }, headers: { etag } });
    expect(req.postDataJSON()).toEqual({ enabled: false });
    if (req.method() === 'POST') return r.fulfill({ status: 204 });
    return r.fulfill({
      json: { revision: 2, active: mail, pending: { enabled: false, has_password: false } },
      headers: { etag: '"integration:smtp:2"' },
    });
  });
  await page.goto('/integrations');
  await page.getByLabel('Состояние канала').selectOption('off');
  await page.getByRole('button', { name: 'Проверить' }).click();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ожидает перезапуска', { exact: true })).toBeVisible();
  await expect(page.getByText('mail.test', { exact: true })).toBeVisible();
});

test('@G14 запоздалая проверка SMTP не разрешает сохранить SMB', async ({ page }) => {
  await session(page, 'admin');
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(smtp, (r) =>
    r.fulfill({ json: { revision: 1, active: mail, pending: null }, headers: { etag } }),
  );
  await page.route(smtp + '/check', async (r) => {
    await gate;
    await r.fulfill({ status: 204 });
  });
  await page.route('**/api/v1/integrations/smb', (r) =>
    r.fulfill({
      json: { revision: 1, active: null, pending: null },
      headers: { etag: '"integration:smb:1"' },
    }),
  );
  await page.goto('/integrations');
  const response = page.waitForResponse(smtp + '/check');
  await page.getByRole('button', { name: 'Проверить' }).click();
  await expect(page.getByText('Проверяем настройки…')).toBeVisible();
  await page.getByRole('link', { name: /SMB/ }).click();
  await expect(page.getByLabel('Состояние канала')).toHaveValue('off');
  release();
  await response;
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeDisabled();
  await expect(page.getByText('Проверка пройдена.')).toHaveCount(0);
});

test('@G14 безопасная ошибка проверки сохраняет ввод, смена адреса очищает пароль', async ({
  page,
}) => {
  await session(page, 'admin');
  await page.route(smtp, (r) =>
    r.fulfill({ json: { revision: 1, active: mail, pending: null }, headers: { etag } }),
  );
  await page.route(smtp + '/check', (r) =>
    r.fulfill({
      status: 422,
      json: { error: 'check_failed', message: 'raw-secret', request_id: 'id-secret' },
    }),
  );
  await page.goto('/integrations');
  const password = page.getByLabel('Пароль', { exact: true });
  await password.fill('new-secret');
  await page.getByRole('button', { name: 'Проверить' }).click();
  await expect(page.getByRole('alert')).toContainText('Не удалось подключиться');
  await expect(page.locator('body')).not.toContainText(/raw-secret|new-secret|id-secret/);
  await expect(password).toHaveValue('new-secret');
  await page.getByLabel('Сервер SMTP').fill('other.test');
  await expect(password).toHaveValue('');
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeDisabled();
});

test('@G14 отказ SMTP не закрывает доступ к настройкам SMB', async ({ page }) => {
  await session(page, 'admin');
  await page.route(smtp, (r) => r.fulfill({ status: 503, json: { error: 'unavailable' } }));
  await page.route('**/api/v1/integrations/smb', (r) =>
    r.fulfill({
      json: { revision: 1, active: null, pending: null },
      headers: { etag: '"integration:smb:1"' },
    }),
  );
  await page.goto('/integrations');
  await expect(page.getByRole('alert')).toBeVisible();
  await page.getByRole('link', { name: /SMB/ }).click();
  await expect(page.getByLabel('Состояние канала')).toHaveValue('off');
});
