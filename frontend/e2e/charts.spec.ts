import { chartNames } from '../src/pages/report-editor/model/layout/chart';
import { accountAction } from './account-menu';
import { expect, test, type Page } from '@playwright/test';
import charts from '../../internal/export/layout/testdata/valid/charts.json' with { type: 'json' };
import { contracts, openEditor } from './contracts';

const button = (page: Page, name: string | RegExp) =>
  page.getByRole('button', { name, exact: true });
async function open(page: Page, properties: object = charts, archived = false) {
  await contracts(page);
  await openEditor(
    page,
    [
      { id: 'data', component: 'src.http', properties: { card_uuid: 'https://example.test/data' } },
      {
        id: 'single',
        component: 'src.http',
        properties: { card_uuid: 'https://example.test/single' },
      },
      { id: 'output', component: 'snk.report', inputs: ['data', 'single'], properties },
    ],
    archived,
  );
  await button(page, 'Макет').click();
}
const bindings = {
  x: 'Поле X',
  y: 'Поле Y',
  split_by: 'Группировать по',
  value: 'Значение',
  size: 'Размер пузырька',
  label: 'Подпись категории',
  parent: 'Родительская категория',
  source: 'Источник',
  target: 'Цель',
  min: 'Минимум',
  max: 'Максимум',
  title: 'Заголовок графика',
};

test('@F25 собрать 14 видов по контрольному макету экспорта', async ({ page }) => {
  test.setTimeout(120000);
  const rows = charts.layout.rows.map(({ blocks }) => ({
    blocks: blocks.map(({ id, type, w }) => ({ id, type, w })),
  }));
  await open(page, { ...charts, layout: { ...charts.layout, rows } });
  for (const { blocks } of charts.layout.rows)
    for (const chart of blocks) {
      const choose = (label: string, value: string) =>
        page.getByRole('combobox', { name: label, exact: true }).last().selectOption(value);
      const fill = (label: string, value: string | number) =>
        page.getByLabel(label, { exact: true }).last().fill(String(value));
      await button(page, new RegExp('^Блок ' + chart.id + ' ·')).click();
      await choose('Входная таблица', chart.table);
      await page.getByRole('combobox', { name: 'Вид графика', exact: true }).click();
      await page.getByRole('option', { name: chartNames[chart.kind], exact: true }).click();
      if (chart.kind === 'area') await choose('Способ задания серий', 'split_by');
      for (const [key, label] of Object.entries(bindings)) {
        const value = chart[key as keyof typeof chart];
        if (typeof value === 'string' || typeof value === 'number') await fill(label, value);
      }
      if ('series' in chart)
        for (const item of chart.series ?? []) {
          await button(page, 'Добавить серию').click();
          await fill('Поле серии', item.field);
          if ('as' in item) {
            await choose('Вид серии', item.as);
            await choose('Ось серии', item.axis);
          }
          if ('color' in item) {
            await page.getByRole('combobox', { name: 'Цвет серии', exact: true }).last().click();
            await page.getByRole('option', { name: 'Синий', exact: true }).click();
          }
        }
      if ('thresholds' in chart)
        for (const t of chart.thresholds ?? []) {
          await button(page, 'Добавить порог').click();
          await fill('До значения', t.to);
          await page.getByRole('combobox', { name: 'Цвет порога', exact: true }).last().click();
          await page
            .getByRole('option', { name: t.color === 'amber' ? 'Янтарный' : 'Синий', exact: true })
            .click();
        }
      if (chart.kind === 'line') {
        await choose('Поле формата', 'revenue');
        await button(page, 'Добавить формат').click();
        await choose('Формат значения', 'percent');
        await choose('Поле формата', 'revenue');
        await expect(button(page, 'Добавить формат')).toBeDisabled();
        await accountAction(page, 'Светлая');
        await expect(page.getByRole('combobox', { name: 'Цвет серии', exact: true })).toHaveValue(
          'Синий',
        );
      }
      if ('legend' in chart && chart.legend) await choose('Легенда', chart.legend);
      if ('height' in chart && chart.height) await choose('Высота', chart.height);
      if ('stacked' in chart && chart.stacked) await choose('Накопление', 'yes');
      if ('horizontal' in chart && chart.horizontal)
        await choose('Горизонтальная ориентация', 'yes');
    }
  await button(page, 'JSON').click();
  const doc = JSON.parse(await page.getByLabel('JSON отчёта').inputValue());
  expect(doc.nodes.at(-1).properties).toEqual(charts);
});
test('@F25 CSV без таблицы блокирует запись, HTML доступен', async ({ page }) => {
  await open(page, { ...charts, formats: ['html', 'csv'] });
  await expect(
    page.getByRole('alert').filter({ hasText: /CSV.*нет поддерживаемых блоков/i }),
  ).toBeVisible();
  await expect(page.getByText('Интерактивная лента')).toBeVisible();
});

