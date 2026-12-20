import { defineConfig } from 'vite';

export default defineConfig({
  build: {
    outDir: '../internal/web/dist/site',
    emptyOutDir: true,
    manifest: true,
    rollupOptions: {
      output: {
        chunkFileNames: ({ name }) => `assets/${name.replaceAll('.', '-')}-[hash].js`,
      },
    },
  },
  server: {
    proxy: {
      '/api': process.env.PRISM_DEV_URL ?? 'http://127.0.0.1:8080',
    },
  },
});
