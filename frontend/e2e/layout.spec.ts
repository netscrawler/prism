import { ownerRights } from './report-rights';
import { accountAction } from './account-menu';
import { expect, test, type Page } from '@playwright/test';
import { contracts, openEditor } from './contracts';

const rows = [
  { blocks: [{ id: 'sales', type: 'table', table: 'data', w: 7 }] },
  { blocks: [{ id: 'note', type: 'text', text: 'Итого', w: 6 }] },
];
const output = {
  id: 'result',
  inputs: ['data'],
  component: 'snk.report',
  properties: {
    title: 'Итоги',
    formats: ['html'],
    layout: { page: { orientation: 'portrait' }, rows },
  },
};
const other = { ...output, id: 'second' };
const button = (page: Page, name: string | RegExp) =>
  page.getByRole('button', { name, exact: true });
async function open(page: Page, archived = false) {
  await contracts(page);
  await openEditor(page, [output, other, { id: 'data', component: 'src.http' }], archived);
  await expect(button(page, 'Макет')).toBeVisible();
  await button(page, 'Макет').click();
}
async function documentText(page: Page) {
  await button(page, 'JSON').click();
  const text = await page.getByLabel('JSON отчёта').inputValue();
  await button(page, 'Макет').click();
  return text;
}

test('@E02 № 029, 141 @F23 перенос 7+6 отклоняется без правки, 7+5 разрешён', async ({ page }) => {
  await open(page);
  const before = await documentText(page);
  await button(page, /^Блок note ·/).dragTo(button(page, /^Блок sales ·/));
  await expect(page.getByRole('dialog')).toContainText('5');
  await button(page, 'Отмена').click();
  expect(await documentText(page)).toBe(before);
  await button(page, /^Блок note ·/).press('Enter');
  await page.getByLabel('Ширина блока').fill('5');
  await page.getByLabel('Ширина блока').press('Tab');
  await page.getByLabel('Разместить после').selectOption('sales');
  const moved = JSON.parse(await documentText(page)).nodes[0].properties.layout.rows;
  expect(moved).toEqual([{ blocks: [rows[0]!.blocks[0], { ...rows[1]!.blocks[0], w: 5 }] }]);
});

test('@F23 отдельная страница выхода и колонтитулы CEL', async ({ page }) => {
  await open(page);
  await page.getByLabel('Выход отчёта').selectOption('second');
  await page.getByLabel('Ориентация A4').selectOption('landscape');
  await page.getByLabel('Заголовок страницы').fill('Сводка');
  await page.getByLabel('Верхний колонтитул', { exact: true }).fill('Отчёт ${report.title}');
  await page.getByLabel('Нижний колонтитул', { exact: true }).fill('${run.time}');
  const nodes = JSON.parse(await documentText(page)).nodes;
  expect(nodes[0]).toEqual(output);
  expect(nodes[1].properties.layout).toEqual({
    rows,
    page: {
      orientation: 'landscape',
      title: 'Сводка',
      header: 'Отчёт ${report.title}',
      footer: '${run.time}',
    },
  });
  await expect(page.getByLabel('Выход отчёта')).toHaveValue('second');
  await button(page, 'Схема').click();
  await button(page, 'Выбрать result').click();
  await button(page, 'Макет').click();
  await expect(page.getByLabel('Ориентация A4')).toHaveValue('portrait');
});

test('@R21 заголовок и разделитель можно сузить', async ({ page }) => {
  await open(page);
  await button(page, /^Блок note ·/).press('Enter');
  await page.getByLabel('Ширина блока').fill('12');
  await page.getByLabel('Ширина блока').press('Tab');
  await button(page, 'Добавить · Заголовок').press('Enter');
  await button(page, 'Разместить ниже').press('Enter');
  const width = page.getByLabel('Ширина блока');
  await expect(width).toHaveValue('12');
  await width.fill('5');
  await width.press('Tab');
  await button(page, 'Добавить · Разделитель').press('Enter');
  await expect(width).toHaveValue('7');
  await expect(width).toBeEditable();
  const height = page.getByLabel('Высота блока, пикс.');
  for (const id of ['heading', 'divider']) {
    const target = button(page, new RegExp('^Блок ' + id + ' ·'));
    await target.press('Enter');
    await height.fill('24');
    await height.press('Enter');
    await expect(target).toHaveAttribute('aria-pressed', 'true');
    await expect(target).toBeVisible();
  }
  const result = JSON.parse(await documentText(page)).nodes[0].properties.layout.rows;
  expect(result[2].blocks).toMatchObject([
    { type: 'heading', w: 5, height_px: 24 },
    { type: 'divider', w: 7, height_px: 24 },
  ]);
});

