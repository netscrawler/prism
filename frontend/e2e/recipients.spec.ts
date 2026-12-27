import { expect, test, type Page } from '@playwright/test';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const api = '**/api/v1/recipients';
const name = 'Смена';
const headers = { ETag: '"recipient-v1"' };
const actions = { view: true, use: true, edit: true, manage: true };
const smb = {
  id,
  name,
  actions,
  revision: 1,
  type: 'smb',
  remote_path: '/logs',
  usages: { reports: [] },
};
const tg = {
  id,
  channel: 'tg',
  chat_id: '-123',
  type: 'group',
  title: 'Дежурные',
  active: true,
  membership: 'member',
  actions,
  revision: 1,
};
const max = {
  ...tg,
  id: '00000000-0000-4000-8000-000000000003',
  channel: 'max',
  membership: 'left',
  delivery_issue: { reason: 'bot_left', chat_id: '00000000-0000-4000-8000-000000000003' },
};

const topics = '**/api/v1/chats/' + tg.id + '/topics';
const topic = { thread_id: 2147483647, name: 'Инциденты', closed: false };
const topicList = { items: [topic], complete: false, creation: 'allowed' };

async function create(page: Page) {
  await session(page, 'admin');
  await page.route(topics, (r) => r.fulfill({ json: topicList }));
  await page.route('**/api/v1/chats?*', (r) => r.fulfill({ json: { items: [tg, max], total: 2 } }));
  await page.goto('/recipients/new');
  await expect(page.getByLabel('Имя')).toBeVisible();
  await page.getByLabel('Имя').fill(name);
  return page.getByRole('button', { name: 'Создать получателя' });
}

test('@B07 № 096 @R25 выбор темы по имени вместо ввода номера', async ({ page }) => {
  await create(page);
  await page.getByRole('combobox', { name: /^Чат/ }).selectOption(tg.id);
  await expect(page.getByLabel('ID темы')).toHaveCount(0);
  const field = page.getByRole('combobox', { name: 'Тема' });
  await field.selectOption({ label: topic.name });
  await expect(field).toHaveValue(String(topic.thread_id));
  await expect(page.getByText(/Список тем может быть неполным/)).toBeVisible();
  await page.route(topics, (r) => r.fulfill({ json: { ...topicList, items: [] } }));
  await page.getByRole('button', { name: 'Обновить темы' }).click();
  await expect(page.getByText(/Для назначения нужна открытая тема/)).toBeVisible();
  await expect(page.getByText(/попробуем отправить по сохранённому адресу/i)).toHaveCount(0);
});

async function confirmTopic(page: Page) {
  await page.getByRole('button', { name: 'Создать тему' }).click();
  const title = page.getByLabel('Название темы');
  await expect(title).toBeFocused();
  await title.fill('Проверки');
  await title.press('Enter');
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(/Дежурные.*Проверки.*останется в Telegram/);
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await dialog.getByRole('button', { name: 'Создать тему' }).click();
}

test('@R25 создание, выбор и сохранение темы в том же чате', async ({ page }) => {
  const submit = await create(page);
  const created = { thread_id: 17, name: 'Проверки', closed: false };
  const expected = {
    name,
    type: 'tg',
    chat_id: tg.id,
    thread_id: 17,
    need_delete_after_end_of_day: true,
  };
  const saved = { ...expected, id, actions, revision: 1, usages: { reports: [] } };
  let posts = 0;
  await page.route(topics, (route) => {
    const req = route.request();
    if (req.method() === 'GET')
      return route.fulfill({ json: { ...topicList, items: posts ? [created] : [] } });
    expect(req.headers()['idempotency-key']).toMatch(/^[a-f0-9-]{36}$/);
    expect(req.postDataJSON()).toEqual({ name: created.name });
    posts++;
    return route.fulfill({ status: 201, json: created });
  });
  await page.route(api, (route) => {
    expect(route.request().postDataJSON()).toEqual(expected);
    return route.fulfill({ status: 201, json: saved });
  });
  await page.route(api + '/' + id, (route) => route.fulfill({ headers, json: saved }));
  await page.getByRole('combobox', { name: /^Чат/ }).selectOption(tg.id);
  await page.getByLabel('Очищать в конце дня').check();
  await expect(page.getByText(/Список тем может быть неполным/)).toContainText('/topic Название');
  await confirmTopic(page);
  const field = page.getByRole('combobox', { name: 'Тема' });
  await expect(field).toHaveValue('17');
  await submit.click();
  await expect(page).toHaveURL('/recipients/' + id);
  await expect(field.locator('option:checked')).toHaveText(created.name);
  expect(posts).toBe(1);
});

for (const method of ['GET', 'POST']) {
  test('@R25 смена чата сбрасывает выбор и игнорирует поздний ' + method, async ({ page }) => {
    await session(page, 'admin');
    const other = { ...tg, id: max.id, chat_id: '-456', title: 'Вечер' };
    await page.route('**/api/v1/chats?*', (r) =>
      r.fulfill({ json: { items: [tg, other], total: 2 } }),
    );
    await page.route('**/api/v1/chats/' + other.id + '/topics', (r) =>
      r.fulfill({ json: { ...topicList, items: [{ ...topic, name: 'Сводки' }] } }),
    );
    let release!: () => void;
    const wait = new Promise<void>((resolve) => {
      release = resolve;
    });
    let first = true;
    await page.route(topics, async (r) => {
      if (!first) await wait;
      first = false;
      if (r.request().method() === 'POST')
        return r.fulfill({ status: 201, json: { name: 'Проверки', thread_id: 50, closed: false } });
      await r.fulfill({ json: topicList });
    });
    await page.goto('/recipients/new');
    const chat = page.getByRole('combobox', { name: /^Чат/ });
    const field = page.getByRole('combobox', { name: 'Тема' });
    await chat.selectOption(tg.id);
    await field.selectOption({ label: topic.name });
    if (method === 'GET') {
      await page.getByRole('button', { name: 'Обновить темы' }).click();
      await expect(page.getByText('Загружаем темы…')).toBeVisible();
    } else {
      await confirmTopic(page);
      await expect(page.getByText('Создаём тему…')).toBeVisible();
    }
    await chat.selectOption(other.id);
    await expect(field).toHaveValue('');
    await field.selectOption({ label: 'Сводки' });
    const response =
      method === 'POST' &&
      page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/topics'));
    release();
    if (response) await response;
    await expect(field.locator('option:checked')).toHaveText('Сводки');
    await expect(field).not.toContainText(topic.name);
  });
}

