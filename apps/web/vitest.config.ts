import { sveltekit } from '@sveltejs/kit/vite';
import kitOptions, { sourceAliases } from './sveltekit-options.ts';
import { svelteTesting } from '@testing-library/svelte/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  resolve: { alias: sourceAliases },
  plugins: [sveltekit(kitOptions), svelteTesting()],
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