test('@F23 копия, отмена удаления вкладки, объединение и возврат', async ({ page }) => {
  await open(page);
  const press = (name: string | RegExp) => button(page, name).press('Enter');
  await press(/^Блок note ·/);
  await press('Дублировать блок');
  await press('Разбить на вкладки');
  await press('Добавить вкладку');
  await page
    .getByRole('button', { name: /^Вкладка / })
    .first()
    .click();
  await press(/^Блок note ·/);
  await page.getByLabel('Перенести на вкладку').selectOption('1');
  await press(/^Вкладка tab ·/);
  await press(/^Блок note_2 ·/);
  await page.getByLabel('Перенести на вкладку').selectOption('1');
  const before = await documentText(page);
  const original = JSON.parse(before).nodes[0].properties.layout;
  expect(original.rows).toBeUndefined();
  const [first, copy] = original.tabs[1].rows[0].blocks;
  expect(copy).toEqual({ ...first, id: expect.any(String) });
  expect(copy.id).not.toBe(first.id);
  await page
    .getByRole('button', { name: /^Вкладка / })
    .first()
    .click();
  await press('Удалить вкладку');
  await expect(button(page, 'Отмена')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(button(page, 'Удалить вкладку')).toBeFocused();
  expect(await documentText(page)).toBe(before);
  await press('Удалить вкладку');
  await press('Удалить');
  await press('Отменить');
  expect(await documentText(page)).toBe(before);
  await press('Объединить вкладки');
  await press('Отмена');
  expect(await documentText(page)).toBe(before);
  await press('Объединить вкладки');
  await press('Объединить');
  const merged = await documentText(page);
  const layout = JSON.parse(merged).nodes[0].properties.layout;
  expect(layout.tabs).toBeUndefined();
  expect(layout.rows).toEqual([rows[0], { blocks: [first, copy] }]);
  await press('Отменить');
  expect(await documentText(page)).toBe(before);
  await press('Повторить');
  expect(await documentText(page)).toBe(merged);
});

test('@F23 просмотр архивного отчёта', async ({ page }) => {
  await open(page, true);
  await button(page, /^Блок sales ·/).click();
  await expect(page.getByLabel('Ширина блока')).not.toBeEditable();
  await expect(page.getByLabel('Высота блока, пикс.')).not.toBeEditable();
  await expect(page.getByTitle(/^Изменить (ширину|высоту)/)).toHaveCount(0);
  await expect(page.getByLabel('Ориентация A4')).toBeDisabled();
  await expect(button(page, 'Получить выборку')).toHaveCount(0);
  await expect(button(page, /^Добавить · /)).toHaveCount(0);
  await expect(page.getByLabel('Изменить тип выбранного')).toHaveCount(0);
});

test('@F23 ошибка ширины и перенос между вкладками с одинаковым названием', async ({ page }) => {
  await open(page);
  await button(page, /^Блок sales ·/).click();
  await page.getByLabel('Ширина блока').fill('13');
  await page.getByLabel('Ширина блока').press('Tab');
  await expect(page.getByRole('alert').filter({ hasText: 'Ширина' })).toContainText('от 1 до 12');
  await expect(button(page, 'Отменить')).toBeDisabled();
  await button(page, 'Разбить на вкладки').click();
  await button(page, 'Дублировать вкладку').click();
  await page.getByLabel('Название вкладки').fill('Вкладка 1');
  await button(page, /^Вкладка tab ·/).click();
  await button(page, /^Блок note ·/).dragTo(button(page, /^Вкладка tab_2 ·/));
  await expect(button(page, /^Вкладка tab_2 ·/)).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, /^Блок note ·/)).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('@R01 возврат к блоку второго выхода не меняет документ', async ({ page }) => {
  await open(page);
  const output = page.getByLabel('Выход отчёта');
  await output.selectOption('second');
  const note = button(page, /^Блок note ·/);
  await note.click();
  const width = page.getByLabel('Ширина блока');
  await width.fill('5');
  const read = page.waitForResponse('**/api/v1/reports/42');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await read;
  await expect(output).toHaveValue('second');
  await expect(width).toHaveValue('5');
  await width.press('Escape');
  await expect(width).toHaveValue('6');
  await expect(note).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@R01 после перестановки выходов и строк на сервере выбран тот же блок', async ({ page }) => {
  await open(page);
  const note = button(page, /^Блок note ·/);
  await note.click();
  const updated = {
    ...output,
    properties: {
      ...output.properties,
      layout: { ...output.properties.layout, rows: [...rows].reverse() },
    },
  };
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"2"' },
      json: {
        id: '42',
        version: 2,
        revision: 2,
        active: false,
        archived: false,
        ...ownerRights,
        dsl: { schema_version: 2, name: 'Sales', title: 'Продажи', nodes: [other, updated] },
      },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  await expect(page.getByLabel('Выход отчёта')).toHaveValue('result');
  await expect(note).toHaveAttribute('aria-pressed', 'true');
});

test('@R20 макет открывается без запроса к источнику', async ({ page }) => {
  const starts: string[] = [];
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().includes('/api/v1/runs'))
      starts.push(request.url());
  });
  await open(page);
  await expect(button(page, /Блок sales/)).toBeVisible();
  expect(starts).toEqual([]);
  await expect(button(page, 'Получить выборку')).toBeVisible();
});