test('@F25 смена вида с потерей осей — отмена и повтор одной правкой', async ({ page }) => {
  await open(page);
  await button(page, /^Блок combo ·/).click();
  const kind = page.getByRole('combobox', { name: 'Вид графика', exact: true });
  const axes = page.getByRole('combobox', { name: 'Ось серии', exact: true });
  await expect(axes.last()).toHaveValue('right');
  await kind.click();
  await page.getByRole('option', { name: 'Линейный', exact: true }).click();
  await button(page, 'Отмена').click();
  await expect(kind).toHaveValue('Комбинированный');
  await kind.click();
  await page.getByRole('option', { name: 'Линейный', exact: true }).click();
  await button(page, 'Сменить').click();
  await expect(kind).toHaveValue('Линейный');
  await button(page, 'Отменить').click();
  await expect(axes.last()).toHaveValue('right');
  await button(page, 'Повторить').click();
  await expect(kind).toHaveValue('Линейный');
  await button(page, 'JSON').click();
  const doc = JSON.parse(await page.getByLabel('JSON отчёта').inputValue());
  expect(doc.nodes.at(-1).properties.layout.rows[1].blocks[1]).toEqual({
    id: 'combo',
    type: 'chart',
    w: 6,
    table: 'data',
    kind: 'line',
    x: 'day',
    series: [{ field: 'revenue' }, { field: 'orders' }],
    legend: 'none',
  });
  await button(page, 'Макет').click();
  await button(page, /^Блок combo ·/).click();
  await expect(kind).toHaveValue('Линейный');
});
test('@F25 все вкладки влияют на совместимость вывода', async ({ page }) => {
  const tab = (id: string, type: string) => ({
    id,
    title: id,
    rows: [{ blocks: [{ id, type, ...(type === 'table' ? { table: 'data' } : {}), w: 12 }] }],
  });
  await open(page, {
    ...charts,
    formats: ['html', 'csv', 'text'],
    layout: { page: charts.layout.page, tabs: [tab('one', 'table'), tab('two', 'divider')] },
  });
  const formats = page.getByRole('region', { name: 'Форматы выхода' });
  await expect(formats.getByRole('alert')).toHaveText(/TEXT/);
  await expect(formats.getByText('Пропущены two')).toBeVisible();
  await formats.getByLabel('TEXT').uncheck();
  await expect(formats.getByRole('alert')).toHaveCount(0);
  await button(page, /^Вкладка one ·/).click();
  await button(page, /^Блок one ·/).click();
  await button(page, 'Удалить блок').click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /Удалить/ })
    .click();
  await expect(formats.getByRole('alert')).toHaveText(/CSV/);
  await button(page, 'Отменить').click();
  await expect(formats.getByRole('alert')).toHaveCount(0);
});
test('@F25 архив, неизвестные поля и недоступный вход', async ({ page }) => {
  const line = charts.layout.rows[0]!.blocks[0]!;
  await open(
    page,
    {
      ...charts,
      layout: {
        ...charts.layout,
        rows: [
          {
            blocks: [
              { ...line, table: 'lost' },
              { ...line, id: 'future', extra: true },
            ],
          },
        ],
      },
    },
    true,
  );
  await button(page, /^Блок line ·/).click();
  await expect(page.getByRole('alert').filter({ hasText: 'lost' })).toContainText('line');
  await expect(page.getByRole('combobox', { name: 'Вид графика', exact: true })).toBeDisabled();
  await expect(page.getByLabel('CSV', { exact: true })).toBeDisabled();
  await button(page, /^Блок future ·/).click();
  await expect(page.getByRole('alert')).toContainText('future');
});

