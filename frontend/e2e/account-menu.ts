import type { Page } from '@playwright/test';

export function avatar(page: Page) {
  return page.getByRole('button', { name: 'Меню пользователя', exact: true });
}

export async function accountLink(page: Page, name: string) {
  await avatar(page).click();
  await page.getByRole('banner').getByRole('link', { name, exact: true }).click();
}

export async function accountAction(
  page: Page,
  name: 'Выйти' | 'Тёмная' | 'Светлая' | 'Системная',
) {
  await avatar(page).click();
  if (name !== 'Выйти') await page.getByRole('button', { name: /^Тема / }).click();
  await page.getByRole('button', { name, exact: true }).click();
}
