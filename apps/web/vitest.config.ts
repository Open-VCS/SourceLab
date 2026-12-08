import { sveltekit } from '@sveltejs/kit/vite';
import { svelteTesting } from '@testing-library/svelte/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [sveltekit(), svelteTesting()],
  test: {
    environment: 'jsdom',
    include: ['tests/**/*.test.{ts,mjs}'],
    coverage: {
      include: ['src/**'],
      exclude: [
        'src/lib/repositories/model.ts',
        'src/routes/**/+page.ts',
        'src/routes/**/+layout.ts',
      ],
    },
  },
});
