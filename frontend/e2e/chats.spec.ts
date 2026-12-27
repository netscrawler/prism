import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const api = '**/api/v1/chats';
const external = '-1009007199254740993';
const chat = {
  id,
  actions: { view: true, use: true, edit: true, manage: true },
  revision: 1,
  chat_id: external,
  channel: 'tg',
  type: 'group',
  title: 'Смена',
  description: null,
  active: true,
  membership: 'member',
};
const empty = { reports: [], recipients: [] };
const used = {
  recipients: [
    { id, name: 'Диспетчеры' },
    { id: '00000000-0000-4000-8000-000000000003', name: 'Дежурные' },
  ],
  reports: [{ id, name: 'Сводка', archived: true }],
};
const headers = { ETag: '"chat-v1"' };

test('@R24 обнаруженные чаты разделяют участие бота и разрешение рассылки', async ({ page }) => {
  await session(page, 'admin');
  const items = [
    { ...chat, active: false },
    {
      ...chat,
      id: id.slice(0, -1) + '3',
      channel: 'max',
      membership: 'left',
      delivery_issue: { reason: 'bot_left' },
    },
  ];
  await page.route(api + '?*', (r) => r.fulfill({ json: { total: 2, items } }));
  await page.goto('/chats');
  const rows = page.getByRole('row').filter({ hasText: external });
  await expect(rows).toHaveCount(2);
  await expect(page.getByRole('link', { name: 'Создать чат' })).toHaveCount(0);
  await expect(rows.filter({ hasText: 'Telegram' })).toContainText('Бот в чате');
  await expect(rows.filter({ hasText: 'Telegram' })).toContainText('Рассылка запрещена');
  await expect(rows.filter({ hasText: 'Max' })).toContainText('Бот вышел');
  await expect(rows.filter({ hasText: 'Max' })).toContainText('Рассылка разрешена');
  await expect(rows.filter({ hasText: 'Max' })).toContainText('Отправка приостановлена');
  await expect(rows.first()).toContainText('group');
});

test('@R24 адрес создания чата недоступен', async ({ page }) => {
  await session(page, 'admin');
  let requests = 0;
  await page.route(api + '**', (r) => {
    requests++;
    return r.abort();
  });
  await page.goto('/chats/new');
  await expect(page.getByText('Страница не найдена')).toBeVisible();
  await expect(page.getByLabel('ID платформы')).toHaveCount(0);
  expect(requests).toBe(0);
});

test('@F35 удаление блокируют оба получателя, виден архивный отчёт', async ({ page }) => {
  await session(page, 'admin');
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: { ...chat, usages: used } }));
  await page.goto('/chats/' + id);
  await expect(page.getByText('Диспетчеры')).toBeVisible();
  await expect(page.getByText('Дежурные')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Сводка' })).toHaveAttribute(
    'href',
    '/reports/' + id + '/edit',
  );
  await expect(page.getByText(/В архиве/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Удалить чат' })).toBeDisabled();
});

test('@F35 редактор возвращается из карточки к результату поиска без права записи', async ({
  page,
}) => {
  await session(page);
  await page.route(api + '?*', (r) => {
    const q = new URL(r.request().url()).searchParams;
    expect(q.get('limit')).toBe('50');
    const items = q.get('q') === external ? [chat] : [];
    return r.fulfill({ json: { total: items.length, items } });
  });
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: { ...chat, usages: used } }));
  await page.goto('/chats');
  const search = page.getByRole('searchbox');
  await search.fill(external);
  const link = page.getByRole('link', { name: /Смена/ });
  await link.click();
  await expect(page.getByLabel('Название')).toBeDisabled();
  await expect(page.getByText('Диспетчеры')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Сохранить' })).toHaveCount(0);
  await page.getByRole('button', { name: 'К чатам' }).click();
  await expect(search).toHaveValue(external);
  await expect(link).toBeFocused();
  await expect(page.getByRole('link', { name: 'Создать чат' })).toHaveCount(0);
});

