import { accountAction } from './account-menu';
import { expect, test, type Route, type Page } from '@playwright/test';
import { button, open } from './graph-fixture';

import { id, api, session, editLua, analysis, mockLuaAnalysis } from './lua-fixture';

test.beforeEach(mockLuaAnalysis);

const script = {
  actions: { view: true, use: true, edit: true, manage: true },
  id,
  name: 'daily',
  revision: 1,
  usage: [
    { report_id: '00000000-0000-4000-8000-000000000003', report_name: 'Продажи', archived: true },
  ],
};
const code = 'return {}';

async function readonlyScript(page: Page) {
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({
      json: {
        ...script,
        actions: { view: true, use: true, edit: false, manage: false },
        code,
        comment: 'Текущая версия',
      },
      headers: { ETag: '"v1"' },
    }),
  );
}

test.beforeEach(async ({ page }) => {
  await page.route('**' + api + '*', (r) =>
    r.fulfill({ json: { items: [script], total: 1, limit: 50, offset: 0 } }),
  );
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({ json: { ...script, code }, headers: { ETag: '"v1"' } }),
  );
});

test('@F34 ошибка компиляции переводит курсор на строку и сохраняет ввод', async ({ page }) => {
  await session(page, 'admin');
  const draft = { name: 'weekly', code: '-- weekly\nreturn )', comment: 'Проба' };
  const message = 'Строка 2: syntax error';
  await page.route('**' + api, (r) => {
    if (r.request().method() !== 'POST') return r.fallback();
    if (r.request().postDataJSON().code === code)
      return r.fulfill({ status: 201, json: { ...script, name: draft.name, code } });
    expect(r.request().postDataJSON()).toEqual(draft);
    return r.fulfill({
      status: 422,
      json: {
        code: 422,
        error: 'validation_failed',
        message: 'Lua-скрипт не прошёл проверку.',
        request_id: 'req-1',
        fields: [{ path: '/code', code: 'lua_compile', message }],
      },
    });
  });
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({ headers: { ETag: '"1"' }, json: { ...script, name: draft.name, code } }),
  );
  await page.goto('/scripts');
  await expect(page.getByRole('heading', { name: 'Lua', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Создать скрипт' }).click();
  const field = page.getByLabel('Код Lua', { exact: true });
  await page.getByLabel('Имя').fill(draft.name);
  await field.fill(draft.code);
  await page.getByLabel('Комментарий').fill(draft.comment);
  await button(page, 'Создать').click();
  await expect(page.locator('main')).toContainText(
    'Ошибка синтаксиса Lua, строка 2. Проверьте код.',
  );
  const expanded = page.getByRole('dialog').getByLabel('Код Lua', { exact: true });
  await expect(expanded).toBeFocused();
  await expect(expanded).toHaveJSProperty('selectionStart', draft.code.indexOf('return'));
  await expect(expanded).toHaveValue(draft.code);
  await expect(page.getByRole('dialog').locator('[data-marker]')).toHaveText('return )');
  await expect(page.getByLabel('Комментарий')).toHaveValue(draft.comment);
  await expanded.fill(code);
  await expect(page.locator('[data-marker]')).toHaveCount(0);
  await button(page, 'Свернуть').click();
  await button(page, 'Создать').click();
  await expect(page.getByRole('heading', { name: draft.name })).toBeVisible();
  await expect(field).toHaveValue(code);
});

test('@F34 редактор читает скрипт и выбирает его в узле без записи в библиотеку', async ({
  page,
}) => {
  await readonlyScript(page);
  await open(page, {
    nodes: [{ id: 'step', component: 'xf.lua', properties: { script_name: '' } }],
  });
  await button(page, 'Выбрать step').click();
  await page
    .getByRole('region', { name: 'Свойства компонента' })
    .getByRole('link', { name: 'Библиотека Lua' })
    .click();
  await page.getByRole('link', { name: script.name, exact: true }).click();
  const field = page.getByLabel('Код Lua', { exact: true });
  await expect(field).toHaveValue(code);
  await expect(field).not.toBeEditable();
  await expect(page.getByText('Комментарий · Текущая версия')).toBeVisible();
  const version = {
    version: 1,
    author: { id, login: 'anna' },
    comment: null,
    created_at: '2026-12-01T00:00:00Z',
  };
  await page.route('**' + api + '/' + id + '/versions?*', (r) =>
    r.fulfill({ json: { items: [version], total: 1 } }),
  );
  await page.route('**' + api + '/' + id + '/versions/1', (r) =>
    r.fulfill({ json: { ...version, code } }),
  );
  await button(page, 'История версий').click();
  await button(page, 'Открыть версию 1').click();
  await expect(page.getByLabel('Код версии 1', { exact: true })).toHaveValue(code);
  await expect(page.getByRole('button', { name: /Сохранить|Удалить|Откатить/ })).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL('/scripts');
  await page.goBack();
  await button(page, 'Схема').click();
  await button(page, 'Выбрать step').click();
  await page.getByLabel('Скрипт библиотеки').selectOption(script.name);
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes[0].properties).toEqual(
    { script_name: script.name },
  );
});

test('@F34 ссылка архивного отчёта запрещает администратору удалять скрипт', async ({ page }) => {
  await session(page, 'admin');
  await page.goto('/scripts/' + id);
  const main = page.locator('main');
  await expect(main).toContainText('Продажи');
  await expect(main).toContainText(/архив/i);
  await expect(main.getByRole('button', { name: /Удалить/ })).toBeDisabled();
});

test('@F34 имя зарезервировано без учёта регистра', async ({ page }) => {
  await session(page, 'admin');
  let writes = 0;
  await page.route('**' + api, (r) => {
    writes++;
    expect(r.request().postDataJSON()).toMatchObject({ name: 'DAILY', code });
    return r.fulfill({ status: 409, json: { error: 'script_name_conflict' } });
  });
  await page.goto('/scripts/new');
  const name = page.getByLabel('Имя *');
  await name.fill('не имя');
  await button(page, 'Создать').click();
  await expect(name).toHaveAttribute('aria-invalid', 'true');
  await name.fill('DAILY');
  await page.getByLabel('Код Lua', { exact: true }).fill(code);
  await button(page, 'Создать').click();
  await expect(page.locator('main')).toContainText('после удаления');
  expect(writes).toBe(1);
});

test('@D01 № 159 пустой черновик остаётся в форме без запуска пробы', async ({ page }) => {
  await session(page);
  let trials = 0;
  await page.route(analysis + '/trial', (route) => {
    trials++;
    return route.abort();
  });
  const draft = '-- только комментарий';
  const empty = (route: Route) =>
    route.fulfill({
      status: 422,
      json: { error: 'validation_failed', fields: [{ path: '/code', code: 'empty_code' }] },
    });
  await page.route('**' + api, empty);
  await page.route('**' + api + '/' + id, (route) =>
    route.request().method() === 'PUT' ? empty(route) : route.fallback(),
  );
  for (const path of ['new', id]) {
    await page.goto('/scripts/' + path);
    if (path === 'new') await page.getByLabel('Имя *').fill('daily2');
    const field = page.getByLabel('Код Lua', { exact: true });
    await field.fill(draft);
    await button(page, path === 'new' ? 'Создать' : 'Сохранить').click();
    await expect(page.getByText('Добавьте инструкцию Lua.', { exact: false })).toBeVisible();
    await expect(field).toHaveValue(draft);
    await field.fill(code);
    await expect(page.getByText('Добавьте инструкцию Lua.', { exact: false })).toHaveCount(0);
  }
  const path = '**' + api + '/' + id;
  const old = {
    version: 1,
    author: { id, login: 'anna' },
    comment: null,
    created_at: '2026-12-01T00:00:00Z',
  };
  await page.route(path + '/versions?*', (route) =>
    route.fulfill({ json: { items: [old], total: 1 } }),
  );
  await page.route(path + '/versions/1', (route) =>
    route.fulfill({ json: { ...old, code: draft } }),
  );
  await page.route(path + '/rollback', empty);
  await button(page, 'История версий').click();
  await button(page, 'Открыть версию 1').click();
  await button(page, 'Откатить').click();
  await button(page, 'Откатить к версии 1').click();
  const historical = page.getByLabel('Код отката к версии 1', { exact: true });
  await expect(historical).toHaveValue(draft);
  await button(page, 'Код Lua').click();
  await expect(historical).toBeFocused();
  await expect(page.getByText('Добавьте инструкцию Lua.', { exact: false })).toBeVisible();
  await expect(button(page, 'Сохранить')).toBeDisabled();
  expect(trials).toBe(0);
});

test('@D01 № 160 очистка комментария, конфликт и повторная запись', async ({ page }) => {
  await session(page);
  const tags: string[] = [];
  await page.route('**' + api + '/' + id, (route) => {
    if (route.request().method() === 'PUT') {
      tags.push(route.request().headers()['if-match']!);
      expect(route.request().postDataJSON()).toEqual({ name: script.name, code });
      if (tags.length === 1)
        return route.fulfill({ status: 409, json: { error: 'version_conflict' } });
    }
    const revision = tags.length + 1;
    const comment = ['Исходный\nкомментарий', 'Правка коллеги', null][tags.length];
    return route.fulfill({
      json: { ...script, revision, code, comment },
      headers: { ETag: '"v' + revision + '"' },
    });
  });
  await page.goto('/scripts/' + id);
  const note = page.getByRole('textbox', { name: 'Комментарий', exact: true });
  const save = button(page, 'Сохранить');
  await expect(note).toHaveValue('Исходный\nкомментарий');
  await expect(save).toBeDisabled();
  await note.fill('Правка');
  await expect(save).toBeEnabled();
  await note.fill('Исходный\nкомментарий');
  await expect(save).toBeDisabled();
  await note.fill('');
  await save.click();
  await expect(page.locator('dd').first().locator('code')).toHaveText('Исходный\nкомментарий');
  await expect(page.locator('dd').filter({ hasNot: page.locator('details') })).toHaveText([
    'Пустая строка',
    'Правка коллеги',
    'Выберите вариант',
  ]);
  await page.getByLabel('Вариант · Комментарий').selectOption('local');
  await button(page, 'Применить перенос').click();
  await expect(note).toHaveValue('');
  expect(tags).toEqual(['"v1"']);
  await save.click();
  await expect(page.getByText('Скрипт сохранён.')).toBeVisible();
  await expect(save).toBeDisabled();
  await note.evaluate((el: HTMLTextAreaElement) => el.form!.requestSubmit());
  expect(tags).toEqual(['"v1"', '"v2"']);
});

for (const status of [409, 428, 503]) {
  test(
    '@G03 № 162 @F34 после ' + status + ' перенос требует выбора кода и отдельной записи',
    async ({ page }) => {
      await session(page, 'admin');
      const tags: string[] = [];
      const draft = { name: script.name, code: 'return 3', comment: 'Правка' };
      const revisions = status === 409 ? [code, 'return 2', 'return 4'] : [code, 'return 2'];
      const tag = (revision: number) => '"script:' + id + ':' + revision + '"';
      await page.route('**' + api + '/' + id, (r) => {
        if (r.request().method() === 'GET') {
          const revision = tags.length + 1;
          return r.fulfill({
            json: {
              ...script,
              revision,
              code: revisions[tags.length] ?? draft.code,
            },
            headers: { ETag: tag(revision) },
          });
        }
        tags.push(r.request().headers()['if-match']!);
        expect(r.request().postDataJSON()).toEqual(draft);
        return tags.length < revisions.length
          ? r.fulfill({ status, json: { error: status === 409 ? 'version_conflict' : 'error' } })
          : r.fulfill({ json: { ...script, ...draft, revision: tags.length + 1 } });
      });
      await page.goto('/scripts/' + id);
      const field = page.getByLabel('Код Lua', { exact: true });
      const comment = page.getByRole('textbox', { name: 'Комментарий', exact: true });
      await field.fill(draft.code);
      await comment.fill(draft.comment);
      const apply = button(page, 'Применить перенос');
      const choice = page.getByLabel('Вариант · Код Lua');
      const note = page.getByLabel('Вариант · Комментарий');
      for (let i = 1; i < revisions.length; i++) {
        await button(page, 'Сохранить').click();
        await expect(apply).toBeDisabled();
        await expect(page.getByText(revisions[i]!, { exact: true }).first()).toBeVisible();
        await note.selectOption('local');
        await expect(apply).toBeDisabled();
        await expect(field).toHaveValue(draft.code);
        await expect(comment).toHaveValue(draft.comment);
        await expect(button(page, 'Сохранить')).toBeDisabled();
        await choice.selectOption('local');
        await expect(apply).toBeEnabled();
        await expect(page.locator('dd').getByText(draft.code, { exact: true })).toHaveCount(2);
        await button(page, 'Отмена').click();
        await expect(apply).toBeDisabled();
        await expect(field).toHaveValue(draft.code);
        await choice.selectOption('server');
        await note.selectOption('server');
        await expect(apply).toBeDisabled();
        await choice.selectOption('local');
        await note.selectOption('local');
        await apply.click();
        await expect(apply).toHaveCount(0);
        expect(tags).toHaveLength(i);
        await button(page, 'К списку Lua').click();
        await button(page, 'Остаться').click();
      }
      await button(page, 'Сохранить').click();
      await expect(page.getByText('Скрипт сохранён.')).toBeVisible();
      expect(tags).toEqual(revisions.map((_, i) => tag(i + 1)));
    },
  );
}

test('@D03 № 071 @G03 № 162 отказ от кода и комментария требует подтверждения и не пишет на сервер', async ({
  page,
}) => {
  await session(page, 'admin');
  let writes = 0;
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        json: {
          ...script,
          revision: writes + 1,
          code: writes ? 'return 2' : code,
          comment: writes ? 'Актуальный' : null,
        },
        headers: { ETag: writes ? '"v2"' : '"v1"' },
      });
    writes++;
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto('/scripts/' + id);
  const field = page.getByLabel('Код Lua', { exact: true });
  const comment = page.getByRole('textbox', { name: 'Комментарий', exact: true });
  await field.fill('return 3');
  await comment.fill('Исправление');
  const params = page.getByLabel('Параметры (JSON)');
  await button(page, 'Выполнить скрипт').click();
  await params.fill('{"k":3}');
  await button(page, 'Свернуть').click();
  await button(page, 'Сохранить').click();
  await page.getByLabel('Вариант · Код Lua').selectOption('local');
  await field.fill('return 5');
  await expect(button(page, 'Применить перенос')).toBeDisabled();
  await button(page, 'Отказаться от своих правок').click();
  await button(page, 'Отмена').click();
  await expect(field).toHaveValue('return 5');
  await expect(comment).toHaveValue('Исправление');
  await button(page, 'Выполнить скрипт').click();
  await expect(params).toHaveValue('{"k":3}');
  await button(page, 'Свернуть').click();
  await button(page, 'Отказаться от своих правок').click();
  await button(page, 'Подтвердить отказ').click();
  await expect(field).toHaveValue('return 2');
  await expect(comment).toHaveValue('Актуальный');
  await button(page, 'Выполнить скрипт').click();
  await expect(params).toHaveValue('{}');
  await button(page, 'Свернуть').click();
  await expect(button(page, 'Сохранить')).toBeDisabled();
  await button(page, 'К списку Lua').click();
  await expect(page).toHaveURL('/scripts');
  expect(writes).toBe(1);
});

