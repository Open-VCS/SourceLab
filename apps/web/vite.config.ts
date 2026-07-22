import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

const backendPort = process.env.SOURCELAB_API_PORT || '8080';

export default defineConfig({
  plugins: [sveltekit()],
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
