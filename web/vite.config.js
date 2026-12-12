import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [tailwindcss(), svelte()],
  build: { outDir: 'build', emptyOutDir: true, assetsDir: '_app/immutable', chunkSizeWarningLimit: 900 },
  server: { proxy: { '/api': 'http://127.0.0.1:18090' } },
});