test('@D01 № 161 @F34 история, сравнение в обе стороны и откат новой версией', async ({ page }) => {
  await session(page, 'admin');
  const path = '**' + api + '/' + id;
  const versions = [code, 'return 2'];
  const metadata = (version: number) => ({
    version,
    author: { id, login: 'anna' },
    comment: 'Версия ' + version,
    rollback_from: version > 2 ? version - 2 : null,
    created_at: '2026-12-01T00:00:00Z',
  });
  await page.route(path, (r) =>
    r.fulfill({
      json: { ...script, revision: versions.length, code: versions.at(-1) },
      headers: { ETag: '"v' + versions.length + '"' },
    }),
  );
  await page.route(path + '/versions?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    expect(params.get('offset')).toBe('0');
    return r.fulfill({
      json: { total: versions.length, items: versions.map((_, i) => metadata(i + 1)).reverse() },
    });
  });
  let release!: () => void;
  const delayed = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(path + '/versions/*', async (r) => {
    const version = Number(r.request().url().split('/').pop());
    if (version === 2) await delayed;
    await r.fulfill({ json: { ...metadata(version), code: versions[version - 1] } });
  });
  const requests: string[] = [];
  await page.route(path + '/diff?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    const from = Number(params.get('from')),
      to = Number(params.get('to'));
    requests.push(from + '→' + to);
    const old_value = versions[from - 1],
      new_value = versions[to - 1];
    return r.fulfill({
      json: {
        changes:
          old_value === new_value
            ? []
            : [{ path: '/code', old_value, new_value, old_present: true, new_present: true }],
      },
    });
  });
  await page.route(path + '/rollback', (r) => {
    const target = versions.length - 1;
    expect(r.request().headers()['if-match']).toBe('"v' + versions.length + '"');
    expect(r.request().postDataJSON()).toEqual({ version: target });
    versions.push(versions[target - 1]!);
    return r.fulfill({ json: { ...script, revision: versions.length, code: versions.at(-1) } });
  });
  await page.goto('/scripts/' + id);
  await button(page, 'История версий').click();
  const started = page.waitForRequest(path + '/versions/2');
  await button(page, 'Открыть версию 2').click();
  await started;
  await button(page, 'Открыть версию 1').click();
  const historical = page.getByLabel('Код версии 1', { exact: true });
  await expect(historical).toHaveValue(code);
  release();
  await page.getByLabel('Из версии 2', { exact: true }).check();
  await page.getByLabel('В версию 1', { exact: true }).check();
  await expect(page.getByText('return 2', { exact: true }).last()).toBeVisible();
  expect(requests).toEqual(['2→1']);
  await expect(historical).toHaveValue(code);
  const comment = page.getByLabel('Комментарий');
  await comment.fill('ещё не сохранено');
  await expect(button(page, 'Откатить')).toBeDisabled();
  await comment.fill('');
  await button(page, 'Откатить').click();
  await expect(button(page, 'Отмена')).toBeFocused();
  await button(page, 'Откатить к версии 1').click();
  await expect(page.getByLabel('Код Lua', { exact: true })).toHaveValue(code);
  await expect(button(page, 'Сохранить')).toBeDisabled();
  const source = page.getByRole('link', { name: 'Откат к версии 1' });
  await expect(source.locator('..')).toContainText('Версия 3');
  await source.press('Enter');
  await expect(historical).toHaveValue(code);
  await page.getByLabel('Из версии 1', { exact: true }).check();
  await page.getByLabel('В версию 3', { exact: true }).check();
  await expect(page.locator('main')).toContainText('Код не изменился');
  await button(page, 'Открыть версию 2').click();
  await expect(page.getByLabel('Код версии 2', { exact: true })).toHaveValue('return 2');
  await button(page, 'Откатить').click();
  await button(page, 'Откатить к версии 2').click();
  await expect(page.getByLabel('Код Lua', { exact: true })).toHaveValue('return 2');
  await page.getByLabel('Из версии 2', { exact: true }).check();
  await page.getByLabel('В версию 4', { exact: true }).check();
  await expect(page.locator('main')).toContainText('Код не изменился');
  await page.getByRole('link', { name: 'Откат к версии 1' }).click();
  await expect(historical).toHaveValue(code);
  await page.getByRole('link', { name: 'Откат к версии 2' }).press('Enter');
  await expect(page.getByLabel('Код версии 2', { exact: true })).toHaveValue('return 2');
  await expect(page.getByLabel('Из версии 2', { exact: true })).toBeChecked();
  await expect(page.getByLabel('В версию 4', { exact: true })).toBeChecked();
  expect(requests).toEqual(['2→1', '1→3', '2→4']);
});

