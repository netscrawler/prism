import { expect, test } from '@playwright/test';
import { contracts, openEditor } from './contracts';
import { button } from './graph-fixture';
import { id, session } from './lua-fixture';

const api = '**/api/v1/crons';
const headers = { ETag: '"1"' };
const cron = {
  id,
  name: 'Смена',
  actions: { view: true, use: true, edit: true, manage: true },
  revision: 1,
  cron: '0 8 * * *',
  enabled: true,
  usages: { reports: [] },
  next_runs: [],
  scheduler: { desired_revision: 1, applied_revision: 1, state: 'applied' },
};

test('@F37 возврат из расписания и получателя сохраняет черновик и обновляет варианты', async ({
  page,
}) => {
  await contracts(page);
  const recipient = {
    id,
    name: 'Склад',
    available: true,
    actions: { view: true, use: true, edit: true, manage: true },
    revision: 1,
    type: 'smb',
    remote_path: '/data',
    usages: { reports: [] },
  };
  let enabled = true;
  await page.route(api + '?*', (r) =>
    r.fulfill({ json: { items: [{ ...cron, enabled }], total: 1 } }),
  );
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: cron }));
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({ json: { items: [recipient], total: 1 } }),
  );
  await page.route('**/api/v1/recipients/' + id, (r) => r.fulfill({ headers, json: recipient }));
  await openEditor(page, []);
  const settings = button(page, 'Свойства');
  await settings.click();
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Отгрузки');
  const schedule = page.getByRole('checkbox', { name: /Смена/ });
  const destination = page.getByRole('checkbox', { name: /Склад/ });
  await schedule.check();
  await destination.check();
  await page.getByRole('link', { name: 'Открыть расписание Смена' }).click();
  await expect(page.getByLabel('Выражение cron')).toHaveValue(cron.cron);
  await expect(page.getByLabel('Событие')).toHaveCount(0);
  await expect(button(page, 'Удалить расписание')).toHaveCount(0);
  enabled = false;
  await page.goBack();
  await settings.click();
  await expect(schedule).toHaveAccessibleName(/выключено/);
  await expect(schedule).toBeChecked();
  await page.getByRole('link', { name: 'Открыть получателя Склад' }).click();
  await expect(page.getByLabel('Путь SMB')).toHaveValue('/data');
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goBack();
  await settings.click();
  await expect(title).toHaveValue('Отгрузки');
  await expect(destination).toBeChecked();
  await expect(schedule).toHaveAccessibleName(/нет в списке/);
  await expect(schedule).toBeChecked();
  await expect(page.getByRole('link', { name: 'Открыть расписание Смена' })).toHaveCount(0);
});

test('@F37 возвращает поиск и фокус, после удаления открывает предыдущую страницу', async ({
  page,
}) => {
  await session(page, 'admin');
  let deleted = false;
  const first = {
    ...cron,
    id: '00000000-0000-4000-8000-000000000003',
    name: 'Смена 1',
    enabled: false,
  };
  await page.route(api + '?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    if (params.get('q') !== 'Смен') return r.fulfill({ json: { items: [], total: 0 } });
    const items = params.get('offset') === '50' ? (deleted ? [] : [cron]) : [first];
    return r.fulfill({ json: { items, total: deleted ? 50 : 51 } });
  });
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: cron });
    expect(r.request().method()).toBe('DELETE');
    expect(r.request().headers()['if-match']).toBe(headers.ETag);
    deleted = true;
    return r.fulfill({
      status: 204,
      headers: { 'X-Scheduler-Desired-Revision': '2', 'X-Scheduler-Applied-Revision': '2' },
    });
  });
  await page.goto('/crons');
  const search = page.getByRole('searchbox');
  await search.fill('Смен');
  await expect(page.getByRole('row', { name: /Смена 1/ })).toContainText('выключено');
  await button(page, 'Далее').click();
  const last = page.getByRole('link', { name: 'Смена', exact: true });
  await last.click();
  await button(page, 'К расписаниям').click();
  await expect(last).toBeFocused();
  await last.click();
  await button(page, 'Удалить расписание').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить расписание' }).click();
  await expect(page.getByRole('link', { name: 'Смена 1' })).toBeVisible();
  await expect(button(page, 'Далее')).toHaveCount(0);
  await expect(search).toHaveValue('Смен');
  await expect(search).toBeFocused();
});
