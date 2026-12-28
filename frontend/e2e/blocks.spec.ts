import { accountAction } from './account-menu';
import { expect, test, type Page } from '@playwright/test';
import { contracts, openEditor } from './contracts';

const button = (page: Page, name: string | RegExp) =>
  page.getByRole('button', { name, exact: true });
async function open(page: Page, archived = false, extra: object = {}, table: object = {}) {
  await contracts(page);
  await openEditor(
    page,
    [
      {
        id: 'sales',
        component: 'xf.lua',
        inputs: ['trend'],
        properties: {
          script_name: 'daily',
          outputs: [
            {
              name: 'sales',
              columns: ['rate', 'paid', 'sent', 'day'].map((name) => ({ name, type: 'integer' })),
            },
            { name: 'За  месяц', columns: [] },
            { name: 'params', columns: [{ name: 'за месяц', type: 'integer' }] },
          ],
        },
      },
      {
        id: 'trend',
        component: 'src.http',
        properties: { card_uuid: 'https://example.test/trend' },
      },
      {
        id: 'result',
        component: 'snk.report',
        inputs: ['sales', 'trend'],
        properties: {
          title: 'Итоги',
          formats: ['html'],
          layout: {
            page: { orientation: 'portrait' },
            rows: [
              {
                blocks: [
                  { id: 'value', type: 'metric', w: 6, table: 'sales', field: 'rate', ...extra },
                  {
                    id: 'data',
                    type: 'table',
                    w: 6,
                    table: 'sales',
                    on_click: { action: 'url', url: 'https://example.test' },
                    ...table,
                  },
                ],
              },
              { blocks: [{ id: 'note', type: 'text', w: 12, text: 'Итог' }] },
            ],
          },
        },
      },
    ],
    archived,
  );
  await button(page, 'Макет').click();
}
async function blocks(page: Page) {
  await button(page, 'JSON').click();
  const value = JSON.parse(await page.getByLabel('JSON отчёта').inputValue());
  await button(page, 'Макет').click();
  return value.nodes
    .at(-1)
    .properties.layout.rows.flatMap((row: { blocks: unknown[] }) => row.blocks);
}
test('@F24 доля, пустые значения и число строк метрики', async ({ page }) => {
  await open(page);
  await button(page, /^Блок value ·/).click();
  const format = page.getByRole('combobox', { name: 'Формат значения', exact: true });
  await expect(format).toBeVisible();
  const source = page.getByRole('combobox', { name: 'Входная таблица' });
  await source.selectOption('За  месяц');
  await expect(source).toHaveValue('За  месяц');
  await source.selectOption('sales');
  await format.selectOption('percent');
  await expect(page.getByText(/0\.12.*12 %/)).toBeVisible();
  await expect(page.getByText(/ровно одну строку/)).toBeVisible();
  await page.getByLabel('Вместо пустого значения').fill('Нет данных');
  await page.getByLabel('Знаков после запятой').fill('0');
  await page.getByLabel('Поле сравнения').fill('prev');
  await page.getByLabel('Хорошее направление').selectOption('up');
  await page.getByLabel('Таблица мини-графика').selectOption('trend');
  await page.getByLabel('Поле X').fill('day');
  await page.getByLabel('Поле Y').fill('amount');
  await accountAction(page, 'Светлая');
  await expect(format).toHaveValue('percent');
  expect((await blocks(page))[0]).toMatchObject({
    format: 'percent',
    decimals: 0,
    null_text: 'Нет данных',
    compare: 'prev',
    good: 'up',
    spark: { table: 'trend', x: 'day', y: 'amount' },
  });
  await button(page, /^Блок value ·/).click();
  await format.selectOption('date');
  await button(page, 'Сменить').click();
  await page.getByLabel('Стиль даты').selectOption('long');
  const metric = (await blocks(page))[0];
  expect(metric.date_style).toBe('long');
  expect(metric).not.toHaveProperty('decimals');
});
test('@F24 приоритет ячейки и последнего совпадения', async ({ page }) => {
  await open(page);
  await button(page, /^Блок data ·/).click();
  await expect(button(page, 'Добавить правило')).toBeVisible();
  await expect(page.getByText(/ячейки.*строки.*последн/i)).toBeVisible();
  for (const target of ['row', 'cell']) {
    await button(page, 'Добавить правило').click();
    await page.getByLabel('Область').last().selectOption(target);
    await page
      .getByLabel('Условие CEL', { exact: true })
      .last()
      .fill(target === 'row' ? 'row.rate > 0' : 'value > 0');
    await page.getByRole('combobox', { name: 'Пресет', exact: true }).last().click();
    await page.getByRole('option', { name: 'Успех' }).click();
  }
  await button(page, 'Добавить поле').click();
  await page.getByLabel('Поле ячейки').fill('rate');
  await page.getByLabel('Жирный').last().selectOption('false');
  await button(page, 'Правило 2 выше').click();
  await button(page, 'Добавить шкалу').click();
  await page.getByLabel('Поле шкалы').fill('rate');
  await expect(page.getByRole('combobox', { name: 'Цвет 3', exact: true })).toHaveCount(0);
  await button(page, 'Добавить третий цвет').click();
  await page.getByRole('spinbutton', { name: 'Минимум' }).fill('0');
  expect((await blocks(page))[1].conditional).toEqual([
    { target: 'cell', when: 'value > 0', columns: ['rate'], style: 'good', bold: false },
    { target: 'row', when: 'row.rate > 0', style: 'good' },
    { scale: { field: 'rate', stops: ['green', 'red', 'paper'], min: 0 } },
  ]);
  await button(page, /^Блок data ·/).click();
  const target = page.getByLabel('Область').first();
  await target.selectOption('row');
  await button(page, 'Отмена').click();
  await expect(page.getByLabel('Поле ячейки')).toHaveValue('rate');
  await target.selectOption('row');
  await button(page, 'Применить к строке').click();
  const rule = (await blocks(page))[1].conditional[0];
  expect(rule.target).toBe('row');
  expect(rule).not.toHaveProperty('columns');
});
test('@F24 HTML остаётся текстом', async ({ page }) => {
  await open(page);
  await button(page, /^Блок note ·/).press('Enter');
  const source = '<img id="unsafe" src=x onerror="document.body.id=1"> ${report.title}';
  const input = page.getByLabel('Текст блока', { exact: true });
  await expect(input).toBeVisible();
  await input.fill(source);
  await expect(button(page, /^Блок note ·/)).toContainText(source);
  await expect(page.locator('#unsafe,body[id="1"]')).toHaveCount(0);
  await button(page, 'Отменить').click();
  await expect(input).toHaveValue('Итог');
  await button(page, 'Повторить').click();
  expect((await blocks(page))[2].text).toBe(source);
});
test('@F24 столбцы, группировка и итоги сохраняют действие', async ({ page }) => {
  await open(page);
  await button(page, /^Блок data ·/).click();
  for (const field of ['region', 'amount']) {
    await button(page, 'Добавить столбец').click();
    await page.getByLabel('Поле столбца').last().fill(field);
  }
  await page.getByLabel('Формат значения').last().selectOption('money');
  await page.getByLabel('Валюта').selectOption('EUR');
  await page.getByRole('combobox', { name: 'Мини-бар', exact: true }).last().click();
  await page.getByRole('option', { name: 'Зелёный', exact: true }).click();
  await button(page, 'Столбец 2 выше').click();
  await button(page, 'Добавить сортировку').click();
  await page.getByLabel('Поле сортировки').fill('amount');
  await page.getByLabel('Направление').selectOption('desc');
  await page.getByLabel('Группировать по').fill('region');
  await page.getByLabel('Лимит строк').fill('10');
  await page.getByLabel('Поле итога').fill('amount');
  await page.getByLabel('Функция итога').selectOption('avg');
  await button(page, 'Добавить итог').click();
  expect((await blocks(page))[1]).toMatchObject({
    columns: [
      { field: 'amount', format: 'money', currency: 'EUR', bar: { color: 'green' } },
      { field: 'region' },
    ],
    sort: [{ field: 'amount', desc: true }],
    group_by: 'region',
    limit: 10,
    totals: { amount: 'avg' },
    on_click: { action: 'url', url: 'https://example.test' },
  });
  await button(page, /^Блок data ·/).click();
  await expect(page.getByLabel('Валюта')).toHaveValue('EUR');
  await button(page, 'Сбросить порядок и настройки столбцов').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Сбросить' }).click();
  expect((await blocks(page))[1]).not.toHaveProperty('columns');
});
test('@F24 отсутствующий вход и архив', async ({ page }) => {
  await open(page, true, { table: 'lost' });
  await button(page, /^Блок value ·/).click();
  await expect(page.getByRole('alert').filter({ hasText: 'lost' })).toContainText('value');
  await expect(page.getByLabel('Поле метрики')).toBeDisabled();
});
test('@F24 заголовок и разделитель по умолчанию занимают пустую строку', async ({ page }) => {
  await open(page);
  for (const type of ['heading', 'divider']) {
    await button(
      page,
      type === 'heading' ? 'Добавить · Заголовок' : 'Добавить · Разделитель',
    ).press('Enter');
    await button(page, 'Разместить ниже').click();
    if (type === 'heading')
      await page.getByLabel('Заголовок раздела', { exact: true }).fill('Итоги ${report.title}');
    await expect(page.getByLabel('Ширина блока')).toBeEditable();
  }
  expect((await blocks(page)).slice(-2)).toEqual([
    { type: 'heading', id: 'heading', w: 12, text: 'Итоги ${report.title}' },
    { type: 'divider', id: 'divider', w: 12 },
  ]);
});
test('@F24 CEL различает имя входа и переменную, предлагает поля Lua', async ({ page }) => {
  await open(page);
  await button(page, /^Блок note ·/).click();
  await button(page, 'Развернуть Текст блока').click();
  await expect(button(page, 'tables["params"][0]["за месяц"]')).toBeVisible();
  await page.keyboard.press('Escape');
  await button(page, /^Блок data ·/).click();
  await button(page, 'Добавить правило').click();
  await button(page, 'Развернуть Условие CEL').click();
  await button(page, 'row["rate"]').click();
  await expect(page.getByRole('dialog').getByRole('textbox')).toHaveValue('row["rate"]');
});