test('@F34 создание и удаление обновляют список и варианты в графе, запуск блокирует удаление', async ({
  page,
}) => {
  await open(page, {
    nodes: [{ id: 'step', component: 'xf.lua', properties: { script_name: '' } }],
  });
  await session(page, 'admin');
  let exists = false;
  let deletes = 0;
  const path = '**' + api + '/' + id;
  const item = { ...script, usage: [] };
  const link = page.getByRole('link', { name: script.name, exact: true });
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: [],
        scripts: exists ? [script.name] : [],
        script_actions: exists ? { daily: script.actions } : {},
        secrets: [],
      },
    }),
  );
  await page.route('**' + api + '*', (r) => {
    if (r.request().method() === 'POST') {
      exists = true;
      return r.fulfill({ status: 201, json: { ...item, code } });
    }
    return r.fulfill({ json: { total: Number(exists), items: exists ? [item] : [] } });
  });
  await page.route(path, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ json: { ...item, code }, headers: { ETag: '"script:1"' } });
    expect(r.request().method()).toBe('DELETE');
    expect(r.request().headers()['if-match']).toBe('"script:1"');
    deletes++;
    if (deletes === 1)
      return r.fulfill({
        status: 409,
        json: { error: 'resource_in_use', dependencies: [{ type: 'run', id }], truncated: true },
      });
    exists = false;
    return r.fulfill({ status: 204 });
  });
  async function graph() {
    await button(page, 'Схема').click();
    await button(page, 'Выбрать step').click();
    await expect(
      page.getByLabel('Скрипт библиотеки').getByRole('option', { name: script.name, exact: true }),
    ).toHaveCount(Number(exists));
  }
  const library = page
    .getByRole('region', { name: 'Свойства компонента' })
    .getByRole('link', { name: 'Библиотека Lua' });
  await page.reload();
  await graph();
  await library.click();
  await page.getByRole('link', { name: 'Создать скрипт' }).click();
  await page.getByLabel('Имя *').fill(script.name);
  await page.getByLabel('Код Lua', { exact: true }).fill(code);
  await button(page, 'Создать').click();
  await expect(page.getByRole('heading', { name: script.name })).toBeVisible();
  await button(page, 'К списку Lua').click();
  await expect(link).toBeVisible();
  await page.goBack();
  await graph();
  await library.click();
  await link.click();
  await button(page, 'Удалить').click();
  await expect(button(page, 'Отмена')).toBeFocused();
  await button(page, 'Отмена').click();
  expect(deletes).toBe(0);
  await button(page, 'Удалить').click();
  await button(page, 'Удалить скрипт').click();
  await expect(page.getByRole('link', { name: 'Запуск ' + id })).toHaveAttribute(
    'href',
    '/runs/' + id,
  );
  await expect(page.locator('main')).toContainText('Показаны не все зависимости');
  await button(page, 'Удалить').click();
  await button(page, 'Удалить скрипт').click();
  await expect(page.getByText('Скриптов пока нет.')).toBeVisible();
  expect(deletes).toBe(2);
  await page.goBack();
  await graph();
});

