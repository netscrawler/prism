import { expect, type Locator } from '@playwright/test';

export const colors = {
  dark: {
    good: 'rgb(115, 191, 105)',
    warn: 'rgb(255, 179, 87)',
    bad: 'rgb(255, 113, 130)',
    second: 'rgb(170, 179, 197)',
  },
  light: {
    good: 'rgb(40, 119, 53)',
    warn: 'rgb(153, 80, 10)',
    bad: 'rgb(193, 38, 64)',
    second: 'rgb(63, 71, 86)',
  },
};

export async function expectIndicator(scope: Locator, label: string, icon: string, color: string) {
  const svg = scope
    .getByText(label, { exact: true })
    .locator('svg[aria-hidden="true"].lucide-' + icon);
  await expect(svg).toBeVisible();
  await expect(svg).toHaveCSS('color', color);
}
