import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
  preprocess: vitePreprocess(),
  kit: {
    ...(process.env.VERSIONLAB_WEB_BUILD_VERSION
      ? { version: { name: process.env.VERSIONLAB_WEB_BUILD_VERSION } }
      : {}),
    adapter: adapter({ fallback: 'index.html' }),
    paths: {
      relative: true,
    },
  },
};

export default config;
