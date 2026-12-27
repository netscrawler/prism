import { test, expect } from '@playwright/test';
import { session, analysis } from './lua-fixture';
import { button, open } from './graph-fixture';
import { accountAction } from './account-menu';

const code = '-- Остаток 🐈\r\nlocal x = "Товар"\r\nlocal n = 42\r\n\r\n\r\n\r\n\r\nreturn )';
for (const label of ['Код Lua', 'Lua'])
  test('@D02 046 048 пример AvailableStock.lua · ' + label, async ({ page }) => {
    await page.route(analysis, (r) =>
      r.fulfill({
        json: {
          from: 0,
          to: 0,
          items: [],
          diagnostic: r.request().postDataJSON().code.endsWith(')')
            ? { line: 8, message: 'Ошибка синтаксиса.' }
            : undefined,
        },
      }),
    );
    if (label === 'Lua')
      await open(page, {
        nodes: [{ id: 'src', component: 'xf.lua', properties: { script: code } }],
      });
    else {
      await session(page);
      await page.goto('/scripts/new');
      await page.getByLabel(label, { exact: true }).fill(code);
    }
    const field = page.getByLabel(label, { exact: true });
    for (const theme of ['Тёмная', 'Светлая'] as const) {
      await accountAction(page, theme);
      await field.focus();
      await field.press('Control+Home');
      await field.press('Shift+ArrowRight');
      for (const expanded of [false, true]) {
        if (expanded) await button(page, 'Развернуть ' + label).click();
        const scope = expanded ? page.getByRole('dialog') : page;
        const view = scope.locator('[data-language=lua]');
        await expect(view).toBeVisible();
        const colors = new Set<string>();
        for (const token of ['keyword', 'comment', 'number', 'string']) {
          colors.add(
            await view
              .locator('[data-token=' + token + ']')
              .first()
              .evaluate((el) => getComputedStyle(el).color),
          );
        }
        expect(colors.size).toBe(4);
        const input = scope.getByLabel(label, { exact: true });
        await expect(input).toHaveJSProperty('selectionEnd', 1);
        const marked = view.locator('[data-marker]');
        await expect(marked).toHaveText('return )');
        await expect(marked).toHaveAttribute('data-marker', 'Ошибка синтаксиса.');
        await scope.getByRole('button', { name: 'Строка 8: Ошибка синтаксиса.' }).press('Enter');
        await expect(input).toBeFocused();
        await expect(input).toHaveJSProperty(
          'selectionStart',
          (await input.inputValue()).indexOf('return'),
        );
        await input.press('Control+Home');
        await input.press('Shift+ArrowRight');
        if (expanded) {
          await input.press('Shift+ArrowRight');
          await button(page, 'Свернуть').click();
          await expect(field).toHaveJSProperty('selectionEnd', 2);
          await expect(button(page, 'Развернуть ' + label)).toBeFocused();
        }
      }
    }
    await field.press('Control+End');
    await page.keyboard.insertText('я');
    await expect(field).toHaveValue(/я$/);
    await expect(page.locator('[data-marker]')).toHaveCount(0);
    await field.press('Control+z');
    await expect(field).toHaveValue(/\)$/);
  });

test('@D02 047 поздний ответ PostgreSQL и подсказки xf.sql не попадают в Lua', async ({ page }) => {
  const pg = '**/api/v1/editor/postgres/completions';
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  let finished!: () => void;
  const delivered = new Promise<void>((resolve) => {
    finished = resolve;
  });
  await page.route(pg, async (r) => {
    await gate;
    await r.fulfill({
      json: {
        from: 0,
        to: 3,
        items: ['SELECT', 'sales'].map((label) => ({ label, insert: label })),
      },
    });
    finished();
  });
  await page.route(analysis, (r) =>
    r.fulfill({ json: { from: 0, to: 3, items: [{ label: 'select', insert: 'select' }] } }),
  );
  await open(page, {
    nodes: [
      { id: 'pg', component: 'src.postgres', connection: 'db', properties: { query: '' } },
      { id: 'sql', component: 'xf.sql', properties: { sql: 'select * from sales' } },
      { id: 'script', component: 'xf.lua', properties: { script: '' } },
    ],
  });
  await button(page, 'Развернуть SQL').click();
  const pending = page.waitForRequest(pg);
  await page.getByRole('dialog').getByRole('textbox').fill('sel');
  await pending;
  await button(page, 'Свернуть').click();
  await button(page, 'Выбрать sql').click();
  await button(page, 'Развернуть SQL').click();
  await expect(button(page, '_params')).toBeVisible();
  await button(page, 'Свернуть').click();
  await button(page, 'JSON').click();
  await button(page, 'Схема').click();
  await button(page, 'Выбрать script').click();
  await button(page, 'Развернуть Lua').click();
  const dialog = page.getByRole('dialog');
  const field = dialog.getByRole('textbox');
  await field.fill('sel');
  await expect(dialog.getByRole('option')).toHaveText(['select']);
  release();
  await delivered;
  await expect(dialog.getByRole('option')).toHaveText(['select']);
  await expect(dialog.getByRole('group', { name: 'Подсказки' })).not.toContainText(
    /_params|sales|SELECT/,
  );
  await field.press('Enter');
  await expect(field).toHaveValue('select');
});

for (const [column, token] of [
  [1, 'r'],
  [8, ')'],
] as const)
  test('@D02 048 явный столбец ' + column + ' при записи Lua', async ({ page }) => {
    await session(page);
    await page.route(analysis, (r) => r.fulfill({ json: { from: 0, to: 0, items: [] } }));
    await page.route('**/api/v1/scripts', (r) =>
      r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [
            {
              path: '/code',
              code: 'lua_compile',
              message: 'Строка 2, столбец ' + column + ': syntax error',
            },
          ],
        },
      }),
    );
    await page.goto('/scripts/new');
    await page.getByLabel('Имя *').fill('stock');
    await page.getByLabel('Код Lua', { exact: true }).fill('-- Товар 🐈\nreturn )');
    await button(page, 'Создать').click();
    await expect(page.getByRole('dialog').locator('[data-marker] u')).toHaveText([token]);
  });
