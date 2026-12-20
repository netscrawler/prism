import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import charts from '../../internal/export/render/html/testdata/chart-options.json' with { type: 'json' };
import { button, mock, open } from './graph-fixture';

const scripts = ['echarts.min.js', 'init.js'].map((file) =>
  readFileSync(new URL('../../assets/js/' + file, import.meta.url), 'utf8'),
);
const hashes = scripts.map(
  (script) => 'sha256-' + createHash('sha256').update(script).digest('base64'),
);
const html = `<!doctype html><html lang="ru"><head>
  <meta http-equiv="refresh" content="0;url=/blocked">
  </head><body>
  <div data-chart data-clickable="true" data-block-id="sales">
    <div data-chart-canvas style="height:180px"></div>
    <script type="application/json">${JSON.stringify(charts.line)}</script>
  </div>
  ${scripts.map((script) => '<script>' + script + '</script>').join('')}
  <script>document.body.dataset.untrusted = 'yes'</script>
  <img src="/blocked" onerror="document.body.dataset.untrusted = 'yes'">
  <form action="/blocked"><button>Отправить</button></form>
  <a href="/blocked">Ссылка</a>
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