for (const choice of ['назад', 'сохранить', 'уйти']) {
  test('@F34 @G02 № 042 одно предупреждение для скрипта и отчёта · ' + choice, async ({ page }) => {
    await open(page, {
      nodes: [{ id: 'step', component: 'xf.lua', properties: { script_name: '' } }],
    });
    await session(page, 'admin');
    await page.reload();
    await button(page, 'Схема').click();
    await button(page, 'Выбрать step').click();
    await page.getByLabel('Скрипт библиотеки').selectOption(script.name);
    await page
      .getByRole('region', { name: 'Свойства компонента' })
      .getByRole('link', { name: 'Библиотека Lua' })
      .click();
    await page.getByRole('link', { name: script.name, exact: true }).click();
    const field = page.getByLabel('Код Lua', { exact: true });
    await field.fill('return 42');
    const dialog = page.getByRole('dialog');
    await page.goBack();
    await dialog.getByText('Остаться').click();
    const losses = 'Вы потеряете правки скрипта и черновик отчёта.';
    if (choice === 'назад') {
      await accountAction(page, 'Выйти');
      await expect(dialog).toContainText(losses);
      await dialog.getByText('Остаться').click();
    }
    const report = page.getByRole('link', { name: 'Продажи', exact: true });
    await report.click();
    await expect(dialog).toContainText(losses);
    const save = dialog.getByRole('button', { name: /без сохранения .*к сохранению отчёта/i });
    await expect(save).toBeVisible();
    if (choice === 'сохранить') {
      await save.click();
      await expect(page.getByText('Сохранить версию', { exact: true })).toBeVisible();
      return;
    }
    if (choice === 'уйти') {
      await dialog.getByText('Уйти без сохранения', { exact: true }).click();
      await expect(page).toHaveURL(new RegExp('/reports/' + script.usage[0]!.report_id));
      await expect(dialog).toHaveCount(0);
      return;
    }
    await dialog.getByText('Остаться').click();
    await expect(report).toBeFocused();
    await expect(field).toHaveValue('return 42');
    await page.goBack();
    await expect(save).toHaveCount(0);
    await dialog.getByText('Уйти без сохранения', { exact: true }).click();
    await expect(page).toHaveURL(/\/scripts$/);
    await page.goBack();
    await expect(button(page, 'Выбрать step')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByLabel('Скрипт библиотеки')).toHaveValue(script.name);
  });
}