test('@F25 смена привязки не удаляет формат и показывает ошибку у блока', async ({ page }) => {
  await open(page);
  await button(page, /^Блок line ·/).click();
  const series = page.getByLabel('Поле серии', { exact: true });
  await series.fill('orders');
  const alert = page.getByRole('alert').filter({ hasText: /line.*revenue/ });
  await expect(alert).toBeVisible();
  await expect(page.getByLabel('Поле формата').locator('option[value=revenue]')).toHaveCount(0);
  await series.fill('revenue');
  await expect(alert).toHaveCount(0);
  await expect(page.getByLabel('Формат значения')).toHaveValue('percent');
});

for (const bindings of [{}, { x: 'day', series: [{ field: 'orders' }] }])
  test(
    '@R16 ошибка из свойств ведёт к виду графика во второй строке ' +
      ('x' in bindings ? 'с привязками' : 'без привязок'),
    async ({ page }) => {
      const path = '/nodes/1/properties/layout/rows/1/blocks/0/kind';
      const chart = { id: 'chart', type: 'chart', w: 12, table: 'data', ...bindings };
      const rows = [charts.layout.rows[0], { blocks: [chart] }];
      await contracts(page);
      await page.route('**/reports/42/validate', (r) => {
        const checked = r.request().postDataJSON().dsl.nodes[1].properties.layout.rows[1].blocks[0];
        expect(checked).toMatchObject(chart);
        return checked.kind === 'line'
          ? r.fulfill({ json: { valid: true } })
          : r.fulfill({
              status: 422,
              json: {
                fields: [{ path, code: 'required', message: 'Обязательное поле отсутствует' }],
              },
            });
      });
      await openEditor(page, [
        {
          id: 'data',
          component: 'src.http',
          properties: { card_uuid: 'https://example.test/data' },
        },
        {
          id: 'output',
          component: 'snk.report',
          inputs: ['data'],
          properties: { ...charts, layout: { ...charts.layout, rows } },
        },
      ]);
      await button(page, 'Свойства').click();
      await button(page, 'Проверить').click();
      const issue = page.getByRole('button', { name: /Узел output.*Вид графика/ });
      await issue.click();
      const kind = page.getByRole('combobox', { name: 'Вид графика' });
      await expect(kind).toBeFocused();
      await expect(kind).toBeInViewport();
      await expect(kind).toHaveAttribute('aria-invalid', 'true');
      await expect(kind).toHaveAccessibleDescription('Выберите вид графика');
      const hint = page
        .getByRole('region', { name: 'Структурный макет' })
        .getByText('Выберите вид графика', { exact: true });
      await expect(hint).toBeInViewport();
      await expect(page.getByLabel('Выход отчёта')).toHaveValue('output');
      await kind.click();
      await page.getByRole('option', { name: 'Линейный', exact: true }).click();
      await button(page, 'Проверить').click();
      await expect(page.getByText('Проверка пройдена')).toBeVisible();
      await expect(issue).toHaveCount(0);
      await expect(hint).toHaveCount(0);
    },
  );