test('@D06 № 115 перестановка столбца таблицы с клавиатуры', async ({ page }) => {
  await open(page);
  await button(page, /^Блок data ·/).click();
  for (const name of ['region', 'amount']) {
    await button(page, 'Добавить столбец').click();
    await page.getByLabel('Поле столбца').last().fill(name);
  }
  await button(page, 'Столбец 2 выше').press('Enter');
  await expect(button(page, 'Столбец 1 выше')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByLabel('Поле столбца').first()).toHaveValue('amount');
  await page.getByText('Столбец 2 · region').press('Enter');
  await button(page, 'Удалить столбец 2').press('Enter');
  await expect(button(page, 'Удалить столбец 1')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(button(page, 'Добавить столбец')).toBeFocused();
});

test('@E02 № 033 замена графика сохраняет размеры, отказ и отмена возвращают серии', async ({
  page,
}) => {
  await open(page, false, {
    type: 'chart',
    field: undefined,
    kind: 'bar',
    x: 'date',
    series: [{ field: 'rate' }],
    height_px: 220,
  });
  const first = (await blocks(page))[0];
  const chart = button(page, /^Блок value ·/);
  await chart.click();
  const type = page.getByLabel('Изменить тип выбранного');
  await type.selectOption('text');
  await expect(page.getByRole('dialog')).toContainText('График');
  await expect(button(page, 'Отмена')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(type).toHaveValue('chart');
  expect((await blocks(page))[0]).toEqual(first);
  await type.selectOption('text');
  await button(page, 'Изменить тип').click();
  await expect(chart).toHaveText('Текст');
  await expect(page.getByLabel('Текст блока', { exact: true })).toBeVisible();
  expect((await blocks(page))[0]).toEqual({
    id: 'value',
    type: 'text',
    text: 'Текст',
    w: 6,
    height_px: 220,
  });
  await button(page, 'Отменить').click();
  expect((await blocks(page))[0]).toEqual(first);
  await button(page, 'Повторить').click();
  await expect(type).toHaveValue('text');
});

test('@E03 № 032 замена привязки, отдельный вход мини-графика и динамическое поле', async ({
  page,
}) => {
  await open(page);
  await button(page, /^Блок value ·/).click();
  const field = page.getByLabel('Поле метрики', { exact: true });
  const source = page.getByLabel('Входная таблица');
  await source.selectOption('params');
  await expect(field).toHaveValue('rate');
  await expect(field).toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByRole('alert').filter({ hasText: 'Поле «rate»' })).toBeVisible();
  await field.click();
  await expect(page.getByRole('listbox').getByRole('option')).toHaveText(['за месяц']);
  await field.press('ArrowDown');
  await field.press('Enter');
  await expect(field).toHaveValue('за месяц');
  await expect(field).not.toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Таблица мини-графика').selectOption('sales');
  await page.getByLabel('Поле X').click();
  await page.getByRole('option', { name: 'rate', exact: true }).click();
  await expect(page.getByLabel('Поле X')).toHaveValue('rate');
  await source.selectOption('sales');
  await expect(page.getByRole('combobox', { name: 'Поле X' })).toHaveCount(0);
  await expect(button(page, 'Получить выборку')).toBeDisabled();
  await source.selectOption('trend');
  await field.fill('custom');
  await source.selectOption('За  месяц');
  await expect(field).not.toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByRole('listbox')).toHaveCount(0);
  await button(page, /^Блок data ·/).click();
  await button(page, 'Добавить столбец').click();
  await page.getByLabel('Поле столбца').click();
  await page.getByRole('option', { name: 'rate', exact: true }).click();
  await expect(page.getByLabel('Поле столбца')).toHaveValue('rate');
  await page.getByLabel('Поле итога').click();
  await page.getByRole('option', { name: 'rate', exact: true }).click();
  await button(page, 'Добавить итог').click();
  await source.selectOption('params');
  await expect(page.getByLabel('Итог по rate', { exact: true })).toHaveAttribute(
    'aria-invalid',
    'true',
  );
});