test('@F34 конфликт удаления без локальных правок принимает свежий код и ETag', async ({
  page,
}) => {
  await session(page, 'admin');
  let reads = 0;
  const tags: string[] = [];
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'GET') {
      reads++;
      if (reads === 2) return r.fulfill({ status: 503, json: {} });
      return r.fulfill({
        json: { ...script, usage: [], revision: reads, code: 'return ' + reads },
        headers: { ETag: '"v' + reads + '"' },
      });
    }
    tags.push(r.request().headers()['if-match']!);
    return tags.length === 1
      ? r.fulfill({ status: 409, json: { error: 'version_conflict' } })
      : r.fulfill({ status: 204 });
  });
  await page.goto('/scripts/' + id);
  await button(page, 'Удалить').click();
  await button(page, 'Удалить скрипт').click();
  const retry = button(page, 'Повторить загрузку');
  await expect(retry).toBeVisible();
  await expect(button(page, 'Удалить')).toBeDisabled();
  await retry.click();
  await button(page, 'Принять актуальную версию').click();
  await expect(page.getByLabel('Код Lua', { exact: true })).toHaveValue('return 3');
  expect(tags).toEqual(['"v1"']);
  await button(page, 'Удалить').click();
  await button(page, 'Удалить скрипт').click();
  await expect(page).toHaveURL('/scripts');
  expect(tags).toEqual(['"v1"', '"v3"']);
});

test('@R26 создание и возврат к списку Lua', async ({ page }) => {
  await session(page, 'admin');
  await page.goto('/scripts');
  const create = page.getByRole('link', { name: 'Создать скрипт' });
  await create.click();
  await expect(page).toHaveURL('/scripts/new');
  await expect(page.getByRole('banner')).toContainText('Библиотека элементов / Lua');
  await expect(page.getByRole('heading', { name: 'Новый скрипт Lua' })).toBeVisible();
  await button(page, 'К списку Lua').click();
  await expect(create).toBeFocused();
});

