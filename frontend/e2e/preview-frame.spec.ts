import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import charts from '../../internal/export/render/html/testdata/chart-options.json' with { type: 'json' };
import { button, mock, open } from './graph-fixture';

const css = readFileSync(
  new URL('../../internal/export/render/html/report.css', import.meta.url),
  'utf8',
);
const scripts = ['echarts.min.js', 'init.js'].map((file) =>
  readFileSync(new URL('../../assets/js/' + file, import.meta.url), 'utf8'),
);
const hashes = scripts.map(
  (script) => 'sha256-' + createHash('sha256').update(script).digest('base64'),
);
const html = `<!doctype html><html lang="ru"><head>
  <meta http-equiv="refresh" content="0;url=/blocked">
  </head><body>
  <section class="blk" data-block-id="trend" data-clickable="true">
  <div data-chart>
    <div data-chart-canvas style="height:180px"></div>
    <script type="application/json">${JSON.stringify(charts.line)}</script>
  </div>
  <script>document.body.dataset.untrusted = 'yes'</script>
  <img src="/blocked" onerror="document.body.dataset.untrusted = 'yes'">
  <form action="/blocked"><button>Отправить</button></form>
  <a href="/blocked">Ссылка</a>
  </section>
  ${scripts.map((script) => '<script>' + script + '</script>').join('')}
  </body></html>`;

for (const trusted of [true, false]) {
  test('@F26 изоляция HTML ' + (trusted ? 'с хешем графика' : 'без хешей'), async ({ page }) => {
    const leaks: string[] = [];
    await page.route('**/blocked*', (route) => {
      leaks.push(route.request().url());
      return route.abort();
    });
    const requests = await mock(page, {
      tables: [],
      html,
      script_hashes: trusted ? hashes : undefined,
    });
    await open(page, { uses_period: false });
    await button(page, 'Предпросмотр узла').click();
    await button(page, 'HTML').click();
    const shell = page.locator('iframe[title="HTML предпросмотра"]');
    await expect(shell).toHaveAttribute('sandbox', 'allow-scripts');
    const nested = shell.contentFrame().locator('iframe');
    await expect(nested).toHaveAttribute('sandbox', 'allow-scripts');
    const report = nested.contentFrame();
    await expect(report.getByText('Ссылка')).toBeVisible();
    const graph = report.locator('[data-chart-canvas] svg');
    if (trusted) {
      await expect(graph).toBeVisible();
      await graph.click();
    } else await expect(graph).toHaveCount(0);
    await expect(report.locator('[data-clickable]')).toHaveCount(0);
    await expect(report.locator('body')).not.toHaveAttribute('data-untrusted');
    await report.getByText('Ссылка').click();
    await report.getByText('Отправить').click();
    await expect(report.getByText('Ссылка')).toBeVisible();
    await expect(page).toHaveURL(/\/reports\/42\/edit$/);
    expect(leaks).toEqual([]);
    expect(requests).toEqual([expect.stringMatching(/runs\/preview$/)]);
  });
}

