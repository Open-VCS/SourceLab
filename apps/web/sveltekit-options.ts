import { fileURLToPath } from 'node:url';
import type { sveltekit } from '@sveltejs/kit/vite';
import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

const config: NonNullable<Parameters<typeof sveltekit>[0]> = {
  preprocess: vitePreprocess(),
  ...(process.env.SOURCELAB_WEB_BUILD_VERSION
    ? { version: { name: process.env.SOURCELAB_WEB_BUILD_VERSION } }
    : {}),
  adapter: adapter({ fallback: 'index.html' }),
  paths: {
    relative: true,
  },
};

export const sourceAliases = { $lib: fileURLToPath(new URL('./src/lib', import.meta.url)) };

export default config;
