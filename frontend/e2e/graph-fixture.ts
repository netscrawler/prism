import type { RunJournalNode } from '../src/shared/api';
import { ownerRights } from './report-rights';
import { contracts } from './contracts';
import { expect, type Page } from '@playwright/test';

const nodes = [
  { id: 'a', component: 'src.http', output: 'orders' },
  { id: 'b', component: 'src.http', output: 'orders' },
  { id: 'sql', component: 'xf.sql', inputs: ['a'] },
  { id: 'end', component: 'xf.sql', inputs: ['sql'] },
];
export const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
export async function open(page: Page, extra = {}, archived = false) {
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id: 'editor',
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role: 'editor',
        source: 'local',
        permissions: [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        personal_delivery: { email: null, telegram: null },
        csrf_token: 'csrf',
        report_timezone: 'Europe/Moscow',
      },
    }),
  );
  await contracts(page);
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        id: '42',
        version: 1,
        revision: 1,
        archived,
        active: 'active' in extra && extra.active,
        ...ownerRights,
        dsl: { schema_version: 2, name: 'Sales', title: 'Продажи', nodes, ...extra },
      },
    }),
  );
  await page.goto('/reports/42/edit');
  await expect(button(page, 'JSON')).toBeVisible();
  await button(page, 'Схема').click({ timeout: 3000 });
}
export async function mock(page: Page, artifact: object, node?: RunJournalNode) {
  const expires = Date.now() + 3600000;
  const targets = new Map<string, string>();
  const failed = node?.state === 'failed';
  const requests: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && !r.url().endsWith('/editor/postgres/completions'))
      requests.push(r.url());
  });
  await page.route('**/api/v1/runs/preview', async (r) => {
    const body = r.request().postDataJSON();
    const id = body.sample ? crypto.randomUUID() : '11111111-1111-4111-8111-111111111111';
    targets.set(id, body.node_id);
    expect(body).toMatchObject({
      mode: 'preview',
      scope: 'branch',
      dsl: { schema_version: 2 },
    });
    await r.fulfill({ status: 202, json: { run_id: id, status_url: '/api/v1/runs/' + id } });
  });
  await page.route(/\/api\/v1\/runs\/[0-9a-f-]+$/, (r) => {
    const id = r.request().url().split('/').pop()!;
    const target = targets.get(id);
    if (!target) return r.fallback();
    return r.fulfill({
      json: {
        id,
        type: 'preview',
        nodes: node ? [node] : [],
        deliveries: [],
        mode: 'preview',
        state: failed ? 'failed' : 'succeeded',
        error: failed ? { code: 'run_failed', message: 'private-driver' } : undefined,
        created_at: new Date(),
        artifacts: failed
          ? []
          : [
              {
                id,
                export_node: target,
                format: 'json',
                name: 'preview.json',
                size_bytes: 123,
                expires_at: new Date(expires),
                download_url: '/api/v1/runs/' + id + '/artifacts/' + id,
              },
            ],
      },
    });
  });
  await page.route('**/api/v1/runs/*/artifacts/*', (r) =>
    targets.has(r.request().url().split('/').pop()!) ? r.fulfill({ json: artifact }) : r.fallback(),
  );
  return requests;
}

export async function captureSample(page: Page, name: string) {
  const expires_at = await page.evaluate(() => new Date(Date.now() + 300000).toISOString());
  await page.route(
    '**/artifacts/*',
    (r) =>
      r.fulfill({
        json: {
          tables: [
            { name, columns: [{ name: 'amount', type: 'integer' }], rows: [], row_count: 0 },
          ],
          sample: { row_count: 0, truncated: false, expires_at },
        },
      }),
    { times: 1 },
  );
  await button(page, 'Выбрать ' + name).click();
  const sent = page.waitForResponse('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  await expect(page.getByText(/Выборка для обработки/)).toBeVisible();
  const response = await sent;
  return {
    sample_draft_id: response.request().postDataJSON().sample_draft_id,
    sample_runs: { [name]: (await response.json()).run_id },
  };
}
