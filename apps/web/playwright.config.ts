import { defineConfig } from '@playwright/test';

const previewProject = {
  name: 'preview',
  use: { baseURL: 'http://127.0.0.1:4173' },
  webServer: {
    command: 'npm run dev -- --host 127.0.0.1 --port 4173',
    url: 'http://127.0.0.1:4173',
    timeout: 120_000,
    reuseExistingServer: false,
  },
};

const webServer = process.argv.includes('--project=api') ? undefined : previewProject.webServer;

export default defineConfig({
  testDir: './tests/playwright',
  timeout: 120_000,
  webServer,
  projects: [
    {
      name: previewProject.name,
      use: previewProject.use,
    },
    {
      name: 'api',
      use: { baseURL: 'http://127.0.0.1:18080' },
    },
  ],
});