test('@F35 сбой чтения после PUT оставляет сохранённые значения и отчёты', async ({ page }) => {
  await session(page, 'admin');
  let saved = false;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(headers.ETag);
      const { id: uuid, revision, membership, actions, type, ...input } = chat;
      expect(r.request().postDataJSON()).toEqual({ ...input, active: false });
      saved = true;
      return r.fulfill({
        json: {
          ...input,
          type,
          membership,
          actions,
          id: uuid,
          revision: revision + 1,
          active: false,
          affected_reports: used.reports,
        },
      });
    }
    return saved
      ? r.fulfill({ status: 500, json: { error: 'internal_error' } })
      : r.fulfill({ headers, json: { ...chat, usages: used } });
  });
  await page.goto('/chats/' + id);
  await page.getByLabel('Разрешить рассылку').uncheck();
  await expect(page.getByText(/После отключения/)).toBeVisible();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByRole('button', { name: 'Повторить загрузку' })).toBeVisible();
  await expect(page.getByLabel('Разрешить рассылку')).not.toBeChecked();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(page.getByText('Затронутые отчёты')).toBeVisible();
});

for (const status of [409, 428]) {
  test('@F35 ' + status + ' переносит только изменённые поля, повтор явный', async ({ page }) => {
    await session(page, 'admin');
    let writes = 0;
    await page.route(api + '/' + id, (r) => {
      if (r.request().method() === 'GET')
        return r.fulfill({
          headers: writes ? { ETag: '"latest"' } : headers,
          json: {
            ...chat,
            usages: empty,
            ...(writes ? { type: 'channel', revision: 2, description: undefined } : {}),
            ...(writes === 2 ? { title: 'Новое', revision: 3 } : {}),
          },
        });
      if (++writes === 1)
        return r.fulfill({
          status,
          json: { error: status === 409 ? 'version_conflict' : 'precondition_required' },
        });
      expect(r.request().headers()['if-match']).toBe('"latest"');
      expect(r.request().postDataJSON()).toMatchObject({ title: 'Новое' });
      expect(r.request().postDataJSON()).not.toHaveProperty('type');
      return r.fulfill({
        json: { ...chat, revision: 3, title: 'Новое', type: 'channel', affected_reports: [] },
      });
    });
    await page.goto('/chats/' + id);
    await page.getByLabel('Название').fill('Новое');
    await page.getByRole('button', { name: 'К чатам' }).click();
    await page.getByRole('button', { name: 'Остаться' }).click();
    const save = page.getByRole('button', { name: 'Сохранить' });
    await save.click();
    await page.getByRole('button', { name: 'Перенести изменения' }).click();
    expect(writes).toBe(1);
    await expect(page.getByLabel('Тип чата')).toHaveValue('channel');
    await save.click();
    await expect(page.getByText('Чат сохранён.')).toBeVisible();
    await expect(page.getByLabel('Название')).toBeEnabled();
    await expect(page.getByLabel('Название')).toHaveValue('Новое');
    await expect(page.getByText('Ревизия 3')).toBeVisible();
    expect(writes).toBe(2);
  });
}

test('@R24 неизвестное участие приостанавливает отправку без сброса разрешения', async ({
  page,
}) => {
  await session(page, 'admin');
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: {
        ...chat,
        membership: 'unknown',
        delivery_issue: { reason: 'membership_unknown' },
        usages: empty,
      },
    }),
  );
  await page.goto('/chats/' + id);
  await expect(
    page.getByText('Отправка приостановлена. Участие бота не подтверждено.'),
  ).toBeVisible();
  await expect(page.getByLabel('Разрешить рассылку')).toBeChecked();
  await expect(page.getByLabel('ID платформы')).not.toBeEditable();
  await expect(page.getByLabel('Канал')).not.toBeEditable();
});

