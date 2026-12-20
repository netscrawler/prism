import type { Page } from '@playwright/test';

export const id = '00000000-0000-4000-8000-000000000002';
export const api = '/api/v1/scripts';

export async function session(page: Page, role = 'editor', zone = 'Europe/Moscow') {
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id,
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role,
        source: 'local',
        permissions: [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        csrf_token: 'csrf',
        report_timezone: zone,
      },
    }),
  );
}
