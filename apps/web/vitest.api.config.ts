import { defineConfig } from 'vitest/config';

export default defineConfig({
  test: {
    environment: 'node',
    include: ['tests/actix-api.integration.ts'],
    testTimeout: 10_000,
  },
});