test('@E04 №137 образцы пресетов таблицы', async ({ page }) => {
  await open(page);
  await button(page, /^Блок data ·/).click();
  await button(page, 'Добавить правило').click();
  const preset = page.getByRole('combobox', { name: 'Пресет' });
  await preset.press('ArrowDown');
  for (const [name, bg] of [
    ['Успех', 'rgb(230, 244, 234)'],
    ['Ошибка', 'rgb(253, 236, 234)'],
    ['Приглушённый', 'rgb(241, 243, 245)'],
  ] as const) {
    await expect(page.getByRole('option', { name, exact: true }).getByText('Аа')).toHaveCSS(
      'background-color',
      bg,
    );
  }
  await preset.press('ArrowUp');
  await preset.press('Enter');
  expect((await blocks(page))[1].conditional[0].style).toBe('muted');
});

const daily = {
  id: 'daily',
  columns: [
    { field: 'paid', format: 'money', currency: 'EUR' },
    { field: 'day' },
    { field: 'rate' },
  ],
  sort: [{ field: 'paid', desc: true }],
  totals: { paid: 'sum' },
  limit: 3,
};
async function openDaily(page: Page, archived = false) {
  await open(page, archived, {}, daily);
  await button(page, /^Блок daily ·/).click();
}

test('@E05 №136 столбцы daily, переход к ошибке и фокус', async ({ page }) => {
  await openDaily(page);
  const title = page.getByRole('heading', { name: /Таблица · daily/ });
  const first = page.getByText('Столбец 1 · paid');
  const second = page.getByText('Столбец 2 · day');
  const input = page.getByRole('textbox', { name: 'Подпись столбца' });
  await expect(first).toContainText('Деньги');
  await input.fill('Не закончено');
  await second.press('Enter');
  await expect(second).toBeFocused();
  await expect(second).toBeInViewport({ ratio: 1 });
  await expect(input).toHaveValue('');
  await expect(title).toBeInViewport();
  await first.press('Enter');
  await expect(input).toHaveValue('Не закончено');
  await button(page, 'Столбец 1 ниже').press('Enter');
  await expect(button(page, 'Столбец 2 ниже')).toBeFocused();
  await expect(input).toHaveValue('Не закончено');
  await button(page, 'Добавить правило').scrollIntoViewIfNeeded();
  await expect(title).toBeInViewport();
  const path = '/dsl/nodes/2/properties/layout/rows/0/blocks/1/columns/2/title';
  await page.route('**/reports/42/validate', (r) =>
    r.fulfill({
      status: 422,
      json: { fields: [{ path, code: 'invalid', message: 'Проверьте подпись' }] },
    }),
  );
  await button(page, 'Проверить').click();
  await page.locator('ol li button').first().press('Enter');
  await expect(input).toBeFocused();
  await expect(input).toHaveAttribute('name', 'columns/2/title');
  await expect(input).toBeInViewport();
  await expect(page.locator('#editor-field-error')).toBeInViewport();
});