test('@R25 одинаковые названия тем различимы', async ({ page }) => {
  await create(page);
  await page.route(topics, (r) =>
    r.fulfill({ json: { ...topicList, items: [topic, { ...topic, thread_id: 42 }] } }),
  );
  await page.getByRole('combobox', { name: /^Чат/ }).selectOption(tg.id);
  const field = page.getByRole('combobox', { name: 'Тема' });
  await field.selectOption({ label: 'Инциденты · №42' });
  await expect(field).toHaveValue('42');
});

test('@R25 ошибка чтения и ошибка названия темы', async ({ page }) => {
  await create(page);
  let failed = false;
  await page.route(topics, (r) => {
    if (r.request().method() === 'POST')
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ path: '/name', code: 'invalid' }],
          request_id: 'r25-post',
        },
      });
    if (failed) return r.fulfill({ json: topicList });
    failed = true;
    return r.fulfill({ status: 503, json: { request_id: 'r25-get', error: 'unavailable' } });
  });
  await page.getByRole('combobox', { name: /^Чат/ }).selectOption(tg.id);
  await expect(page.getByRole('alert')).toContainText('Не удалось получить ответ');
  await expect(page.locator('body')).not.toContainText('r25-get');
  await expect(page.getByRole('button', { name: 'Скопировать код запроса' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Обновить темы' }).click();
  await confirmTopic(page);
  const title = page.getByLabel('Название темы');
  await expect(title).toHaveAttribute('aria-invalid', 'true');
  await expect(title).toHaveAccessibleDescription(/Название темы.*128/);
  await expect(title).not.toHaveAccessibleDescription(/r25-post/);
  await title.fill('Проверки 2');
  await expect(title).toHaveAttribute('aria-invalid', 'false');
});

test('@R25 чат без поддержки тем', async ({ page }) => {
  await create(page);
  await page.route(topics, (r) =>
    r.fulfill({ json: { ...topicList, creation: 'not_forum', items: [] } }),
  );
  await page.getByRole('combobox', { name: /^Чат/ }).selectOption(tg.id);
  await expect(page.getByText('В этом чате темы отключены.')).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Тема' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Создать тему' })).toHaveCount(0);
});

test('@B07 № 096 @R25 прежнее назначение сохраняется при неполном списке', async ({ page }) => {
  await session(page, 'admin');
  const recipient = {
    id,
    name,
    actions,
    revision: 1,
    type: 'tg',
    chat_id: tg.id,
    thread_id: 72,
    need_delete_after_end_of_day: false,
    usages: { reports: [] },
  };
  await page.route('**/api/v1/chats?*', (r) => r.fulfill({ json: { items: [tg], total: 1 } }));
  await page.route(topics, (r) =>
    r.fulfill({
      json: { ...topicList, creation: 'bot_forbidden', items: [{ ...topic, closed: true }] },
    }),
  );
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON()).toMatchObject({
        chat_id: tg.id,
        thread_id: 72,
        need_delete_after_end_of_day: true,
      });
      recipient.revision++;
      recipient.need_delete_after_end_of_day = true;
    }
    return r.fulfill({ headers, json: recipient });
  });
  await page.goto('/recipients/' + id);
  const field = page.getByRole('combobox', { name: 'Тема' });
  await expect(field.locator('option:checked')).toHaveText('Назначенная тема не найдена');
  await expect(page.getByText(/попробуем отправить по сохранённому адресу/i)).toBeVisible();
  await expect(field.locator('option', { hasText: topic.name })).toBeDisabled();
  await page.route(topics, (r) =>
    r.fulfill({
      json: {
        ...topicList,
        creation: 'bot_forbidden',
        items: [{ ...topic, thread_id: 72, closed: true }],
      },
    }),
  );
  await page.getByRole('button', { name: 'Обновить темы' }).click();
  await expect(page.getByText(/Отправка приостановлена.*Тема Telegram закрыта/)).toBeVisible();
  await expect(page.getByText(/попробуем отправить по сохранённому адресу/i)).toHaveCount(0);
  await expect(field).toHaveValue('72');
  await expect(page.getByText(/Управление темами/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Создать тему' })).toHaveCount(0);
  await page.getByLabel('Очищать в конце дня').check();
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
});

test('@R25 отказ Telegram и потеря ответа сохраняют ввод без автоматического повтора', async ({
  page,
}) => {
  await create(page);
  let posts = 0;
  await page.route(topics, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ json: topicList });
    if (++posts === 1) return r.fulfill({ status: 422, json: { error: 'bot_forbidden' } });
    if (posts === 2) return r.fulfill({ status: 502, json: { error: 'telegram_unavailable' } });
    if (posts === 3) return r.fulfill({ status: 422, json: { error: 'topic_rejected' } });
    if (posts === 4) return r.fulfill({ status: 503, json: { error: 'ldap_unavailable' } });
    return r.abort();
  });
  await page.getByRole('combobox', { name: /^Чат/ }).selectOption(tg.id);
  await confirmTopic(page);
  await expect(page.getByRole('alert')).toContainText('Управление темами');
  const next = page.getByRole('button', { name: 'Продолжить' });
  await next.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Создать тему' }).click();
  await expect(page.getByRole('alert')).toContainText('Не удалось проверить права бота');
  await next.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Создать тему' }).click();
  await expect(page.getByRole('alert')).toContainText('Telegram отклонил создание темы');
  await next.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Создать тему' }).click();
  await expect(page.getByRole('alert')).toContainText('Не удалось проверить ваши права');
  await next.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Создать тему' }).click();
  await expect(page.getByRole('alert')).toContainText('Проверьте чат в Telegram');
  await expect(page.getByLabel('Имя')).toHaveValue(name);
  await expect(page.getByLabel('Название темы')).toHaveValue('Проверки');
  await expect(next).toBeDisabled();
  await page.getByRole('button', { name: 'Обновить темы' }).click();
  await expect(next).toBeDisabled();
  expect(posts).toBe(5);
});