test('@R16 несколько переходов между вкладками и выходами макета', async ({ page }) => {
  const table = {
    id: 'sales',
    type: 'table',
    w: 12,
    table: 'data',
    columns: [{ field: 'revenue' }],
  };
  const tabs = [
    { id: 'first', title: 'Обзор', rows: [charts.layout.rows[0], { blocks: [table] }] },
    { id: 'second', title: 'Детали', rows: [charts.layout.rows[1]] },
  ];
  const base = '/dsl/nodes/2/properties/layout/tabs/';
  const fields = [
    '1/rows/0/blocks/1/series/1/axis',
    '0/rows/0/blocks/0/formats/revenue/format',
    '1/title',
    '0/rows/1/blocks/0/columns/0/title',
    '0/rows/2/blocks/0/title',
  ].map((suffix, i) => ({ path: base + suffix, code: 'invalid', message: 'Ошибка ' + i }));
  await contracts(page);
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }));
  await openEditor(page, [
    { id: 'data', component: 'src.http', properties: { card_uuid: 'https://example.test/data' } },
    { id: 'other', component: 'snk.report', inputs: ['data'], properties: charts },
    {
      id: 'output',
      component: 'snk.report',
      inputs: ['data'],
      properties: { ...charts, layout: { page: charts.layout.page, tabs } },
    },
  ]);
  await button(page, 'Макет').click();
  await expect(page.getByLabel('Выход отчёта')).toHaveValue('other');
  await button(page, 'Проверить').click();
  await page.locator('ol li button').nth(0).press('Enter');
  await expect(page.getByLabel('Ось серии').nth(1)).toBeFocused();
  await expect(page.getByLabel('Выход отчёта')).toHaveValue('output');
  await page.locator('ol li button').nth(1).press('Enter');
  await expect(page.getByLabel('Формат значения')).toBeFocused();
  await page.locator('ol li button').nth(2).press('Enter');
  const label = page.getByLabel('Название вкладки');
  await expect(label).toBeFocused();
  await expect(label).toHaveValue('Детали');
  await page.locator('ol li button').nth(3).press('Enter');
  const column = page.getByLabel('Подпись столбца');
  await expect(column).toBeFocused();
  await page.getByText('Столбец 1 · revenue').click();
  await expect(column).toBeHidden();
  await page.locator('ol li button').nth(3).press('Enter');
  await expect(column).toBeFocused();
  await page.locator('ol li button').nth(4).press('Enter');
  await expect(page.getByLabel('JSON отчёта')).toBeFocused();
});

test('@R21 выбор пресета отменяет точную высоту одной правкой', async ({ page }) => {
  await open(page);
  await button(page, /^Блок line ·/).click();
  const height = page.getByLabel('Высота блока, пикс.');
  await height.fill('350');
  await height.press('Tab');
  const preset = page.getByRole('combobox', { name: 'Высота', exact: true });
  await preset.selectOption('l');
  await expect(height).toHaveValue('');
  await expect(preset).toHaveValue('l');
  await button(page, 'Отменить').click();
  await expect(height).toHaveValue('350');
});

test('@R21 нижний край графика следует за указателем, неверный ввод сохраняет размер', async ({
  page,
}) => {
  const line = charts.layout.rows[0]!.blocks[0]!;
  await open(page, { ...charts, layout: { ...charts.layout, rows: [{ blocks: [line] }] } });
  await button(page, /^Блок line ·/).click();
  const grip = page.getByTitle('Изменить высоту', { exact: true });
  await grip.scrollIntoViewIfNeeded();
  const box = (await grip.boundingBox())!;
  const x = box.x + box.width / 2,
    y = box.y + box.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x, y + 20);
  await expect.poll(async () => (await grip.boundingBox())!.y).toBeCloseTo(box.y + 20, 0);
  await page.mouse.up();
  const height = page.getByLabel('Высота блока, пикс.');
  await expect(height).toHaveValue('240');
  await height.selectText();
  await height.press('-');
  await height.press('Tab');
  await expect(height).toHaveValue('240');
  await button(page, 'Отменить').click();
  await expect(height).toHaveValue('');
});

test('@D06 № 115 перестановка серии и порога не передаёт фокус соседу', async ({ page }) => {
  await open(page);
  for (const [id, label, field, value] of [
    ['combo', 'Серия', 'Поле серии', 'orders'],
    ['gauge', 'Порог', 'До значения', '200'],
  ] as const) {
    await button(page, new RegExp('^Блок ' + id + ' ·')).click();
    await button(page, label + ' 2 выше').press('Enter');
    await expect(button(page, label + ' 1 выше')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByLabel(field, { exact: true }).first()).toHaveValue(value);
  }
});