test('@E05 №140 показ скрытых полей, отмена и сброс настроек', async ({ page }) => {
  await openDaily(page);
  const show = button(page, 'Показать скрытые поля');
  const reset = button(page, 'Сбросить порядок и настройки столбцов');
  await show.click();
  const shown = { ...daily, columns: [...daily.columns, { field: 'sent' }] };
  expect((await blocks(page))[1]).toMatchObject(shown);
  await expect(show).toHaveCount(0);
  await reset.click();
  const dialog = page.getByRole('dialog');
  const cancel = dialog.getByRole('button', { name: 'Отмена' });
  await expect(cancel).toBeFocused();
  await cancel.press('Enter');
  expect((await blocks(page))[1]).toMatchObject(shown);
  await reset.click();
  await dialog.getByRole('button', { name: 'Сбросить' }).click();
  const data = (await blocks(page))[1];
  expect(data).not.toHaveProperty('columns');
  expect(data).toMatchObject({ sort: daily.sort, totals: daily.totals, limit: 3 });
  await expect(page.getByText('Все поля в исходном порядке.')).toBeVisible();
});

test('@E05 №140 в архиве сброс и добавление полей недоступны', async ({ page }) => {
  await openDaily(page, true);
  await expect(button(page, 'Сбросить порядок и настройки столбцов')).toBeDisabled();
  await expect(button(page, 'Показать скрытые поля')).toBeDisabled();
});