test('@R20 @UX19.01 при потере ответа повтор выборки требует явной команды', async ({ page }) => {
  const sent: { body: string | null; key: string | undefined }[] = [];
  await page.route('**/api/v1/runs/preview', async (route) => {
    const request = route.request();
    sent.push({ body: request.postData(), key: request.headers()['idempotency-key'] });
    await route.abort();
  });
  await open(page);
  await page.getByLabel('Выход отчёта').selectOption('second');
  const start = button(page, 'Получить выборку');
  await start.click();
  const retry = button(page, 'Проверить исходный запрос');
  await expect(retry).toBeVisible();
  await expect(start).toBeDisabled();
  expect(sent).toHaveLength(1);
  expect(sent[0]!.key).toBeTruthy();
  expect(JSON.parse(sent[0]!.body!).node_id).toBe('second');
  await retry.click();
  await expect.poll(() => sent).toEqual([sent[0], sent[0]]);
  await page.getByLabel('Выход отчёта').selectOption('result');
  await expect(retry).toHaveCount(0);
  await expect(start).toBeEnabled();
});

test('@R20 ошибка исходной выборки не относится к исправленному макету', async ({ page }) => {
  let resolve!: () => void;
  const promise = new Promise<void>((done) => {
    resolve = done;
  });
  await page.route('**/api/v1/runs/preview', async (route) => {
    await promise;
    await route.fulfill({ status: 422, json: { error: 'invalid_dsl', message: 'invalid' } });
  });
  await open(page);
  await button(page, /^Блок sales ·/).click();
  const start = button(page, 'Получить выборку');
  await start.click();
  await expect(start).toBeDisabled();
  await page.getByLabel('Заголовок таблицы').fill('Новый заголовок');
  resolve();
  await expect(start).toBeEnabled();
  await expect(page.getByText('Проверьте введённые данные.')).toHaveCount(0);
  await expect(page.getByLabel('Заголовок таблицы')).toHaveValue('Новый заголовок');
});