test('@F35 при удалении новые связи появляются после 409, свободный чат удаляется по ETag', async ({
  page,
}) => {
  await session(page, 'admin');
  let usedNow = false;
  let attempt = 1;
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ headers, json: { ...chat, usages: usedNow ? used : empty } });
    expect(r.request().headers()['if-match']).toBe(headers.ETag);
    if (attempt === 1) {
      usedNow = true;
      return r.fulfill({
        status: 409,
        json: {
          error: 'resource_in_use',
          truncated: true,
          dependencies: [
            { type: 'run', id },
            { type: 'recipient', id },
          ],
        },
      });
    }
    return r.fulfill({ status: 204 });
  });
  for (attempt = 1; attempt <= 2; attempt++) {
    await page.goto('/chats/' + id);
    await page.getByRole('button', { name: 'Удалить чат' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
    await dialog.getByRole('button', { name: 'Удалить чат' }).click();
    if (attempt === 1) {
      await expect(page.getByRole('link', { name: 'Диспетчеры' })).toHaveAttribute(
        'href',
        '/recipients/' + id,
      );
      await expect(page.getByRole('link', { name: 'Получатель ' + id })).toHaveAttribute(
        'href',
        '/recipients/' + id,
      );
      await expect(page.getByText('Дежурные')).toBeVisible();
      await expect(page.getByText('Показаны не все зависимости.')).toBeVisible();
      await expect(page.getByRole('link', { name: /Запуск 000/ })).toBeVisible();
      usedNow = false;
    }
  }
  await expect(page.getByText('Чатов пока нет.')).toBeVisible();
});

test('@F35 потерянный ответ правки без описания сверяется без ложных различий', async ({
  page,
}) => {
  await session(page, 'admin');
  let updated = false;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      updated = true;
      return r.abort();
    }
    return r.fulfill({
      headers,
      json: { ...chat, usages: empty, description: undefined, active: !updated },
    });
  });
  await page.goto('/chats/' + id);
  await page.getByLabel('Разрешить рассылку').uncheck();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Значения совпадают.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeDisabled();
});

test('@F35 зритель не получает данные по прямой ссылке', async ({ page }) => {
  await session(page, 'viewer');
  let reads = 0;
  await page.route(api + '**', (r) => {
    reads++;
    return r.abort();
  });
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await page.goto('/chats/' + id);
  await expect(page).toHaveURL(/\/reports$/);
  await expect(page.getByRole('link', { name: 'Чаты' })).toHaveCount(0);
  expect(reads).toBe(0);
});

test('@F35 полный ID помещается на телефоне, ошибка поля возвращает фокус', async ({ page }) => {
  await session(page, 'admin');
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route(api + '/' + id, (r) =>
    r.request().method() === 'GET'
      ? r.fulfill({ headers, json: { ...chat, chat_id: '-9223372036854775808', usages: empty } })
      : r.fulfill({
          status: 422,
          json: {
            error: 'validation_failed',
            request_id: 'req-chat',
            fields: [{ path: '/title', code: 'invalid', message: 'Проверьте название' }],
          },
        }),
  );
  await page.goto('/chats/' + id);
  const field = page.getByLabel('ID платформы');
  const title = page.getByLabel('Название');
  await title.fill('Смена 2');
  await expect.poll(() => field.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await page.getByRole('button', { name: /Название · Проверьте значение/ }).click();
  await expect(title).toBeFocused();
  await expect(field).toHaveValue('-9223372036854775808');
});

test('@B07 № 095 тип задаёт Telegram, правка названия не отправляет неизвестный тип', async ({
  page,
}) => {
  await session(page, 'admin');
  const current = { ...chat, type: 'future_group', usages: empty };
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      const input = r.request().postDataJSON();
      expect(input).not.toHaveProperty('type');
      current.title = input.title;
      current.revision++;
    }
    return r.fulfill({ headers, json: current });
  });
  await page.goto('/chats/' + id);
  const type = page.getByLabel('Тип чата');
  await expect(type).toHaveValue(current.type);
  await expect(type).not.toBeEditable();
  await expect(type).toHaveAccessibleDescription('Тип сообщает Telegram при обнаружении чата.');
  await page.getByLabel('Название').fill('Новое');
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(type).toHaveValue(current.type);
  await expect(page.getByLabel('Название')).toHaveValue('Новое');
});