test('@E02 № 028 @R20 @E01 № 133 макет изолирует график и показывает результат остальных блоков', async ({
  page,
}) => {
  const leaks: string[] = [];
  await page.route('**/blocked*', (route) => {
    leaks.push(route.request().url());
    return route.abort();
  });
  const blocks = [
    { id: 'heading', type: 'heading', text: 'Отделы', w: 12 },
    { id: 'metric', type: 'metric', table: 'data', field: 'amount', w: 6 },
    { id: 'text', type: 'text', text: '${report.title}', w: 6 },
    { id: 'divider', type: 'divider', w: 12 },
    {
      id: 'trend',
      type: 'chart',
      w: 12,
      table: 'data',
      kind: 'line',
      x: 'day',
      series: [{ field: 'revenue' }],
    },
  ];
  const layout = {
    page: { orientation: 'portrait' },
    tabs: [
      { id: 'one', title: 'Сводка', rows: [] },
      { id: 'two', title: 'Подробности', rows: blocks.map((block) => ({ blocks: [block] })) },
    ],
  };
  const rendered = ['<h2>Отделы</h2>', '<b>1 203 ₽</b>', '<p>Продажи</p>', '<hr>'];
  const sections = rendered.map(
    (value, i) => `<section class="blk" data-block-id="${blocks[i]!.id}">${value}</section>`,
  );
  await mock(page, {
    tables: [],
    script_hashes: hashes,
    html: html
      .replace('</section>', '<details><summary>Значения графика</summary>125</details></section>')
      .replace('<body>', '<style>' + css + '</style><body>' + sections.join('')),
  });
  await open(page, {
    uses_period: false,
    nodes: [
      { id: 'data', component: 'src.http', properties: { card_uuid: 'https://example.test/data' } },
      {
        id: 'a',
        component: 'snk.report',
        inputs: ['data'],
        properties: { formats: ['html'], layout },
      },
    ],
  });
  await button(page, 'Макет').click();
  await button(page, 'Вкладка two · Подробности').click();
  await button(page, 'Получить выборку').click();
  const shell = (id: string) => page.locator(`iframe[title="Блок отчёта ${id}"]`);
  const inner = (id: string) => shell(id).contentFrame().locator('iframe');
  await expect(shell('trend')).toHaveAttribute('sandbox', 'allow-scripts');
  await expect(inner('trend')).toHaveAttribute('sandbox', 'allow-scripts');
  const graph = inner('trend').contentFrame();
  await expect(graph.locator('[data-chart-canvas] svg')).toBeVisible();
  await expect(graph.getByText('Ссылка')).toBeVisible();
  await page.getByRole('button', { name: /^Блок trend ·/ }).click();
  await graph.getByText('Значения графика').click();
  await expect(graph.locator('details')).toHaveAttribute('open', '');
  await expect(graph.locator('[data-clickable], a[href], [data-untrusted]')).toHaveCount(0);
  await expect(inner('heading').contentFrame().getByRole('heading')).toHaveText('Отделы');
  await expect(inner('metric').contentFrame().getByText('1 203 ₽')).toBeVisible();
  const text = inner('text').contentFrame().getByText('Продажи');
  await expect(text).toBeVisible();
  await expect(text).toHaveCSS('overflow-wrap', 'anywhere');
  await expect(inner('divider').contentFrame().getByRole('separator')).toBeVisible();

  await page.route('**/preview/render', (route) => {
    const field = route.request().postDataJSON().layout.tabs[1].rows[1].blocks[0].field;
    if (field === 'expired') return route.fulfill({ status: 403, json: { error: 'forbidden' } });
    return route.fulfill({
      json: {
        html: html.replace(
          '<body>',
          '<body>' + sections.filter((_, i) => blocks[i]!.id !== 'metric').join(''),
        ),
        script_hashes: hashes,
        blocks: blocks.map(({ id }) =>
          id === 'metric'
            ? {
                id,
                status: 'error',
                error: { code: 'render_failed', path: '', message: 'Нужна одна строка' },
              }
            : { id, status: 'ok' },
        ),
      },
    });
  });
  await page.getByRole('button', { name: /^Блок metric ·/ }).click();
  const field = page.getByLabel('Поле метрики');
  await field.fill('incorrect');
  await button(page, 'Исправить блок metric').click();
  await expect(page.getByRole('heading', { name: /Метрика · metric/ })).toBeFocused();
  await expect(shell('metric')).toHaveCount(0);
  await expect(graph.locator('[data-chart-canvas] svg')).toBeVisible();
  await expect(graph.locator('[data-clickable], a[href], [data-untrusted]')).toHaveCount(0);
  await field.fill('expired');
  await expect(page.getByRole('alert').filter({ hasText: 'Недостаточно прав' })).toBeVisible();
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(0);
  await expect(page.getByText('Нужна одна строка')).toHaveCount(0);
  expect(leaks).toEqual([]);
});