for (const [path, width] of [
  ['new', 360],
  [id, 1280],
] as const) {
  test('@R26 порядок полей и подсказка Lua при ширине ' + width, async ({ page }) => {
    await session(page, 'admin');
    await page.setViewportSize({ width, height: 800 });
    await page.goto('/scripts/' + path);
    const comment = page.getByLabel('Комментарий');
    if (path === 'new') {
      await expect(page.getByText('После создания изменить имя нельзя.')).toBeVisible();
      await page.getByLabel('Имя *').press('Tab');
      await expect(comment).toBeFocused();
    } else {
      await expect(page.getByRole('heading', { name: script.name })).toBeVisible();
      await expect(page.getByLabel('Имя *')).toHaveCount(0);
    }
    const field = page.getByLabel('Код Lua', { exact: true });
    const note = 'Проверка компилирует код без исполнения.';
    const hint = page.getByText(note, { exact: true });
    await expect(hint).toHaveCount(1);
    const label = page.getByText('Код Lua *', { exact: true });
    const bounds = await hint.boundingBox();
    expect((await label.boundingBox())!.y).toBeGreaterThan((await comment.boundingBox())!.y);
    expect(bounds!.y).toBeGreaterThan((await label.boundingBox())!.y);
    expect(bounds!.y + bounds!.height).toBeLessThanOrEqual((await field.boundingBox())!.y);
    await expect(field).toHaveAccessibleDescription(note);
    await comment.press('Tab');
    await expect(field).toBeFocused();
    await page.keyboard.press('Tab');
    const expand = button(page, 'Развернуть Код Lua');
    await expect(expand).toBeFocused();
    await expand.press('Enter');
    await expect(page.getByRole('dialog')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(expand).toBeFocused();
    await button(page, 'К списку Lua').click();
    await expect(page).toHaveURL('/scripts');
  });
}

for (const path of ['new', id]) {
  test('@R27 двенадцать строк и форматирование в форме ' + path, async ({ page }) => {
    await session(page, 'admin');
    await page.setViewportSize({ width: 1338, height: 1040 });
    await page.goto('/scripts/' + path);
    const field = page.getByLabel('Код Lua', { exact: true });
    if (path === id) await accountAction(page, 'Светлая');
    await field.fill(Array(12).fill('-- строка').join('\n'));
    const height = await field.evaluate((el) => [el.clientHeight, el.scrollHeight]);
    expect.soft(height[0]).toBe(height[1]);
    await expect(button(page, 'Форматировать')).toBeInViewport();
    const save = button(page, path === 'new' ? 'Создать' : 'Сохранить');
    await expect(save).toBeInViewport();
    await page.setViewportSize({ width: 360, height: 640 });
    await expect.poll(() => field.evaluate((el) => el.clientHeight)).toBeLessThan(height[0]!);
    await save.scrollIntoViewIfNeeded();
    await expect(save).toBeInViewport();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  });
}

for (const theme of ['Тёмная', 'Светлая'] as const) {
  test('@R27 правка Lua в обоих размерах · ' + theme, async ({ page }) => {
    await session(page, 'admin');
    await page.setViewportSize({ width: 1338, height: 1040 });
    await page.goto('/scripts/new');
    await accountAction(page, theme);
    await editLua(page, 'Код Lua');
  });
}

async function holdFormat(page: Page) {
  let hold!: (r: Route) => void;
  const delayed = new Promise<Route>((resolve) => {
    hold = resolve;
  });
  await page.route(analysis, (r) =>
    r.request().postDataJSON().format
      ? hold(r)
      : r.fulfill({ json: { from: 0, to: 0, items: [] } }),
  );
  await button(page, 'Форматировать').click();
  return delayed;
}

test('@R27 запоздалое форматирование и отказ не заменяют ввод', async ({ page }) => {
  await session(page, 'admin');
  await page.goto('/scripts/new');
  const field = page.getByLabel('Код Lua', { exact: true });
  await field.fill('return 1');
  const route = await holdFormat(page);
  await field.fill('return 2');
  await route.fulfill({ json: { from: 0, to: 0, items: [], formatted: 'return 1' } });
  await page.route(analysis, (r) => r.fulfill({ status: 503 }));
  await button(page, 'Форматировать').click();
  await expect(page.getByText('Форматирование недоступно.')).toBeVisible();
  await field.press('3');
  await expect(field).toHaveValue('return 23');
});

test('@R27 отзыв прав во время форматирования оставляет только чтение', async ({ page }) => {
  await session(page, 'admin');
  await page.goto('/scripts/' + id);
  const route = await holdFormat(page);
  await readonlyScript(page);
  await session(page, 'editor');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  const field = page.getByLabel('Код Lua', { exact: true });
  await expect(field).not.toBeEditable();
  await route.fulfill({ json: { from: 0, to: 0, items: [], formatted: 'return 123' } });
  const requests: string[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/editor/lua')) requests.push(r.url());
  });
  await button(page, 'Развернуть Код Lua').click();
  await expect(button(page, 'Форматировать')).toHaveCount(0);
  await expect(page.getByRole('dialog').getByRole('textbox')).toHaveValue(code);
  await button(page, 'Свернуть').click();
  await expect(page.locator('dialog')).toHaveCount(0);
  await expect(field).toHaveValue(code);
  expect(requests).toEqual([]);
});

test('@R27 форматирование при 413 показывает лимит, сохраняет ввод', async ({ page }) => {
  await session(page, 'admin');
  await page.goto('/scripts/new');
  const field = page.getByLabel('Код Lua', { exact: true });
  await field.fill(code);
  const route = await holdFormat(page);
  await route.fulfill({
    status: 413,
    json: {
      code: 413,
      error: 'body_too_large',
      message: 'private-script',
      request_id: 'req-lua-size',
    },
  });
  const alert = page.getByRole('alert');
  await expect(alert).toContainText('256 КиБ');
  await expect(alert).not.toContainText('req-lua-size');
  await expect(alert).not.toContainText('private-script');
  await expect(button(page, 'Скопировать код запроса')).toHaveCount(0);
  await expect(field).toHaveValue(code);
  await field.press('Space');
  await expect(alert).toHaveCount(0);
});

for (const role of ['admin', 'editor']) {
  test('@D03 № 049 @R28 два примера и ошибка без записи Lua · ' + role, async ({ page }) => {
    if (role === 'editor') await readonlyScript(page);
    await session(page, role);
    if (role === 'admin') await page.setViewportSize({ width: 360, height: 800 });
    const writes: string[] = [];
    const requests: unknown[] = [];
    page.on('request', (req) => {
      if (req.method() !== 'GET' && !req.url().includes('/editor/lua')) writes.push(req.url());
    });
    await page.route('**/api/v1/editor/lua/trial', (route) => {
      const body = route.request().postDataJSON();
      requests.push(body);
      return route.fulfill({
        json:
          body.params.k === 0
            ? { diagnostic: { line: 2, message: 'Ошибка исполнения' } }
            : {
                outputs: {
                  total: {
                    columns: [{ name: 'sum', type: 'integer' }],
                    rows: [[body.params.k * 2]],
                  },
                },
              },
      });
    });
    await page.goto('/scripts/' + id);
    const start = button(page, 'Выполнить скрипт');
    await expect(start).toBeVisible();
    await start.press('Enter');
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByLabel('Параметры (JSON)')).toBeVisible();
    expect(requests).toEqual([]);
    const field = dialog.getByLabel('Код Lua', { exact: true });
    await button(page, 'Добавить входную таблицу').click();
    const name = dialog.getByLabel('Имя таблицы 1');
    await name.fill('sales');
    await name.press('Enter');
    await dialog.getByLabel('Записи 1 (JSON)').fill('[{"amount":7}]');
    await button(page, 'Добавить входную таблицу').click();
    await dialog.getByLabel('Имя таблицы 2').fill('stock');
    const trial = '-- проба\nreturn {total={{sum=params.k*2}}}';
    await field.fill(trial);
    const params = dialog.getByLabel('Параметры (JSON)');
    for (const k of [3, 5, 0]) {
      const json = JSON.stringify({ k });
      await params.fill(json);
      await button(page, 'Выполнить скрипт').click();
      if (k) {
        await expect(dialog.getByRole('cell')).toHaveText(String(k * 2));
        await expect(dialog.getByRole('cell')).toBeInViewport();
      } else await expect(dialog.getByRole('alert')).toHaveText('Строка 2: Ошибка исполнения');
      await expect(params).toHaveValue(json);
      await expect(field).toHaveValue(trial);
    }
    await button(page, 'Свернуть').click();
    await expect(page.locator('dialog[aria-label="Код Lua"]')).toHaveCount(0);
    await expect(page.getByLabel('Код Lua', { exact: true })).toHaveValue(
      role === 'admin' ? trial : code,
    );
    await expect(start).toBeFocused();
    expect(requests).toEqual(
      [3, 5, 0].map((k) => ({
        code: trial,
        inputs: { sales: [{ amount: 7 }], stock: [] },
        params: { k },
      })),
    );
    expect(writes).toEqual([]);
  });
}