test('@B07 № 096 @R24 выход бота сохраняет выбранный чат получателя', async ({ page }) => {
  await session(page, 'admin');
  const member = { ...max, membership: 'member', delivery_issue: undefined };
  const other = { ...member, id, chat_id: '-456' };
  let items: (typeof max | typeof member)[] = [member, other];
  await page.route('**/api/v1/chats?*', (r) => r.fulfill({ json: { items, total: items.length } }));
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: {
        id,
        name,
        type: 'max',
        chat_id: max.id,
        actions,
        revision: 1,
        need_delete_after_end_of_day: false,
        usages: { reports: [] },
      },
    }),
  );
  await page.goto('/recipients/' + id);
  const chat = page.getByRole('combobox', { name: /^Чат/ });
  await expect(chat).toHaveValue(max.id);
  await expect(page.locator('p').filter({ hasText: 'Бот в чате' })).toBeVisible();
  const cleanup = page.getByLabel('Удалять в конце дня');
  await cleanup.check();
  const refresh = () => page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  items = [other, max];
  await refresh();
  await expect(page.getByText(/Отправка приостановлена.*Бот вышел/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Открыть чат' })).toHaveAttribute(
    'href',
    '/chats/' + max.id,
  );
  items = [
    other,
    { ...member, active: false, delivery_issue: { reason: 'chat_disabled', chat_id: max.id } },
  ];
  await refresh();
  await expect(page.getByText(/Рассылка в чат запрещена/)).toBeVisible();
  items = [other, member];
  await refresh();
  await expect(page.getByText(/Отправка приостановлена/)).toHaveCount(0);
  await expect(cleanup).toBeChecked();
  await expect(chat).toHaveValue(max.id);
});

test('@B08 № 091 @F36 ошибка шаблона, несовместимый чат, MAX без темы и скрытых полей', async ({
  page,
}) => {
  const submit = await create(page);
  const channel = page.getByLabel('Канал');
  const chat = page.getByRole('combobox', { name: /^Чат/ });
  let maxAttempt = 0;
  await page.route(api, (r) => {
    const input = r.request().postDataJSON();
    if (input.type === 'email')
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ path: '/email/body', code: 'invalid', message: 'Invalid email template' }],
        },
      });
    expect(input).toEqual({
      name,
      type: 'max',
      chat_id: max.id,
      need_delete_after_end_of_day: false,
    });
    if (++maxAttempt <= 2)
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ path: maxAttempt === 1 ? '/chat_id' : '/thread_id', code: 'invalid' }],
        },
      });
    return r.fulfill({ status: 201, json: { ...input, id, revision: 1 } });
  });
  await page.route(api + '/*', (r) =>
    r.fulfill({
      headers,
      json: {
        id,
        name,
        type: 'max',
        chat_id: max.id,
        actions,
        revision: 1,
        need_delete_after_end_of_day: false,
        usages: { reports: [] },
      },
    }),
  );
  await channel.selectOption('email');
  await page.getByLabel('Получатели *').fill('to@example.org');
  await page.getByLabel('Тема *').fill('Новости');
  const body = page.getByLabel('Тело письма');
  await body.fill('<img id="unsafe">{{');
  await submit.click();
  await page.getByRole('button', { name: /Ошибка шаблона/ }).click();
  await expect(body).toBeFocused();
  await expect(body).toHaveValue('<img id="unsafe">{{');
  await expect(page.locator('#unsafe')).toHaveCount(0);
  await channel.selectOption('tg');
  await chat.selectOption(tg.id);
  await page.getByRole('combobox', { name: 'Тема' }).selectOption({ label: topic.name });
  await page.getByLabel('Очищать в конце дня').check();
  await channel.selectOption('max');
  await expect(page.getByLabel('Удалять в конце дня')).toBeChecked();
  await expect(chat).toHaveValue('');
  await chat.selectOption(max.id);
  await page.getByLabel('Удалять в конце дня').uncheck();
  await channel.selectOption('tg');
  await expect(page.getByLabel('Очищать в конце дня')).not.toBeChecked();
  await expect(chat).toHaveValue(tg.id);
  await expect(page.getByRole('combobox', { name: 'Тема' })).toHaveValue(String(topic.thread_id));
  await channel.selectOption('max');
  await expect(chat).toHaveValue(max.id);
  await expect(page.getByText(/Отправка приостановлена.*Бот вышел/)).toBeVisible();
  await expect(chat.locator('option[value="' + tg.id + '"]')).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: 'Тема' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Создать тему' })).toHaveCount(0);
  await submit.click();
  await expect(chat).toHaveAttribute('aria-invalid', 'true');
  await submit.click();
  await expect(
    page.getByRole('listitem').filter({ hasText: 'MAX не поддерживает темы.' }),
  ).toBeVisible();
  await submit.click();
  await expect(page).toHaveURL('/recipients/' + id);
});