test('@R21 в полной строке граница не сдвигает соседа', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  await open(page);
  await button(page, /^Блок sales ·/).press('Enter');
  await button(page, 'Добавить · Разделитель').press('Enter');
  const neighbor = button(page, /^Блок divider ·/);
  const selected = button(page, /^Блок sales ·/);
  await selected.press('Enter');
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    const width = page.getByLabel('Ширина блока');
    await width.focus();
    await width.press('Tab');
    const height = page.getByLabel('Высота блока, пикс.');
    await expect(height).toBeFocused();
    await expect(height).toHaveCSS('outline-style', 'solid');
    const side = page.getByTitle('Изменить ширину', { exact: true });
    await expect(side).toBeVisible();
    const before = await neighbor.boundingBox();
    await side.hover();
    await page.mouse.down();
    await page.mouse.move(before!.x + 100, before!.y + 10, { steps: 4 });
    await page.mouse.up();
    await expect(width).toHaveValue('7');
    expect(await neighbor.boundingBox()).toEqual(before);
  }
  await button(page, 'Отменить').click();
  await expect(neighbor).toHaveCount(0);
});

const noLayout = { ...other, properties: { title: 'Второй', formats: ['html'] } };

async function validationError(page: Page, paths: string[], wait?: Promise<void>) {
  await page.route(/\/api\/v1\/reports\/(42\/)?validate$/, async (route) => {
    await wait;
    await route.fulfill({
      status: 422,
      json: {
        fields: paths.map((path) => ({ path, message: 'Заполните поле.', code: 'required' })),
      },
    });
  });
  await button(page, 'Проверить').click();
}

test('@D05 № 131 второй выход без макета', async ({ page }) => {
  await contracts(page);
  await openEditor(page, [output, noLayout]);
  await validationError(page, ['/dsl/nodes/1/properties/layout', '/title']);
  await button(page, /Узел second · Макет/).press('Enter');
  await expect(page.getByLabel('Выход отчёта')).toHaveValue('second');
  const add = button(page, 'Добавить · Таблица');
  await expect(add).toBeFocused();
  await expect(add).toHaveAccessibleDescription('Заполните обязательное поле.');
  await expect(button(page, 'Отменить')).toBeDisabled();
  expect(JSON.parse(await documentText(page)).nodes).toEqual([output, noLayout]);
  await button(page, /Узел second · Макет/).click();
  await expect(add).toBeFocused();
  await expect(add).toHaveAttribute('aria-invalid', 'true');
  await add.click();
  await expect(page.locator('ol li button')).toHaveCount(1);
  await expect(add).not.toHaveAttribute('aria-invalid', 'true');
  await expect(page.locator('#editor-field-error')).toHaveCount(0);
});

test('@D05 № 131 пустая схема нового отчёта', async ({ page }) => {
  await contracts(page);
  await openEditor(page, []);
  await page.goto('/reports/new');
  await validationError(page, ['/nodes']);
  await button(page, 'Узлы отчёта Заполните обязательное поле.').click();
  await expect(button(page, 'Выбрать компонент')).toBeFocused();
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@D05 № 131 ближайший существующий предок в JSON', async ({ page }) => {
  await contracts(page);
  await openEditor(page, [output, { ...other, properties: { 'x/y': { title: 'Второй' } } }]);
  await validationError(page, ['/dsl/nodes/1/properties/x~1y/missing']);
  await page.locator('ol li button').click();
  const source = page.getByLabel('JSON отчёта');
  await expect(source).toBeFocused();
  const selected = await source.evaluate((el: HTMLTextAreaElement) =>
    el.value.slice(el.selectionStart, el.selectionEnd),
  );
  expect(JSON.parse(selected)).toEqual({ title: 'Второй' });
});

test('@D05 № 131 ответ о макете после перестановки выходов', async ({ page }) => {
  await contracts(page);
  await openEditor(page, [output, noLayout]);
  await button(page, 'JSON').click();
  const source = page.getByLabel('JSON отчёта');
  const report = JSON.parse(await source.inputValue());
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  await validationError(page, ['/nodes/1/properties/layout'], wait);
  await source.fill(JSON.stringify({ ...report, nodes: [noLayout, output] }));
  await button(page, 'Применить').click();
  await button(page, 'Макет').click();
  await page.getByLabel('Выход отчёта').selectOption('result');
  finish();
  await expect(button(page, 'Проверить')).toBeEnabled();
  await expect(page.locator('ol li button')).toHaveCount(0);
  await expect(page.getByLabel('Выход отчёта')).toHaveValue('result');
});

