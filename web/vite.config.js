import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import path from 'node:path';

// In dev, Vite serves the SPA and proxies API/auth/WebSocket calls to the Go server.
const backend = process.env.WAM_BACKEND || 'http://localhost:8081';

export default defineConfig({
  plugins: [tailwindcss(), svelte()],
  resolve: {
    alias: { $lib: path.resolve('./src/lib') },
  },
  build: { outDir: 'dist', emptyOutDir: true, target: 'es2022' },
  server: {
    proxy: {
      '/api': backend,
      '/auth': backend,
      // The org's name and icon come from the server's config.
      '/manifest.webmanifest': backend,
      '/icons': backend,
      '/ws': { target: backend.replace(/^http/, 'ws'), ws: true },
    },
  },
});
