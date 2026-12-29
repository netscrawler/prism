import { defineConfig } from 'vite';

export default defineConfig({
  define: { 'process.env.NODE_ENV': JSON.stringify('production') },
  build: {
    commonjsOptions: { include: [/node_modules/, /echarts\.min\.js$/] },
    outDir: '../internal/export/snapshot/dist/build',
    emptyOutDir: true,
    lib: {
      entry: 'src/snapshot.tsx',
      name: 'Snapshot',
      formats: ['iife'],
      fileName: () => 'snapshot.js',
      cssFileName: 'snapshot',
    },
  },
});
