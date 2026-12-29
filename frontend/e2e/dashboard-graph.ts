import type { Page } from '@playwright/test';
export async function graphCatalog(page: Page) {
  await page.route('**/api/v1/components', (r) =>
    r.fulfill({
      json: ['src.dataset', 'src.postgres', 'xf.sql'].map((name) => ({
        name,
        kind: name === 'xf.sql' ? 'transform' : 'source',
        inputs: { min: 0, max: 1 },
        outputs: { count: 1 },
      })),
    }),
  );
}
