import { graphCatalog } from './dashboard-graph';
import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const dashboard = '**/api/v1' + path;
const source = '00000000-0000-4000-8000-000000000003';

for (const kind of ['connections', 'datasets']) {
  test('Разрешение источника дашборда — ' + kind, async ({ page }) => {
    await session(page);
    await graphCatalog(page);
    const pg = kind === 'connections';
    const name = pg ? 'warehouse' : 'Заказы';
    const item = {
      id: source,
      name,
      level: 'manage',
      published: true,
      kind: 'postgres',
      postgres: { host: 'pg.local', database: 'reports', port: 5432 },
    };
    const node = pg
      ? {
          id: 'orders',
          component: 'src.postgres',
          connection: name,
          properties: { query: 'select 1' },
        }
      : {
          id: 'orders',
          component: 'src.dataset',
          properties: { dataset_id: source, table: 'orders' },
        };
    await page.route(dashboard, (r) => r.fulfill({ json: { id, name: 'Продажи', level: 'edit' } }));
    await page.route(dashboard + '/draft', (r) =>
      r.fulfill({
        headers: { ETag: '"7"' },
        json: { name: 'Продажи', definition: { schema_version: 2, nodes: [node], panels: [] } },
      }),
    );
    await page.route('**/api/v1/dictionaries', (r) => r.fulfill({ json: { connections: [item] } }));
    await page.route('**/api/v1/datasets?*', (r) =>
      r.fulfill({ json: { items: [item], total: 1 } }),
    );
    await page.route('**/api/v1/datasets/' + source + '/source', (r) =>
      r.fulfill({ json: { version: 1, tables: ['orders'], parameters: [] } }),
    );
    let owner = false;
    await page.route('**/api/v1/connections?*', (r) => {
      expect(new URL(r.request().url()).searchParams.get('mine')).toBe('true');
      return r.fulfill({ json: owner ? { items: [item], total: 1 } : { items: [], total: 0 } });
    });
    let attempts = 0;
    const tag = () =>
      '"' + (pg ? 'connection' : 'dataset') + ':' + source + ':' + (2 + attempts) + '"';
    await page.route('**/api/v1/' + kind + '/' + source, (r) =>
      r.fulfill({ json: item, headers: { ETag: tag() } }),
    );
    await page.route(dashboard + '/' + kind + '/' + source, (r) => {
      expect(r.request().method()).toBe('PUT');
      expect(r.request().headers()['if-match']).toBe(tag());
      if (++attempts === 1) return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      return r.fulfill({ status: 204 });
    });
    await page.goto(path + '?edit=1');
    await page.getByRole('button', { name: 'Данные', exact: true }).click();
    const approve = page.getByRole('button', { name: 'Разрешить доступ дашборду' });
    const dialog = page.getByRole('dialog');
    if (pg) {
      await approve.click();
      await expect(page.getByText(/Доступ может разрешить владелец/)).toBeVisible();
      expect(attempts).toBe(0);
      owner = true;
    }
    await approve.click();
    await expect(dialog).toContainText(pg ? 'pg.local' : name);
    await dialog.getByText('Отмена').click();
    expect(attempts).toBe(0);
    await approve.click();
    await dialog.getByRole('button', { name: 'Разрешить' }).click();
    await expect(page.getByText('Источник изменился. Проверьте его заново.')).toBeVisible();
    await approve.click();
    await dialog.getByRole('button', { name: 'Разрешить' }).click();
    await expect(page.getByText('Доступ дашборду разрешён.')).toBeVisible();
    expect(attempts).toBe(2);
  });
}