test('@R28 правка и отзыв доступа исключают поздний результат', async ({ page }) => {
  await readonlyScript(page);
  await session(page, 'editor');
  const held: Route[] = [];
  await page.route('**/api/v1/editor/lua/trial', (route) => {
    held.push(route);
  });
  await page.goto('/scripts/' + id);
  await button(page, 'Развернуть Код Lua').click();
  await button(page, 'Пробная копия').click();
  await button(page, 'Выполнить скрипт').click();
  await expect.poll(() => held.length).toBe(1);
  await page.getByRole('dialog').getByLabel('Код Lua', { exact: true }).fill('return { }');
  const late = { json: { diagnostic: { message: 'Задержанный ответ' } } };
  await held[0]!.fulfill(late);
  await button(page, 'Выполнить скрипт').click();
  await expect.poll(() => held.length).toBe(2);
  await session(page, 'viewer');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.locator('dialog')).toHaveCount(0);
  await held[1]!.fulfill(late);
  await expect(page.getByText('Задержанный ответ')).toHaveCount(0);
  await expect(page.getByLabel('Код Lua', { exact: true })).toHaveCount(0);
  await page.reload();
  await expect(button(page, 'Развернуть Код Lua')).toHaveCount(0);
});

test('@R28 лимиты пробы сохраняют ввод', async ({ page }) => {
  await session(page, 'admin');
  await page.goto('/scripts/new');
  await button(page, 'Развернуть Код Lua').click();
  await button(page, 'Данные для пробы').click();
  const dialog = page.getByRole('dialog');
  const params = dialog.getByLabel('Параметры (JSON)');
  await params.fill('{"k":7}');
  for (const status of [422, 413]) {
    await page.route('**/api/v1/editor/lua/trial', (route) =>
      route.fulfill({
        status,
        json: {
          code: status,
          error: status === 422 ? 'validation_failed' : 'body_too_large',
          message: 'private-script',
          request_id: 'req-' + status,
        },
      }),
    );
    await button(page, 'Выполнить скрипт').click();
    const alert = dialog.getByRole('alert');
    await expect(alert).not.toContainText('req-' + status);
    await expect(alert).toContainText(status === 422 ? '10 000 ячеек' : '256 КиБ');
    await expect(alert).not.toContainText('private-script');
    await expect(params).toHaveValue('{"k":7}');
  }
});

test('@G09 использование в узле без просмотра кода, отзыв при том же профиле', async ({ page }) => {
  await open(page, {
    nodes: [{ id: 'step', component: 'xf.lua', properties: { script_name: '' } }],
  });
  await button(page, 'Выбрать step').click();
  let granted = true;
  const requests: string[] = [];
  page.on('request', (req) => {
    if (req.url().includes(api)) requests.push(req.url());
  });
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: [],
        secrets: [],
        scripts: granted ? ['only.lua'] : [],
        script_actions: granted
          ? { 'only.lua': { view: false, use: true, edit: false, manage: false } }
          : {},
      },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  const select = page.getByLabel('Скрипт библиотеки');
  await select.selectOption('only.lua');
  await expect(page.getByText('Можно использовать без просмотра кода.')).toBeVisible();
  await expect(page.getByLabel('Код Lua', { exact: true })).toHaveCount(0);
  granted = false;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(select.getByRole('option', { name: 'Недоступен · only.lua' })).toBeDisabled();
  await expect(page.getByText('Можно использовать без просмотра кода.')).toHaveCount(0);
  expect(requests).toEqual([]);
});

test('@C01 № 070 Lua — одна версия и выбор с разных страниц', async ({ page }) => {
  await session(page, 'admin');
  const path = '**' + api + '/' + id;
  let total = 1;
  const requests: string[] = [];
  await page.route(path, (r) =>
    r.fulfill({
      headers: { ETag: '"v' + total + '"' },
      json: { ...script, revision: total, code },
    }),
  );
  await page.route(path + '/versions?*', (r) => {
    const offset = Number(new URL(r.request().url()).searchParams.get('offset'));
    const items = Array.from({ length: Math.min(50, total - offset) }, (_, i) => ({
      version: total - i - offset,
      author: { id, login: 'anna' },
      comment: '',
      rollback_from: total - i - offset === 51 ? 1 : null,
      created_at: '2026-12-01T00:00:00Z',
    }));
    return r.fulfill({ json: { total, items } });
  });
  await page.route(path + '/diff?*', (r) => {
    const q = new URL(r.request().url()).searchParams;
    requests.push(q.get('from') + '→' + q.get('to'));
    return r.fulfill({ json: { changes: [] } });
  });
  await page.goto('/scripts/' + id);
  await button(page, 'История версий').click();
  await expect(button(page, 'Открыть версию 1')).toBeVisible();
  const history = page.getByRole('region', { name: 'История версий' });
  await expect(history.getByRole('radio')).toHaveCount(0);
  await expect(history.getByRole('link')).toHaveCount(0);
  await page.route(path + '/versions/1', (route) =>
    route.fulfill({ json: { version: 1, code, rollback_from: null } }),
  );
  total = 51;
  await page.reload();
  await button(page, 'История версий').click();
  await history.getByLabel('В версию 2', { exact: true }).check();
  await expect(history.getByLabel('Из версии 2', { exact: true })).toBeDisabled();
  await button(page, 'Далее').click();
  await history.getByLabel('Из версии 1', { exact: true }).check();
  await expect(history.getByLabel('В версию 1', { exact: true })).toBeDisabled();
  await expect(history).toContainText('Код не изменился');
  await button(page, 'Назад').click();
  await expect(history.getByLabel('Из версии 2', { exact: true })).toBeDisabled();
  await history.getByRole('link', { name: 'Откат к версии 1' }).click();
  await expect(history.getByLabel('Код версии 1', { exact: true })).toHaveValue(code);
  await button(page, 'Поменять местами').click();
  await expect(history).toContainText('Сравнение версий 2 → 1');
  await expect(history).toContainText('Код не изменился');
  expect(requests).toEqual(['1→2', '2→1']);
});

