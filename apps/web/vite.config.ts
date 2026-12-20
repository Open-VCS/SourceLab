import { sveltekit } from '@sveltejs/kit/vite';
import kitOptions, { sourceAliases } from './sveltekit-options.ts';
import { defineConfig } from 'vite';
import { glbFrame } from './vite-glb-frame.ts';

const backendPort = process.env.SOURCELAB_API_PORT || '8080';

export default defineConfig({
  resolve: { alias: sourceAliases },
  plugins: [sveltekit(kitOptions), glbFrame()],
  server: {
    proxy: {
      '/api': {
        target: `http://localhost:${backendPort}`,
      },
      '/health': {
        target: `http://localhost:${backendPort}`,
      },
      '/ready': {
        target: `http://localhost:${backendPort}`,
      },
    },
  },
});
