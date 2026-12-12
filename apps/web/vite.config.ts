import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';
import { glbFrame } from './vite-glb-frame';

const backendPort = process.env.VERSIONLAB_API_PORT || '8080';

export default defineConfig({
  plugins: [sveltekit(), glbFrame()],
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
