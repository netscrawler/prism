import { expect, test } from '@playwright/test';
import { button, open } from './graph-fixture';
import { ownerRights } from './report-rights';

const id = '11111111-1111-4111-8111-111111111111';
const nodes = [
  { id: 'a', component: 'src.http', output: 'orders' },
  { id: 'sql', component: 'xf.sql', inputs: ['a'] },
  { id: 'end', component: 'xf.sql', inputs: ['sql'] },
];

test('Копирование создаёт отдельный черновик, вынос меняет сохранённую схему только при успехе', async ({
  page,
}) => {
  let revision = '"1"';
  await page.route('**/api/v1/datasets?*', (r) =>
    r.fulfill({
      json: {
        items: [
          { id, name: 'Заказы', published: true, level: 'edit' },
          { id: 'other', name: 'Заказы', published: true, level: 'manage' },
          { id: 'view', name: 'Чужой', published: true, level: 'view' },
        ],
        total: 3,
      },
    }),
  );
  await page.route('**/api/v1/reports/42/datasets', (r) => {
    expect(r.request().headers()['if-match']).toBe(revision);
    expect(r.request().postDataJSON()).toEqual({
      nodes: ['a', 'sql'],
      name: 'Заказы',
      outputs: [{ node: 'sql', table: 'sql' }],
    });
    return r.fulfill({ status: 201, json: { id } });
  });
  const reply = [
    { status: 422, json: { error: 'validation_failed' } },
    { status: 409, json: { error: 'version_conflict' } },
    {
      status: 200,
      headers: { ETag: '"2"' },
      json: {
        id: '42',
        active: false,
        archived: false,
        version: 2,
        revision: 2,
        ...ownerRights,
        dsl: {
          schema_version: 2,
          name: 'Sales',
          title: 'Продажи',
          nodes: [
            {
              id: 'replacement',
              component: 'src.dataset',
              output: 'sql',
              properties: { dataset_id: id, table: 'sql' },
            },
            { id: 'end', component: 'xf.sql', inputs: ['replacement'] },
          ],
        },
      },
    },
  ];
  await page.route('**/api/v1/reports/42/extract-dataset', (r) => {
    expect(r.request().headers()['if-match']).toBe(revision);
    expect(r.request().postDataJSON()).toEqual({ nodes: ['a', 'sql'], dataset_id: id });
    return r.fulfill(reply.shift()!);
  });
  await open(page, { nodes });
  const dialog = page.getByRole('dialog');
  await button(page, 'Выделить узлы').click();
  await dialog.getByLabel('sql · xf.sql').check();
  await dialog.getByLabel('Название набора').fill('Заказы');
  await button(page, 'Добавить выход').click();
  await dialog.getByLabel('Узел и таблица 1').selectOption({ label: 'sql · sql' });
  await button(page, 'Скопировать').click();
  await expect(dialog.getByRole('link')).toHaveAttribute('href', '/datasets/' + id + '/edit');
  await button(page, 'Закрыть').click();
  await button(page, 'Выделить узлы').click();
  await dialog.getByLabel('sql · xf.sql').check();
  await dialog.getByLabel('Действие').selectOption('extract');
  await dialog
    .getByRole('combobox', { name: 'Опубликованный набор', exact: true })
    .selectOption(id);
  await expect(dialog.getByRole('option', { name: 'Заказы · ' + id })).toHaveCount(1);
  await expect(dialog.getByRole('option', { name: 'Чужой' })).toHaveCount(0);
  for (const reason of [/Проверьте/, /Сравните/]) {
    await button(page, 'Вынести и сохранить отчёт').click();
    await expect(dialog.getByRole('alert')).toHaveText(reason);
    await expect(button(page, 'Выбрать a')).toBeAttached();
    await expect(dialog.getByLabel('sql · xf.sql')).toBeChecked();
  }
  await button(page, 'Вынести и сохранить отчёт').click();
  await expect(dialog).toHaveCount(0);
  await expect(button(page, 'Выбрать replacement')).toBeVisible();
  await expect(button(page, 'Выбрать a')).toHaveCount(0);
  revision = '"2"';
  await button(page, 'Выделить узлы').click();
  await dialog.getByLabel('Название набора').fill('Повтор');
  await button(page, 'Добавить выход').click();
  await page.route('**/api/v1/reports/42/datasets', (r) => {
    expect(r.request().headers()['if-match']).toBe(revision);
    return r.fulfill({ status: 201, json: { id } });
  });
  await button(page, 'Скопировать').click();
  await expect(dialog.getByRole('link')).toBeVisible();
});

test('Несохранённые изменения блокируют выделение узлов', async ({ page }) => {
  await open(page, { nodes });
  await button(page, 'Добавить').click();
  await button(page, 'Указать прямой URL').click();
  await expect(button(page, 'Выделить узлы')).toBeDisabled();
});