test('@B08 № 091 скрытые правки защищены до подтверждённого ухода', async ({ page }) => {
  await create(page);
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  const channel = page.getByLabel('Канал');
  const path = page.getByLabel('Путь SMB');
  await channel.selectOption('email');
  await page.getByLabel('Получатели *').fill('to@example.org');
  await page.getByLabel('Тема *').fill('Сводка');
  await page.getByLabel('Тело письма').fill('Раз\nдва');
  await page.getByLabel('Копия').fill('copy@');
  await channel.focus();
  await channel.selectOption('smb');
  await path.fill('/logs');
  await page.getByLabel('Имя').clear();
  await channel.selectOption('email');
  await expect(page.getByLabel('Имя')).toHaveValue('');
  await expect(page.getByText('to@example.org', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Копия')).toHaveValue('copy@');
  await expect(page.getByLabel('Тема *')).toHaveValue('Сводка');
  await expect(page.getByLabel('Тело письма')).toHaveValue('Раз\nдва');
  await channel.selectOption('smb');
  await expect(path).toHaveValue('/logs');
  await channel.selectOption('tg');
  await page.getByRole('button', { name: 'К получателям' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Уйти без сохранения' }).click();
  await page.getByRole('link', { name: 'Создать получателя' }).click();
  await channel.selectOption('smb');
  await expect(path).toHaveValue('');
  await channel.selectOption('email');
  await expect(page.getByLabel('Тело письма')).toHaveValue('');

  await page.getByLabel('Тело письма').fill('Новый черновик');
  await channel.selectOption('tg');
  const warning = page.waitForEvent('dialog');
  const reload = page.reload();
  const dialog = await warning;
  expect(dialog.type()).toBe('beforeunload');
  await dialog.accept();
  await reload;
  await channel.selectOption('email');
  await expect(page.getByLabel('Тело письма')).toHaveValue('');
});

test('@B08 № 091 после потери просмотра чата снять тему можно только явно', async ({ page }) => {
  const submit = await create(page);
  const channel = page.getByLabel('Канал');
  const chat = page.getByRole('combobox', { name: /^Чат/ });
  await chat.selectOption(tg.id);
  await page.getByRole('combobox', { name: 'Тема' }).selectOption({ label: topic.name });
  await channel.selectOption('smb');
  await page.route('**/api/v1/chats?*', (r) =>
    r.fulfill({ json: { items: [{ ...tg, actions: { use: true, view: false } }], total: 1 } }),
  );
  await channel.selectOption('tg');
  const clear = page.getByRole('button', { name: 'Продолжить без темы' });
  await expect(clear).toBeVisible();
  await expect(submit).toBeDisabled();
  await clear.click();
  await expect(chat).toHaveValue(tg.id);
  await expect(submit).toBeEnabled();
});

test('@B08 № 092 первый чат MAX появляется после обновления без потери имени', async ({ page }) => {
  await session(page, 'admin');
  let items = [tg];
  await page.route('**/api/v1/chats?*', (r) => r.fulfill({ json: { items, total: items.length } }));
  let writes = 0;
  await page.route(api, (r) => {
    writes++;
    return r.abort();
  });
  await page.goto('/recipients/new');
  const input = page.getByLabel('Имя');
  await input.fill(name);
  const channel = page.getByLabel('Канал');
  const submit = page.getByRole('button', { name: 'Создать получателя' });
  await submit.click();
  await channel.selectOption('max');
  await expect(submit).toBeDisabled();
  await input.press('Enter');
  await expect(page.getByRole('button', { name: /Чат ·/ })).toHaveCount(0);
  await expect(page.getByText(/добавьте бота/i)).toBeVisible();
  const popup = page.waitForEvent('popup');
  await page.locator('form').getByRole('link', { name: 'Настройки бота MAX' }).click();
  const settings = await popup;
  await expect(settings).toHaveURL('/integrations?channel=max');
  await settings.close();
  await expect(input).toHaveValue(name);
  items = [tg, max];
  await page.getByRole('button', { name: 'Обновить список чатов' }).press('Enter');
  const chat = page.getByRole('combobox', { name: /^Чат/ });
  await expect(chat).toBeEnabled();
  await expect(chat).toHaveValue('');
  await chat.selectOption(max.id);
  await expect(submit).toBeEnabled();
  expect(writes).toBe(0);
});

test('@B08 № 091, 092 новая учётка не видит черновики и настройки администратора', async ({
  page,
}) => {
  await create(page);
  const channel = page.getByLabel('Канал');
  await channel.selectOption('smb');
  await page.getByLabel('Путь SMB').fill('/private');
  await channel.selectOption('tg');
  await page.route('**/api/v1/chats?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id: max.id,
        login: 'other',
        display_name: 'Другой редактор',
        email: '',
        role: 'editor',
        source: 'local',
        permissions: ['manage_delivery'],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        personal_delivery: { email: null, telegram: null },
        csrf_token: 'other-token',
        report_timezone: 'Europe/Moscow',
      },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByLabel('Имя')).toHaveValue('');
  await channel.selectOption('smb');
  await expect(page.getByLabel('Путь SMB')).toHaveValue('');
  await channel.selectOption('max');
  await expect(page.getByRole('button', { name: 'Обновить список чатов' })).toBeEnabled();
  await expect(page.getByText(/обратитесь к администратору/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Настройки бота MAX' })).toHaveCount(0);
});

test('@B08 № 094 сводка ошибки пустого пути SMB возвращает фокус в поле', async ({ page }) => {
  const submit = await create(page);
  await page.getByLabel('Канал').selectOption('smb');
  const path = page.getByLabel('Путь SMB');
  await expect(page.getByText('Например, /reports/daily')).toBeVisible();
  for (const value of ['', '   ']) {
    await path.fill(value);
    await submit.click();
    await page.getByRole('button', { name: 'Путь SMB · Укажите путь SMB', exact: true }).click();
    await expect(path).toBeFocused();
  }
});

test('@G12 @F36 PUT показывает затронутые отчёты до отзыва доступа', async ({ page }) => {
  const submit = await create(page);
  await page.route(api, (r) => {
    expect(r.request().postDataJSON()).toEqual({ name, type: 'smb', remote_path: '/logs' });
    return r.fulfill({ status: 201, json: smb });
  });
  let current = smb;
  let visible = true;
  const reports = [{ id, name: 'Утро', archived: true }];
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        headers,
        json: { ...current, usages: { reports: visible ? reports : [], incomplete: !visible } },
      });
    expect(r.request().method()).toBe('PUT');
    expect(r.request().headers()['if-match']).toBe(headers.ETag);
    expect(r.request().postDataJSON()).toEqual({ name, type: 'smb', remote_path: '/new' });
    current = { ...smb, revision: 2, remote_path: '/new' };
    return r.fulfill({
      json: { ...current, affected_reports: reports },
    });
  });
  await page.getByLabel('Канал').selectOption('smb');
  await page.getByLabel('Путь SMB').fill('/logs');
  await submit.click();
  await expect(page).toHaveURL('/recipients/' + id);
  await expect(page.getByText('Ревизия 1')).toBeVisible();
  await expect(page.getByLabel('Путь SMB')).toHaveValue('/logs');
  await page.getByLabel('Путь SMB').fill('/new');
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByText('Затронутые отчёты')).toBeVisible();
  await expect(page.getByText(/Утро/)).toBeVisible();
  visible = false;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Часть связей недоступна для просмотра.')).toBeVisible();
  await expect(page.getByText(/Утро/)).toHaveCount(0);
  await expect(page.getByLabel('Путь SMB')).toHaveValue('/new');
});

