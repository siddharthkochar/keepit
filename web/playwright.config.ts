import { defineConfig } from '@playwright/test';

// Uses the installed Chrome. Without KEEPIT_URL every worker starts its own stand-in server (build first).
// With KEEPIT_URL the tests run against that server, one at a time, signing in as KEEPIT_USER / KEEPIT_PASSWORD.
export default defineConfig({
  testDir: 'tests/browser',
  fullyParallel: true,
  workers: process.env.KEEPIT_URL ? 1 : 3,
  timeout: 30000,
  reporter: 'line',
  use: {
    channel: 'chrome',
    headless: true,
    viewport: { width: 1280, height: 900 },
    permissions: ['clipboard-read', 'clipboard-write'],
    screenshot: 'only-on-failure',
  },
});
