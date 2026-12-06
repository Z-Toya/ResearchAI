import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './real-e2e',
  timeout: 180_000,
  use: { baseURL: process.env.RESEARCHAI_URL || 'http://127.0.0.1:8080', channel: 'chrome', headless: true, viewport: { width: 1440, height: 1000 } },
});
