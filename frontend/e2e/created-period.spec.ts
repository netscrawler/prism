import { expect, test, type Page } from '@playwright/test';
import { session } from './lua-fixture';

const list = /\/api\/v1\/runs\?/;
test.use({ timezoneId: 'Europe/Moscow' });

test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date('2026-12-10T12:00:00Z'));
  await session(page, 'viewer', 'Europe/Berlin');
  await page.route('**/api/v1/runs/filter-options', (r) =>
    r.fulfill({ json: { reports: [], actors: [] } }),
  );
  await page.route(list, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/runs');
  await expect(page.getByText('Нет доступных запусков.')).toBeVisible();
});

function button(page: Page, name: string) {
  return page.getByRole('button', { name, exact: true });
}

async function apply(page: Page, action = 'Применить') {
  const request = page.waitForRequest(list);
  await button(page, action).click();
  return new URL((await request).url()).searchParams;
}

test('@G06 № 072 @R12 один день, время обеих границ и неверный порядок', async ({ page }) => {
  const period = button(page, 'Период создания');
  await period.press('Enter');
  const day = button(page, '8 декабря 2026');
  await day.click();
  await day.click();
  await page.getByLabel('Время начала').fill('09:30');
  await page.getByLabel('Время окончания').fill('09:30');
  const error = 'Конец интервала должен быть позже начала.';
  await expect(page.getByRole('dialog').getByRole('alert')).toHaveText(error);
  await expect(page.getByLabel('Время окончания')).toHaveAccessibleDescription(error);
  await expect(button(page, 'Готово')).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(period).toBeFocused();
  let requests = 0;
  page.on('request', (request) => {
    if (list.test(request.url())) requests++;
  });
  await button(page, 'Применить').click();
  await expect(period).toBeFocused();
  await expect(page.getByText('Конец интервала должен быть позже начала.')).toBeVisible();
  expect(requests).toBe(0);
  await period.click();
  await expect(day).toHaveAttribute('data-selected', 'true');
  await expect(page.getByLabel('Время начала')).toHaveValue('09:30');
  await page.getByLabel('Время окончания').fill('19:45');
  await button(page, 'Готово').click();
  await expect(period).toHaveText(/08\.12\.2026 09:30.*08\.12\.2026 19:45.*Europe\/Moscow/);
  const query = await apply(page);
  expect(query.get('from')).toBe('2026-12-08T06:30:00.000Z');
  expect(query.get('to')).toBe('2026-12-08T16:45:00.000Z');
  await period.click();
  const next = button(page, '9 декабря 2026');
  await next.click();
  await next.click();
  await button(page, 'Готово').click();
  await expect(period).toHaveText(/09\.12\.2026 09:30.*09\.12\.2026 19:45/);
  const reset = await apply(page, 'Сбросить');
  expect(reset.has('from') || reset.has('to')).toBe(false);
  await expect(period).toHaveText('За всё время');
});

test('@UX01.03 @R12 через границу месяца, повторное открытие и одна граница', async ({ page }) => {
  const period = button(page, 'Период создания');
  await period.click();
  await button(page, '30 декабря 2026').click();
  await button(page, 'Следующий месяц').click();
  await button(page, '2 января 2027').click();
  await button(page, 'Готово').click();
  const query = await apply(page);
  expect(query.get('from')).toBe('2026-12-29T21:00:00.000Z');
  expect(query.get('to')).toBe('2027-01-02T21:00:00.000Z');
  await period.click();
  await expect(button(page, '31 декабря 2026')).toHaveAttribute('data-in-range', 'true');
  await button(page, 'Убрать начало').click();
  await button(page, 'Готово').click();
  const until = await apply(page);
  expect(until.has('from')).toBe(false);
  expect(until.get('to')).toBe(query.get('to'));
  await period.click();
  await button(page, '1 января 2027').click();
  await button(page, 'Готово').click();
  await expect(period).toHaveText(/01\.01\.2027 00:00.*02\.01\.2027 включительно/);
  await period.click();
  await button(page, 'Убрать конец').click();
  await button(page, '3 января 2027').click();
  await button(page, 'Готово').click();
  await expect(period).toHaveText(/01\.01\.2027 00:00.*03\.01\.2027 включительно/);
});

test('@R12 на телефоне календарь помещается по ширине, время и подтверждение доступны', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await button(page, 'Фильтры').click();
  const period = button(page, 'Период создания');
  await period.click();
  const dialog = page.getByRole('dialog', { name: 'Период создания' });
  await button(page, '12 декабря 2026').click();
  await button(page, '13 декабря 2026').click();
  await expect(button(page, 'Готово')).toBeInViewport({ ratio: 1 });
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  await page.getByLabel('Время окончания').fill('09:30');
  await button(page, 'Готово').click();
  await expect(period).toHaveText(/12\.12\.2026 00:00.*13\.12\.2026 09:30/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
});

