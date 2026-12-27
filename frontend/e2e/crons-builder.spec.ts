import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

test('@B06 интервал с клавиатуры, ручной ввод и повторное открытие чисел месяца', async ({
  page,
}) => {
  await session(page, 'admin');
  const api = '**/api/v1/crons';
  const cron = {
    id,
    name: 'План',
    cron: '0 9 * * 1-5',
    description: null,
    revision: 1,
    enabled: false,
    actions: { view: true, edit: true, manage: true, use: true },
    usages: { reports: [] },
    scheduler: { desired_revision: 5, applied_revision: 5, state: 'applied' },
    next_runs: [],
  };
  await page.route(api + '/preview', (r) => r.fulfill({ json: { next_runs: [] } }));
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON().cron).toBe('0 9 1,15 * *');
      cron.cron = '0 9 1,15 * *';
      cron.revision++;
    }
    return r.fulfill({ headers: { ETag: '"v' + cron.revision + '"' }, json: cron });
  });
  await page.goto('/crons/' + id);
  const expression = page.getByLabel('Выражение cron');
  const mode = page.getByLabel('Режим запуска');
  await mode.press('End');
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeDisabled();
  await page.getByLabel('Интервал, минут').pressSequentially('15');
  await page.getByRole('combobox', { name: 'С часа', exact: true }).press('8');
  await page.getByLabel('По час включительно').pressSequentially('18');
  await expect(expression).toHaveValue('*/15 8-18 * * 1-5');
  await expression.fill('0 9 1,15 * *');
  await expect(page.getByLabel('Время запуска')).toHaveValue('09:00');
  const date = (n: number) => page.getByRole('button', { name: n + ' число', exact: true });
  await expect(date(15)).toHaveAttribute('aria-pressed', 'true');
  await date(15).press('Space');
  await expect(expression).toHaveValue('0 9 1 * *');
  await date(15).press('Space');
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Расписание сохранено.')).toBeVisible();
  await page.reload();
  await expect(date(1)).toHaveAttribute('aria-pressed', 'true');
  await expect(date(15)).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('combobox', { name: 'Месяцы', exact: true }).selectOption('custom');
  await page.getByRole('button', { name: 'Февраль' }).click();
  await expect(expression).toHaveValue('0 9 1,15 2 *');
});