test('@E04 №030 миниатюры 14 видов и выбор с клавиатуры', async ({ page }) => {
  await open(page);
  await button(page, /^Блок line ·/).click();
  const kind = page.getByRole('combobox', { name: 'Вид графика' });
  await kind.press('ArrowDown');
  const options = page.getByRole('listbox').getByRole('option');
  await expect(options.locator('svg[aria-hidden=true]')).toHaveCount(14);
  await expect(kind).toHaveAttribute('aria-expanded', 'true');
  await expect(options.nth(3)).toBeInViewport({ ratio: 1 });
  expect(await options.allTextContents()).toEqual(Array(14).fill(expect.stringMatching(/[А-Я]/)));
  await kind.press('ArrowDown');
  await kind.press('Escape');
  await expect(kind).toHaveValue('Линейный');
  await kind.press('Space');
  await expect(options.first()).toHaveAttribute('id', /.+/);
  await expect(kind).toHaveAttribute(
    'aria-activedescendant',
    (await options.first().getAttribute('id'))!,
  );
  await expect(options.first()).toHaveAttribute('aria-selected', 'true');
  await kind.press('ArrowDown');
  await kind.press('Enter');
  await expect(kind).toHaveValue('С областями');
});

for (const kind of ['line', 'combo']) {
  test('@E04 №137 Orders · Отгружено · ' + kind, async ({ page }) => {
    const series =
      kind === 'combo'
        ? [
            { field: 'paid', as: 'bar', axis: 'left' },
            { field: 'sent', title: 'Отгружено', as: 'line', axis: 'right', color: 'paper' },
          ]
        : [{ field: 'paid' }, { field: 'pending' }, { field: 'sent', title: 'Отгружено' }];
    const chart = {
      id: 'orders',
      type: 'chart',
      w: 12,
      kind,
      x: 'day',
      table: 'data',
      series,
      legend: kind === 'combo' ? 'bottom' : 'none',
    };
    await open(page, { ...charts, layout: { ...charts.layout, rows: [{ blocks: [chart] }] } });
    await button(page, /^Блок orders ·/).click();
    const color = page.getByRole('combobox', { name: 'Цвет серии' }).last();
    const warning = page.getByRole('status').filter({ hasText: 'Отгружено' });
    await expect(warning).toContainText(/линия/i);
    if (kind === 'combo') await expect(warning).toContainText(/легенд/);
    else await expect(warning).not.toContainText(/легенд/);
    await accountAction(page, 'Светлая');
    await expect(warning).toBeVisible();
    await button(page, 'JSON').click();
    const read = async () =>
      JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes.at(-1).properties.layout
        .rows[0].blocks[0];
    expect(await read()).toEqual(chart);
    await button(page, 'Макет').click();
    await button(page, /^Блок orders ·/).click();
    await color.click();
    for (const name of ['Светло-зелёный', 'Светло-серый', 'Белый']) {
      const sample = page
        .getByRole('option', { name, exact: true })
        .locator('[aria-hidden=true]')
        .first();
      await expect(sample).toHaveCSS('background-color', 'rgb(255, 255, 255)');
      await expect(sample).toHaveCSS('border-top-style', 'solid');
    }
    await page.getByRole('option', { name: 'Синий', exact: true }).click();
    await expect(warning).toHaveCount(0);
    await button(page, 'Отменить').click();
    await expect(warning).toBeVisible();
    await button(page, 'Повторить').click();
    await expect(warning).toHaveCount(0);
    await button(page, 'JSON').click();
    expect((await read()).series.at(-1)).toEqual({ ...series.at(-1), color: 'blue' });
    await button(page, 'Макет').click();
    await button(page, /^Блок orders ·/).click();
    await color.click();
    await page.getByRole('option', { name: 'Из палитры по порядку' }).click();
    await button(page, 'JSON').click();
    expect((await read()).series.at(-1)).not.toHaveProperty('color');
  });
}
