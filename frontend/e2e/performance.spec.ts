import { ownerRights, readerRights } from './report-rights';
import { expect, test, type Page } from '@playwright/test';
import { button, mock, open } from './graph-fixture';
import { contracts } from './contracts';
import { id, session } from './lua-fixture';

const repeats = 20;
test.use({ viewport: { width: 1280, height: 720 } });
test.skip(process.env.PRISM_E2E_U40 !== '1', 'U40 измеряется отдельно на контрольном профиле');

test.beforeEach(async ({ page }) => {
  test.setTimeout(150_000);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Network.enable');
  await cdp.send('Network.setCacheDisabled', { cacheDisabled: true });
  await cdp.send('Network.emulateNetworkConditions', {
    offline: false,
    latency: 50,
    downloadThroughput: 10_000_000 / 8,
    uploadThroughput: 10_000_000 / 8,
  });
});

function budget(action: string, values: number[], limit: number) {
  expect(values).toHaveLength(repeats);
  const p95 = [...values].sort((a, b) => a - b)[18]!;
  console.log(JSON.stringify({ action, values, p95, limit }));
  expect.soft(p95, action).toBeLessThanOrEqual(limit);
}

test('@F43 U40 холодное открытие каталога', async ({ page }) => {
  await session(page, 'viewer');
  const items = Array.from({ length: 50 }, (_, i) => ({
    id: String(i + 1),
    name: 'sales_' + i,
    title: 'Продажи ' + i,
    active: true,
    ...readerRights,
    uses_period: true,
  }));
  await page.route('**/api/v1/reports?*', (route) =>
    route.fulfill({ json: { items, total: items.length } }),
  );
  const times: number[] = [];
  for (let i = 0; i < repeats; i++) {
    await page.goto('/reports', { waitUntil: 'commit' });
    const ready = await page.waitForFunction(() => {
      const search = document.querySelector('#report-search:enabled');
      const rows = document.querySelectorAll('table[aria-label="Список отчётов"] tbody tr');
      if (search?.checkVisibility() && rows.length === 50 && rows[0]?.checkVisibility())
        return new Promise<number>((resolve) =>
          requestAnimationFrame(() => resolve(performance.now())),
        );
    });
    times.push((await ready.jsonValue())!);
  }
  budget('Каталог', times, 3000);
});

async function measure(page: Page, name: string, target: string) {
  await page.evaluate((target) => {
    performance.clearMeasures('reaction');
    document.addEventListener(
      'click',
      (event) => {
        function frame() {
          const element = document.querySelector(target);
          if (
            element?.checkVisibility({ visibilityProperty: true }) &&
            (!element.matches('button') || element.textContent === 'Отправляем…')
          ) {
            requestAnimationFrame(() =>
              performance.measure('reaction', { start: event.timeStamp }),
            );
          } else requestAnimationFrame(frame);
        }
        requestAnimationFrame(frame);
      },
      { capture: true, once: true },
    );
  }, target);
  await button(page, name).click();
  const result = await page.waitForFunction(
    () => performance.getEntriesByName('reaction')[0]?.duration,
    undefined,
    { timeout: 5000 },
  );
  return (await result.jsonValue())!;
}

test('@F43 U40 свойства узла и готовая выборка', async ({ page }) => {
  const columns = Array.from({ length: 20 }, (_, i) => ({ name: 'col_' + i, type: 'string' }));
  const rows = Array.from({ length: 100 }, (_, i) => columns.map((c) => c.name + '_' + i));
  await mock(page, { tables: [{ name: 'a', columns, row_count: rows.length, rows }] });
  const nodes = [
    { id: 'a', component: 'src.http' },
    { id: 'b', component: 'src.http' },
    ...Array.from({ length: 98 }, (_, i) => ({
      id: 'query_' + i,
      component: 'xf.sql',
      inputs: i < 22 ? ['a', 'b'] : ['query_' + (i - 22)],
    })),
  ];
  await open(page, { nodes, uses_period: false });
  await expect(page.locator('input[name="id"]')).toHaveValue('a');
  const properties: number[] = [];
  const preview: number[] = [];
  for (let i = 0; i < repeats; i++) {
    const id = i % 2 === 0 ? 'b' : 'a';
    properties.push(
      await measure(
        page,
        'Выбрать ' + id,
        'fieldset:has(input[name="id"][value="' + id + '"]) [aria-label="Свойства компонента"]',
      ),
    );
  }
  budget('Свойства', properties, 200);
  await button(page, 'Предпросмотр узла').click();
  const last = 'footer tbody tr:nth-child(100) td:nth-child(20)';
  await expect(page.locator(last)).toHaveText('col_19_99');
  for (let i = 0; i < repeats; i++) {
    await button(page, 'Поля').click();
    await expect(page.locator(last)).toHaveCount(0);
    preview.push(await measure(page, 'Результат', last));
  }
  budget('Выборка', preview, 200);
});

test('@F43 U40 отправка запуска до ответа сервера', async ({ page }) => {
  const nodes = [
    { id: 'out', component: 'snk.report', properties: { title: 'Итоги', formats: ['csv'] } },
  ];
  const path = '/reports/' + id;
  await session(page);
  await contracts(page);
  await page.route('**/api/v1' + path, (route) =>
    route.fulfill({
      headers: { ETag: '"1"' },
      json: {
        id,
        revision: 1,
        version: 1,
        active: false,
        archived: false,
        ...ownerRights,
        dsl: { name: 'Sales', title: 'Продажи', schema_version: 2, uses_period: false, nodes },
      },
    }),
  );
  let requests = 0;
  await page.route('**/api/v1/runs/test', async (route) => {
    expect(route.request().method()).toBe('POST');
    requests++;
    await page.waitForFunction(() => performance.getEntriesByName('reaction').length);
    await expect(button(page, 'Отправляем…')).toBeDisabled();
    await route.fulfill({ status: 422, json: { error: 'validation_failed' } });
  });
  await page.goto(path + '/edit');
  const times: number[] = [];
  for (let i = 0; i < repeats; i++) {
    times.push(await measure(page, 'Тестовый запуск', 'dialog button:disabled:last-child'));
    await expect(page.getByRole('dialog')).toContainText('Проверьте введённые данные.');
    await button(page, 'К редактору').click();
    expect(requests).toBe(i + 1);
  }
  budget('Запуск', times, 200);
});
