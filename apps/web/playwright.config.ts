import { defineConfig } from '@playwright/test';
import { fileURLToPath } from 'node:url';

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

const requestedProjects = process.argv.flatMap((arg, i) =>
  arg === '--project' ? [process.argv[i + 1]] : arg.startsWith('--project=') ? [arg.slice(10)] : [],
);
const includesPreview = requestedProjects.length === 0 || requestedProjects.some((name) => name !== 'api');

export default defineConfig({
  testDir: './tests/playwright',
  // The preview suite renders WASM and WebGL assets; cap local background
  // Chromium load to avoid tabs crashing while Go and frontend tools are warm.
  workers: includesPreview ? 2 : undefined,
  use: {
    serviceWorkers: 'block',
    launchOptions: {
      args: ['--mute-audio', '--disable-audio-output'],
    },
  },
  timeout: 120_000,
  webServer: includesPreview ? previewProject.webServer : undefined,
  globalSetup: includesPreview ? fileURLToPath(new URL('./tests/playwright/prepare-unreal.ts', import.meta.url)) : undefined,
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