test('@F36 поиск, пустой список, возврат к строке и просмотр редактором', async ({ page }) => {
  await session(page);
  await page.route(topics, (r) => r.fulfill({ json: { ...topicList, creation: 'forbidden' } }));
  await page.route(api + '?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    const items =
      params.get('q') === name
        ? [{ id, name, actions, revision: 1, type: 'tg', chat_id: tg.id }]
        : [];
    return r.fulfill({ json: { total: items.length, items } });
  });
  await page.route('**/api/v1/chats?*', (r) => r.fulfill({ json: { items: [tg], total: 1 } }));
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: {
        id,
        name,
        type: 'tg',
        actions,
        revision: 1,
        chat_id: tg.id,
        need_delete_after_end_of_day: true,
        usages: { reports: [{ id, name: 'Утро', archived: true }], run_ids: [id] },
      },
    }),
  );
  await page.goto('/recipients');
  await expect(page.getByText('Получателей пока нет.')).toBeVisible();
  const search = page.getByRole('searchbox');
  await search.fill(name);
  const link = page.getByRole('link', { name, exact: true });
  await link.click();
  await expect(page.getByRole('combobox', { name: /^Чат/ })).toBeDisabled();
  await expect(page.getByRole('combobox', { name: 'Тема' })).toContainText(topic.name);
  await expect(page.getByRole('combobox', { name: 'Тема' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Создать тему' })).toHaveCount(0);
  await page.setViewportSize({ width: 360, height: 800 });
  await expect(page.getByText(tg.id, { exact: true })).toBeVisible();
  await expect(page.getByText(/В архиве/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Открыть чат' })).toHaveAttribute(
    'href',
    '/chats/' + tg.id,
  );
  await expect(page.getByRole('link', { name: /Запуск 000/ })).toHaveAttribute(
    'href',
    '/runs/' + id,
  );
  await expect(page.getByRole('button', { name: /Сохранить|Удалить получателя/ })).toHaveCount(0);
  await page.getByRole('button', { name: 'К получателям' }).click();
  await expect(search).toHaveValue(name);
  await expect(link).toBeFocused();
  await expect(page.getByRole('link', { name: 'Создать получателя' })).toHaveCount(0);
});

test('@F36 зритель не получает данные по прямой ссылке', async ({ page }) => {
  await session(page, 'viewer');
  let reads = 0;
  await page.route(api + '**', (r) => {
    reads++;
    return r.abort();
  });
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await page.goto('/recipients/' + id);
  await expect(page).toHaveURL(/\/reports$/);
  await expect(page.getByRole('link', { name: 'Получатели' })).toHaveCount(0);
  expect(reads).toBe(0);
});

test('@R22 пояснение над полями всех каналов, письмо в одну колонку', async ({ page }) => {
  await create(page);
  const hint = page.getByText('* Обязательные поля', { exact: true });
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 800 });
    for (const channel of ['tg', 'max', 'smb', 'email']) {
      await page.getByLabel('Канал').selectOption(channel);
      await expect(hint).toHaveCount(1);
      expect((await hint.boundingBox())!.y).toBeLessThan(
        (await page.getByLabel('Имя *').boundingBox())!.y,
      );
    }
    const fields = page.locator('form').getByRole('textbox');
    await expect(fields).toHaveCount(5);
    const boxes = await fields.evaluateAll((nodes) =>
      nodes.slice(1).map((node) => node.parentElement!.getBoundingClientRect()),
    );
    for (const [i, box] of boxes.entries()) {
      if (i) expect(box.y).toBeGreaterThan(boxes[i - 1]!.bottom);
      expect(box.width).toBeCloseTo(boxes[0]!.width, 0);
    }
    const address = 'a'.repeat(60) + '@example.org';
    const dest = page.getByLabel('Получатели *');
    if (width === 1280) {
      await dest.fill(address);
      await dest.press('Enter');
    }
    await expect(page.getByText(address, { exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    );
  }
});

test('@G01 № 053 @R22 обязательные поля, ошибки адресов и переход к полям без потери ввода', async ({
  page,
}) => {
  const submit = await create(page);
  await page.getByLabel('Канал').selectOption('email');
  await submit.click();
  const dest = page.getByLabel('Получатели *');
  const copy = page.getByLabel('Копия');
  const subject = page.getByLabel('Тема *');
  await expect(dest).toHaveAttribute('aria-invalid', 'true');
  await expect(subject).toHaveAttribute('aria-invalid', 'true');
  await page.route(api, (r) =>
    r.fulfill({
      status: 422,
      json: {
        error: 'validation_failed',
        fields: ['dest', 'copy'].map((key) => ({ path: '/email/' + key, code: 'invalid' })),
      },
    }),
  );
  await dest.fill('bad-dest');
  await subject.fill('Отчёт');
  await copy.fill('bad-copy');
  await submit.click();
  for (const field of [dest, copy]) {
    await expect(field).toHaveAttribute('aria-invalid', 'true');
    await page.getByRole('button', { name: field === dest ? /^Получатели ·/ : /^Копия ·/ }).click();
    await expect(field).toBeFocused();
  }
  await expect(subject).toHaveValue('Отчёт');
  await expect(page.getByText('bad-dest', { exact: true })).toBeVisible();
  await expect(page.getByText('bad-copy', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Удалить bad-dest' }).click();
  await dest.fill('user@example.test');
  await expect(dest).not.toHaveAttribute('aria-invalid', 'true');
  await expect(copy).toHaveAttribute('aria-invalid', 'true');
});

for (const type of ['tg', 'max', 'email']) {
  test('@F36 создание и правка ' + type + ' с полным набором полей', async ({ page }) => {
    const submit = await create(page);
    const cleanup = page.getByLabel(type === 'tg' ? 'Очищать в конце дня' : 'Удалять в конце дня');
    const email = {
      dest: ['to@example.org', 'other@example.org'],
      copy: ['cc@example.org', 'another.long.cc2@example.org'],
      subject: 'Утро',
      body: 'Добрый день!\n\n{{.Name}}',
    };
    const input =
      type === 'email'
        ? { name, type, email }
        : {
            name,
            type,
            chat_id: type === 'tg' ? tg.id : max.id,
            need_delete_after_end_of_day: true,
            ...(type === 'tg' ? { thread_id: 2147483647 } : {}),
          };
    const updated =
      type === 'email'
        ? { name, type, email: { ...email, subject: 'Вечер' } }
        : { ...input, need_delete_after_end_of_day: false };
    let saved = false;
    await page.route(api, (r) => {
      expect(r.request().postDataJSON()).toEqual(input);
      return r.fulfill({ status: 201, json: { ...input, id, revision: 1 } });
    });
    await page.route(api + '/' + id, (r) => {
      if (r.request().method() === 'PUT') {
        expect(r.request().headers()['if-match']).toBe(headers.ETag);
        expect(r.request().postDataJSON()).toEqual(updated);
        saved = true;
      }
      return r.fulfill({
        headers,
        json: {
          ...(saved ? updated : input),
          id,
          actions,
          revision: saved ? 2 : 1,
          usages: { reports: [] },
        },
      });
    });
    await page.getByLabel('Канал').selectOption(type);
    if (type === 'email') {
      const dest = page.getByLabel('Получатели *');
      for (const address of [...email.dest, email.dest[0]!]) {
        await dest.fill(address);
        await dest.press('Enter');
      }
      const remove = page.getByRole('button', { name: /Удалить.*to@example.org/ });
      await expect(remove).toHaveCount(2);
      await remove.last().press('Enter');
      await expect(dest).toBeFocused();
      const copy = page.getByLabel('Копия');
      await copy.evaluate((field, addresses) => {
        const clipboardData = new DataTransfer();
        clipboardData.setData('text/plain', addresses.join('\r\n'));
        field.dispatchEvent(
          new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true }),
        );
      }, email.copy);
      await page.getByLabel('Тема *').fill(email.subject);
      await page.getByLabel('Тело письма').fill(email.body);
      await page.setViewportSize({ width: 360, height: 800 });
      const extra = 'b'.repeat(50) + '@example.org';
      await dest.fill(extra);
      await page
        .getByRole('button', { name: /Удалить.*another.long.cc2@example.org/ })
        .click({ delay: 140 });
      await expect(copy).toBeFocused();
      await expect(page.getByText(extra, { exact: true })).toBeVisible();
      await page.getByRole('button', { name: 'Удалить ' + extra }).click();
      await expect(dest).toBeFocused();
      await copy.fill(email.copy[1]!);
    } else {
      await page
        .getByRole('combobox', { name: /^Чат/ })
        .selectOption(type === 'tg' ? tg.id : max.id);
      await cleanup.check();
      if (type === 'tg') {
        await page.getByRole('combobox', { name: 'Тема' }).selectOption({ label: topic.name });
      }
    }
    await submit.click();
    await expect(page).toHaveURL('/recipients/' + id);
    await expect(page.getByLabel('Канал')).toBeDisabled();
    await expect(page.getByLabel('Имя')).not.toBeEditable();
    if (type === 'email') {
      for (const address of [...email.dest, ...email.copy])
        await expect(page.getByText(address, { exact: true })).toBeVisible();
      await expect(page.getByLabel('Тело письма')).toHaveValue(email.body);
      await page.getByLabel('Тема *').fill('Вечер');
    } else {
      await expect(cleanup).toBeChecked();
      await cleanup.uncheck();
    }
    await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
    await expect(page.getByText('Ревизия 2')).toBeVisible();
    expect(saved).toBe(true);
    if (type !== 'email') await expect(cleanup).not.toBeChecked();
  });
}

test('@F36 SMB после дубликата сверяет потерянный ответ по точному имени', async ({ page }) => {
  const submit = await create(page);
  let attempts = 0;
  await page.route(api, (r) => {
    expect(r.request().postDataJSON()).toEqual({ name, type: 'smb', remote_path: '/logs' });
    if (++attempts === 1) return r.fulfill({ status: 409, json: { error: 'entity_key_conflict' } });
    return r.abort();
  });
  await page.route(api + '?*', (r) =>
    r.fulfill({ json: { items: [{ ...smb, id: max.id, name: 'Смена 2' }, smb], total: 2 } }),
  );
  await page.getByLabel('Канал').selectOption('smb');
  await page.getByLabel('Путь SMB').fill('/logs');
  await submit.click();
  await expect(page.getByText(/уже существует/).first()).toBeVisible();
  await expect(page.getByLabel('Путь SMB')).toHaveValue('/logs');
  await submit.click();
  await expect(page.getByRole('link', { name: /Открыть получателя/ })).toHaveAttribute(
    'href',
    '/recipients/' + id,
  );
  await expect(submit).toBeDisabled();
  expect(attempts).toBe(2);
});

for (const status of [409, 428]) {
  test('@F36 ' + status + ' требует явного переноса правок и нового If-Match', async ({ page }) => {
    await session(page, 'admin');
    let writes = 0;
    await page.route(api + '/' + id, (r) => {
      if (r.request().method() === 'GET')
        return r.fulfill({
          headers: writes ? { ETag: '"latest"' } : headers,
          json: {
            ...smb,
            revision: writes + 1,
            remote_path: ['/logs', '/server', '/mine'][writes],
          },
        });
      if (++writes === 1)
        return r.fulfill({
          status,
          json: { error: status === 409 ? 'version_conflict' : 'precondition_required' },
        });
      expect(r.request().headers()['if-match']).toBe('"latest"');
      expect(r.request().postDataJSON()).toEqual({ name, type: 'smb', remote_path: '/mine' });
      return r.fulfill({ json: { ...smb, revision: 3, remote_path: '/mine' } });
    });
    await page.goto('/recipients/' + id);
    const path = page.getByLabel('Путь SMB');
    await path.fill('/mine');
    await page.getByRole('button', { name: 'К получателям' }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Остаться' }).click();
    const save = page.getByRole('button', { name: 'Сохранить', exact: true });
    await save.click();
    await expect(page.getByText(/\/server/).first()).toBeVisible();
    await expect(path).toHaveValue('/mine');
    await page.getByRole('button', { name: 'Перенести изменения' }).click();
    expect(writes).toBe(1);
    await save.click();
    await expect(page.getByText('Получатель сохранён.')).toBeVisible();
    expect(writes).toBe(2);
  });
}

test('@B10 @F36 правило блокирует удаление, после снятия связи опустевшая страница закрывается', async ({
  page,
}) => {
  await session(page, 'admin');
  let deletes = 0;
  let linked = false;
  const offsets: string[] = [];
  await page.route(api + '?*', (r) => {
    const offset = new URL(r.request().url()).searchParams.get('offset');
    if (deletes === 2) offsets.push(offset ?? '0');
    const items =
      offset === '50' ? (deletes === 2 ? [] : [smb]) : [{ ...smb, id: max.id, name: 'Первый' }];
    return r.fulfill({ json: { items, total: deletes === 2 ? 50 : 51 } });
  });
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET') {
      const usages = linked
        ? {
            reports: [{ id, name: 'Итоги месяца', archived: true }],
            alert_rule_ids: [max.id],
            alert_rules: [{ id: max.id, name: 'Дежурство', enabled: false }],
            incomplete: true,
          }
        : smb.usages;
      return r.fulfill({ headers, json: { ...smb, usages } });
    }
    expect(r.request().method()).toBe('DELETE');
    expect(r.request().headers()['if-match']).toBe(headers.ETag);
    linked = ++deletes === 1;
    if (linked)
      return r.fulfill({
        status: 409,
        json: {
          error: 'resource_in_use',
          dependencies: [{ type: 'alert_rule', id: max.id }],
          truncated: true,
        },
      });
    return r.fulfill({ status: 204 });
  });
  await page.goto('/recipients');
  const search = page.getByRole('searchbox');
  await search.fill('См');
  await page.getByRole('button', { name: 'Далее' }).click();
  await page.getByRole('link', { name, exact: true }).click();
  const remove = { name: 'Удалить получателя' };
  const refresh = () => page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await page.getByRole('button', remove).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  linked = true;
  await refresh();
  await expect(page.getByRole('link', { name: 'Дежурство' })).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  linked = false;
  await refresh();
  await expect(page.getByRole('button', remove)).toBeEnabled();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  for (let attempt = 1; attempt <= 2; attempt++) {
    await page.getByRole('button', remove).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText(name);
    await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
    await dialog.getByRole('button', remove).click();
    if (attempt === 1) {
      await expect(page.getByRole('alert')).toContainText('Объект используется');
      await expect(page.getByRole('link', { name: 'Дежурство' })).toHaveAttribute(
        'href',
        '/alert-rules/' + max.id,
      );
      await expect(page.getByRole('link', { name: 'Итоги месяца' })).toHaveAttribute(
        'href',
        '/reports/' + id + '/edit',
      );
      await expect(page.getByText('Часть связей недоступна для просмотра.')).toBeVisible();
      await expect(page.getByRole('button', remove)).toBeDisabled();
      await expect(page.getByText(/Смена» удалён/)).toHaveCount(0);
      linked = false;
      await page.goBack();
      await page.getByRole('link', { name, exact: true }).click();
    }
  }
  await expect(page.getByRole('link', { name: 'Первый' })).toBeVisible();
  await expect(search).toHaveValue('См');
  await expect(search).toBeFocused();
  const notice = page.getByRole('status').filter({ hasText: 'Получатель «Смена» удалён' });
  await expect(notice).toBeVisible();
  expect(deletes).toBe(2);
  expect(offsets).toEqual(['50', '0']);
  await page.reload();
  await expect(search).toBeVisible();
  await expect(notice).toHaveCount(0);
});