test('@E02 № 028, 029 добавление на пустой макет и перетаскивание из палитры', async ({ page }) => {
  await contracts(page);
  await openEditor(page, [noLayout]);
  await button(page, 'Макет').click();
  await expect(button(page, 'Добавить строку')).toHaveCount(0);
  await button(page, 'Добавить · Текст').press('Enter');
  const note = button(page, /^Блок text ·/);
  await expect(note).toHaveAttribute('aria-pressed', 'true');
  await expect(note).toHaveText('Текст');
  await button(page, 'Добавить · Метрика').dragTo(note);
  await expect(button(page, /^Блок metric ·/)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByText(/Свободно .* из 12|Строка 1/)).toHaveCount(0);
  expect(JSON.parse(await documentText(page)).nodes[0].properties.layout.rows).toMatchObject([
    {
      blocks: [
        { type: 'text', w: 6 },
        { type: 'metric', w: 6 },
      ],
    },
  ]);
});

test('@E02 № 139 одинаковые подписи не скрывают удаляемую вкладку', async ({ page }) => {
  await open(page);
  await button(page, 'Разбить на вкладки').click();
  await page.getByLabel('ID вкладки').fill('totals');
  await page.getByLabel('ID вкладки').press('Tab');
  await page.getByLabel('Название вкладки').fill('Итоги');
  await button(page, 'Дублировать вкладку').click();
  await expect(page.getByLabel('ID вкладки')).toHaveValue('totals_2');
  await expect(page.getByLabel('Название вкладки')).not.toHaveValue('Итоги');
  await page.getByLabel('Название вкладки').fill('Итоги');
  const before = await documentText(page);
  await button(page, 'Удалить вкладку').click();
  await expect(page.getByRole('dialog')).toContainText('totals_2');
  await expect(page.getByRole('dialog')).toContainText('sales_2');
  await button(page, 'Отмена').click();
  expect(await documentText(page)).toBe(before);
  await button(page, 'Удалить вкладку').click();
  await button(page, 'Удалить').click();
  await expect(button(page, /^Вкладка totals_2 ·/)).toHaveCount(0);
  await button(page, 'Отменить').click();
  expect(await documentText(page)).toBe(before);
});

test('@E02 № 141 три блока по четыре колонки, ввод, граница, копия и добавление', async ({
  page,
}) => {
  const blocks = ['paid', 'total', 'sales'].map((id) => ({
    id,
    type: 'metric',
    table: 'data',
    field: id,
    w: 4,
  }));
  await contracts(page);
  await openEditor(page, [
    {
      ...output,
      properties: {
        ...output.properties,
        layout: { ...output.properties.layout, rows: [{ blocks }] },
      },
    },
  ]);
  await button(page, 'Макет').click();
  const paid = button(page, /^Блок paid ·/);
  await paid.click();
  const width = page.getByLabel('Ширина блока');
  await expect(width).toHaveAttribute('max', '4');
  await width.fill('8');
  await width.press('Tab');
  await expect(page.getByRole('alert').filter({ hasText: 'Максимум' })).toContainText(
    'Максимум колонок для этого блока — 4',
  );
  const edge = page.getByTitle('Изменить ширину', { exact: true });
  await edge.hover();
  await page.mouse.down();
  const rect = (await edge.boundingBox())!;
  await page.mouse.move(rect.x + 120, rect.y + 10, { steps: 4 });
  await page.mouse.up();
  await expect(width).toHaveValue('4');
  await expect(button(page, 'Отменить')).toBeDisabled();
  for (const [command, id] of [
    ['Дублировать блок', 'paid_2'],
    ['Добавить · Текст', 'text'],
  ] as const) {
    await paid.click();
    await button(page, command).click();
    await expect(page.getByRole('dialog')).toContainText('0');
    await button(page, 'Разместить ниже').click();
    await expect(button(page, new RegExp('^Блок ' + id + ' ·'))).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    const result = JSON.parse(await documentText(page)).nodes[0].properties.layout.rows;
    expect(result).toMatchObject([{ blocks }, { blocks: [{ id }] }]);
    await button(page, 'Отменить').click();
  }
});
