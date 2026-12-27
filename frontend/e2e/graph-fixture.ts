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
const id = '11111111-1111-4111-8111-111111111111';
const status = '/api/v1/runs/' + id;
const url = status + '/artifacts/' + id;
export async function mock(page: Page, artifact: object, node?: RunJournalNode) {
  const expires = Date.now() + 3600000;
  const failed = node?.state === 'failed';
  const requests: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && !r.url().endsWith('/editor/postgres/completions'))
      requests.push(r.url());
  });
  await page.route('**/api/v1/runs/preview', async (r) => {
    expect(r.request().postDataJSON()).toMatchObject({
      mode: 'preview',
      scope: 'branch',
      dsl: { schema_version: 2 },
    });
    await r.fulfill({ status: 202, json: { run_id: id, status_url: status } });
  });
  await page.route('**' + status, (r) =>
    r.fulfill({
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
                export_node: node?.node_id ?? 'a',
                format: 'json',
                name: 'preview.json',
                size_bytes: 123,
                expires_at: new Date(expires),
                download_url: url,
              },
            ],
      },
    }),
  );
  await page.route('**' + url, (r) => r.fulfill({ json: artifact }));
  return requests;
}