test('@F36 без управления рассылками поля письма доступны только для чтения', async ({ page }) => {
  await session(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: {
        id,
        name,
        type: 'email',
        actions,
        revision: 1,
        email: {
          dest: ['to@example.org'],
          copy: ['cc@example.org'],
          subject: 'Утро',
          body: 'Итоги дня',
        },
        usages: { reports: [] },
      },
    }),
  );
  await page.goto('/recipients/' + id);
  await expect(page.getByLabel('Тело письма')).toHaveValue('Итоги дня');
  await expect(page.getByText('to@example.org', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: /Удалить.*@/ })).toHaveCount(0);
  for (const label of ['Получатели *', 'Копия', 'Тема *', 'Тело письма'])
    await expect(page.getByLabel(label)).not.toBeEditable();
});

test('@F36 после обновления CSRF только ручной повтор снимает ошибку записи', async ({ page }) => {
  await session(page, 'admin');
  const canonical = 'ab000000-0000-4000-8000-000000000002';
  let current = { ...smb, id: canonical };
  let writes = 0;
  await page.route(api + '/*', (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: current });
    if (++writes === 1) return r.fulfill({ status: 403, json: { error: 'csrf_failed' } });
    current = { ...current, remote_path: '/new', revision: 2 };
    return r.fulfill({ json: current });
  });
  await page.goto('/recipients/' + canonical.toUpperCase());
  await page.getByLabel('Путь SMB').fill('/new');
  const save = page.getByRole('button', { name: 'Сохранить', exact: true });
  await save.click();
  const error = page.getByText(/Обновите профиль/);
  await expect(error.first()).toBeVisible();
  await expect(save).toBeEnabled();
  expect(writes).toBe(1);
  await save.click();
  await expect(page.getByText('Получатель сохранён.')).toBeVisible();
  await expect(error).toHaveCount(0);
  expect(writes).toBe(2);
});

