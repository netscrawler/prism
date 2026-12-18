import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  use: {
    baseURL: process.env.SBOT_E2E_URL ?? 'http://127.0.0.1:8080',
    launchOptions: { executablePath: process.env.SBOT_CHROMIUM_PATH },
  },
});