test.describe('Перевод часов', () => {
  test.use({ timezoneId: 'Europe/Berlin' });
  for (const [day, months, from, to] of [
    ['29 марта 2026', 9, '2026-03-28T23:00:00.000Z', '2026-03-29T22:00:00.000Z'],
    ['25 октября 2026', 2, '2026-10-24T22:00:00.000Z', '2026-10-25T23:00:00.000Z'],
  ] as const) {
    test(`@UX01.03 @G06 № 072 календарные сутки ${day}`, async ({ page }) => {
      await button(page, 'Период создания').click();
      for (let i = 0; i < months; i++) await button(page, 'Предыдущий месяц').click();
      await button(page, day).click();
      await button(page, day).click();
      await button(page, 'Готово').click();
      const query = await apply(page);
      expect(query.get('from')).toBe(from);
      expect(query.get('to')).toBe(to);
    });
  }

  test('@R12 несуществующее время не сдвигается на час', async ({ page }) => {
    await button(page, 'Период создания').click();
    for (let i = 0; i < 9; i++) await button(page, 'Предыдущий месяц').click();
    await button(page, '29 марта 2026').click();
    await page.getByLabel('Время начала').fill('02:30');
    await expect(button(page, 'Готово')).toBeDisabled();
    await page.keyboard.press('Escape');
    await button(page, 'Применить').click();
    await expect(page.getByRole('alert')).toContainText('не существует');
    await expect(button(page, 'Период создания')).toBeFocused();
  });
});

test('@G07 № 015, 019 длинный период не меняет высоту поля, действия остаются вместе', async ({
  page,
}) => {
  const period = button(page, 'Период создания');
  const before = await period.boundingBox();
  await period.press('Enter');
  await button(page, '1 декабря 2026').click();
  await button(page, '31 декабря 2026').click();
  await button(page, 'Готово').click();
  await expect(period).toHaveAccessibleDescription(/01.12.2026.*31.12.2026.*Europe\/Moscow/);
  expect((await period.boundingBox())?.height).toBe(before?.height);
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 800 });
    if (width === 360) await button(page, 'Фильтры').click();
    const apply = await button(page, 'Применить').boundingBox();
    const reset = await button(page, 'Сбросить').boundingBox();
    expect(apply!.y).toBe(reset!.y);
    await period.press('Enter');
    await expect(page.getByRole('dialog')).toContainText('По 31.12.2026');
    await page.keyboard.press('Escape');
  }
});

test('@UX01.03 один день виден без следующей полуночи', async ({ page }) => {
  const period = button(page, 'Период создания');
  await period.click();
  const day = button(page, '8 декабря 2026');
  await day.click();
  await day.click();
  await expect(page.locator('[data-selected=true]')).toHaveText(['8']);
  await expect(button(page, '9 декабря 2026')).toHaveAttribute('aria-pressed', 'false');
  await button(page, 'Готово').click();
  await expect(period).toContainText('по 08.12.2026 включительно');
  const query = await apply(page);
  expect(query.get('to')).toBe('2026-12-08T21:00:00.000Z');
  await expect(page.getByRole('status', { name: 'Применённые фильтры' })).toContainText(
    'по 08.12.2026 включительно',
  );
  await period.click();
  await expect(day).toHaveAttribute('aria-pressed', 'true');
});

for (const [first, next, week] of [
  ['31 декабря 2026', '1 января 2027', '7 января 2027'],
  ['29 февраля 2028', '1 марта 2028', '7 марта 2028'],
] as const) {
  test('@UX01.03 стрелки через ' + first, async ({ page }) => {
    if (first.startsWith('29')) await page.clock.setFixedTime(new Date('2028-02-20T12:00:00Z'));
    await button(page, 'Период создания').click();
    await button(page, first).press('Enter');
    for (const [key, date] of [
      ['ArrowRight', next],
      ['ArrowLeft', first],
      ['ArrowDown', week],
      ['ArrowUp', first],
      ['ArrowRight', next],
    ] as const) {
      await page.keyboard.press(key);
      await expect(button(page, date)).toBeFocused();
    }
    await page.keyboard.press('Enter');
    await expect(button(page, next)).toHaveAttribute('aria-pressed', 'true');
    await button(page, 'Предыдущий месяц').click();
    await expect(button(page, first)).toHaveAttribute('aria-pressed', 'true');
  });
}

test('@UX01.03 при переходе назад в низком окне виден весь день', async ({ page }) => {
  await page.setViewportSize({ width: 667, height: 320 });
  await page.clock.setFixedTime(new Date('2026-09-10T12:00:00Z'));
  await button(page, 'Фильтры').click();
  await button(page, 'Период создания').click();
  await button(page, '1 сентября 2026').press('Enter');
  const y = await page.evaluate(() => scrollY);
  await page.keyboard.press('ArrowLeft');
  const last = button(page, '31 августа 2026');
  await expect(last).toBeFocused();
  await expect(last).toBeInViewport({ ratio: 1 });
  expect(await page.evaluate(() => scrollY)).toBe(y);
});

test('@UX01.03 стрелка после щелчка по дню соседнего месяца', async ({ page }) => {
  await button(page, 'Период создания').click();
  await button(page, '1 января 2027').click();
  await page.keyboard.press('ArrowRight');
  await expect(button(page, '2 января 2027')).toBeFocused();
  await expect(button(page, '1 января 2027')).toHaveAttribute('aria-pressed', 'true');
});