for (const [path, endpoint] of [
  ['/recipients', api + '?*'],
  ['/recipients/' + id, api + '/' + id],
  ['/recipients/new', '**/api/v1/chats?*'],
] as const) {
  test('@F36 постоянный отказ чтения не повторяется сам ' + path, async ({ page }) => {
    await session(page, 'admin');
    let reads = 0;
    await page.route(endpoint, (r) => {
      reads++;
      return r.fulfill({ status: 403, json: { error: 'forbidden' } });
    });
    const refreshed = page.waitForResponse((r) => reads > 0 && r.url().endsWith('/auth/me'));
    await page.goto(path);
    await refreshed;
    await expect(page.getByText(/Недостаточно прав/).first()).toBeVisible();
    await page.waitForTimeout(450);
    expect(reads).toBe(1);
    await page
      .getByRole('button', { name: path === '/recipients' ? 'Обновить' : /Повторить загрузку/ })
      .click();
    await expect.poll(() => reads).toBe(2);
  });
}

test('@F36 после PUT повтор чтения снимает отказ без второй записи', async ({ page }) => {
  await session(page, 'admin');
  let writes = 0,
    deny = true;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') writes++;
    else if (writes && deny) {
      deny = false;
      return r.fulfill({ status: 403, json: { error: 'forbidden' } });
    }
    return r.fulfill({
      headers,
      json: writes ? { ...smb, remote_path: '/new', revision: 2 } : smb,
    });
  });
  await page.goto('/recipients/' + id);
  await page.getByLabel('Путь SMB').fill('/new');
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByText(/Недостаточно прав/).first()).toBeVisible();
  const loaded = page.waitForResponse((r) => r.url().endsWith('/recipients/' + id) && r.ok());
  await page.getByRole('button', { name: 'Повторить загрузку' }).click();
  await loaded;
  await expect(page.getByText(/Недостаточно прав/)).toHaveCount(0);
  await expect(page.getByLabel('Путь SMB')).toHaveValue('/new');
  expect(writes).toBe(1);
});