test('@D03 № 045 из панели отчётов к версии и обратно', async ({ page }) => {
  await session(page, 'admin');
  const path = '**' + api + '/' + id;
  const version = {
    version: 1,
    author: { id, login: 'anna' },
    comment: null,
    created_at: '2026-12-01T00:00:00Z',
  };
  await page.route(path + '/versions?*', (r) =>
    r.fulfill({ json: { items: [version], total: 1 } }),
  );
  await page.route(path + '/versions/1', (r) => r.fulfill({ json: { ...version, code } }));
  for (const length of [0, 80]) {
    const usage = Array.from({ length }, (_, i) => ({
      report_id: String(i),
      report_name: 'Отчёт ' + i,
      archived: false,
    }));
    await page.route(path, (r) =>
      r.fulfill({ json: { ...script, usage, code }, headers: { ETag: '"1"' } }),
    );
    await page.goto('/scripts/' + id);
    const field = page.getByLabel('Код Lua', { exact: true });
    await field.fill('-- draft');
    const toggle = page.locator('aside').getByRole('button', { name: 'История версий' });
    await expect(toggle).toBeInViewport();
    await expect(button(page, 'История версий')).toHaveCount(1);
    await toggle.press('Enter');
    await expect(button(page, 'Закрыть историю')).toBeFocused();
    await button(page, 'Открыть версию 1').click();
    await expect(page.getByLabel('Код версии 1', { exact: true })).toHaveValue(code);
    await button(page, 'Закрыть историю').press('Enter');
    await expect(toggle).toBeFocused();
    await expect(field).toHaveValue('-- draft');
  }
});

test('@D03 № 049 071 повтор пробы нового скрипта с теми же данными', async ({ page }) => {
  await session(page, 'admin');
  const calls: unknown[] = [];
  await page.route('**/api/v1/editor/lua/trial', (r) => {
    calls.push(r.request().postDataJSON());
    return r.fulfill({ json: { outputs: {} } });
  });
  await page.goto('/scripts/new');
  const field = page.getByLabel('Код Lua', { exact: true });
  await field.fill(code);
  const panel = button(page, 'Данные для пробы');
  await button(page, 'Развернуть Код Lua').click();
  await panel.click();
  await button(page, 'Добавить входную таблицу').click();
  const sales = page.getByLabel('Имя таблицы 1');
  const rows = page.getByLabel('Записи 1 (JSON)');
  const params = page.getByLabel('Параметры (JSON)');
  await sales.fill('sales');
  await rows.fill('[{"amount":7}]');
  await params.fill('{"k":3}');
  const empty = page.getByText('Нет выходных таблиц.');
  for (const text of [code, code, 'return { }']) {
    await expect(sales).toHaveValue('sales');
    await expect(rows).toHaveValue('[{"amount":7}]');
    await expect(params).toHaveValue('{"k":3}');
    await expect(empty).toHaveCount(0);
    await button(page, 'Выполнить скрипт').click();
    await expect(empty).toBeVisible();
    expect(calls.at(-1)).toEqual({
      code: text,
      inputs: { sales: [{ amount: 7 }] },
      params: { k: 3 },
    });
    await button(page, 'Свернуть').click();
    await expect(page.locator('dialog')).toHaveCount(0);
    if (calls.length === 1) {
      await button(page, 'Выполнить скрипт').click();
    } else {
      if (calls.length === 2) await field.fill('return { }');
      await button(page, 'Развернуть Код Lua').click();
      await panel.click();
    }
  }
  await panel.click();
  await panel.click();
  await expect(sales).toHaveValue('sales');
  expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]))).not.toContain(
    'sales',
  );
});

test('@D03 № 071 отмена сохраняет пример, отзыв правки его очищает', async ({ page }) => {
  await session(page, 'editor');
  const held: Route[] = [];
  await page.route('**/api/v1/editor/lua/trial', (r) => {
    held.push(r);
  });
  await page.goto('/scripts/' + id);
  const run = button(page, 'Выполнить скрипт');
  await run.click();
  const params = page.getByLabel('Параметры (JSON)');
  await params.fill('{"k":3}');
  await run.click();
  await expect.poll(() => held.length).toBe(1);
  await button(page, 'Отменить выполнение').click();
  await held[0]!.fulfill({ json: { outputs: {} } });
  await expect(params).toHaveValue('{"k":3}');
  await expect(page.getByText('Нет выходных таблиц.')).toHaveCount(0);
  await readonlyScript(page);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Комментарий · Текущая версия')).toBeVisible();
  await expect(page.locator('dialog')).toHaveCount(0);
  await expect(page.getByLabel('Код Lua', { exact: true })).not.toBeEditable();
  await run.click();
  await expect(params).toHaveValue('{}');
});