test('@E05 №136 неизвестный формат из JSON остаётся видимым', async ({ page }) => {
  await open(page, false, {}, { columns: [{ field: 'paid', format: '__proto__' }] });
  await button(page, /^Блок data ·/).click();
  await expect(page.getByText('Столбец 1 · paid · __proto__')).toBeVisible();
});

test('@E05 №138 лимит показа и область расчёта итогов', async ({ page }) => {
  await openDaily(page);
  const limit = page.getByLabel('Лимит строк');
  await expect(limit).toHaveValue('3');
  const path = '/dsl/nodes/2/properties/layout/rows/0/blocks/1/limit';
  await page.route('**/reports/42/validate', (r) =>
    r.fulfill({
      status: 422,
      json: { fields: [{ path, code: 'invalid', message: 'Проверьте лимит' }] },
    }),
  );
  await button(page, 'Проверить').click();
  await page.locator('ol li button').first().press('Enter');
  await expect(limit).toHaveAttribute('aria-describedby', 'editor-field-error limit-note');
  await limit.fill('4');
  await expect(limit).toHaveAccessibleDescription(/Лимит ограничивает только показ/);
  await expect(
    page.getByText(
      'Лимит ограничивает только показ. Итоги учитывают все доступные строки таблицы или группы.',
    ),
  ).toBeVisible();
});