test('@G05 № 009 @G02 № 041 уход с формы получателя в обеих темах', async ({ page }) => {
  await create(page);
  const input = page.getByLabel('Имя');
  const longName = name.repeat(20);
  await input.fill(longName);
  const back = page
    .getByRole('navigation', { name: 'Действия страницы' })
    .getByRole('button', { name: 'К получателям' });
  const dialog = page.getByRole('dialog');
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await page.setViewportSize({ width: 1280, height: 720 });
    await accountAction(page, theme);
    await page.setViewportSize({ width: 360, height: 800 });
    await back.press('Enter');
    await expect(dialog).toBeVisible();
    const layout = await dialog.evaluate((el) => {
      const heading = el.querySelector('h3')!;
      const detail = heading.nextElementSibling!;
      const actions = detail.nextElementSibling!;
      const body = detail.firstElementChild ?? detail;
      const title = heading.getBoundingClientRect();
      const text = body.getBoundingClientRect();
      return {
        aligned:
          title.left + parseFloat(getComputedStyle(heading).paddingLeft) === text.left &&
          text.left ===
            actions.getBoundingClientRect().left +
              parseFloat(getComputedStyle(actions).paddingLeft),
        spaced: title.bottom < text.top && text.bottom < actions.getBoundingClientRect().top,
        fits: el.scrollWidth <= el.clientWidth,
      };
    });
    expect(layout).toEqual({ aligned: true, spaced: true, fits: true });
    await expect(dialog).toHaveAccessibleName('Уйти без сохранения?');
    await expect(dialog.getByRole('button', { name: 'Остаться' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(back).toBeFocused();
    await expect(input).toHaveValue(longName);
  }
});

test('@B07 № 096 при отзыве назначения чат виден только по праву просмотра', async ({ page }) => {
  await session(page);
  let visible = true;
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: {
        id,
        name,
        actions,
        revision: 1,
        type: 'max',
        usages: { reports: [] },
        chat_id: visible ? max.id : undefined,
        delivery_issue: visible ? max.delivery_issue : { reason: 'unavailable' },
      },
    }),
  );
  await page.route('**/api/v1/chats?*', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await page.goto('/recipients/' + id);
  const link = page.getByRole('link', { name: 'Открыть чат' });
  await expect(link).toHaveAttribute('href', '/chats/' + max.id);
  await expect(page.getByText(/Отправка приостановлена.*Бот вышел/)).toBeVisible();
  visible = false;
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(page.getByText('Отправка приостановлена.')).toBeVisible();
  await expect(link).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: /^Чат/ })).toHaveValue('');
});

test('@B07 № 096 при отзыве просмотра сохранённую тему не передаём в PUT', async ({ page }) => {
  await session(page, 'admin');
  let view = true;
  let revision = 1;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON()).toEqual({
        name,
        type: 'tg',
        chat_id: tg.id,
        need_delete_after_end_of_day: true,
      });
      revision++;
    }
    return r.fulfill({
      headers,
      json: {
        id,
        name,
        actions,
        revision,
        type: 'tg',
        usages: { reports: [] },
        chat_id: tg.id,
        need_delete_after_end_of_day: revision > 1,
        thread_id: view ? topic.thread_id : undefined,
        delivery_issue: view
          ? { reason: 'topic_closed', chat_id: tg.id }
          : { reason: 'unavailable' },
      },
    });
  });
  await page.route('**/api/v1/chats?*', (r) =>
    r.fulfill({ json: { total: 1, items: [{ ...tg, actions: { view, use: true } }] } }),
  );
  await page.route(topics, (r) =>
    r.fulfill({ json: { ...topicList, items: [{ ...topic, closed: true }] } }),
  );
  await page.goto('/recipients/' + id);
  await expect(page.getByText(/Тема Telegram закрыта/)).toBeVisible();
  const cleanup = page.getByLabel('Очищать в конце дня');
  await cleanup.check();
  view = false;
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(page.getByText('Отправка приостановлена.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Открыть чат' })).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: 'Тема' })).toHaveCount(0);
  await expect(
    page.getByRole('combobox', { name: /^Чат/ }).locator('option:checked'),
  ).toContainText('отправка приостановлена');
  await expect(cleanup).toBeChecked();
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
});
