import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [
    {
      name: 'page-assets',
      apply: 'build',
      enforce: 'post',
      configurePreviewServer(server) {
        server.middlewares.use((request, _, next) => {
          request.url = request.url?.replace(/^\/assets\/retry-\d+\//, '/assets/');
          next();
        });
      },
      transformIndexHtml(_, { bundle, chunk }) {
        if (!bundle || !chunk) return;
        const assets = (entry: string) => {
          const files = new Set([entry]);
          for (const file of files) {
            const part = bundle[file];
            if (part?.type !== 'chunk') continue;
            for (const dependency of part.imports) files.add(dependency);
            for (const css of part.viteMetadata?.importedCss ?? []) files.add(css);
          }
          return files;
        };
        const shell = assets(chunk.fileName);
        // При повторе относительные импорты идут из нового каталога, React и оболочка остаются общими.
        for (const part of Object.values(bundle)) {
          if (part.type !== 'chunk' || shell.has(part.fileName)) continue;
          for (const dependency of part.imports) {
            if (shell.has(dependency)) {
              const relative = dependency.replace('assets/', './');
              part.code = part.code.replaceAll('"' + relative + '"', '"/' + dependency + '"');
            }
          }
        }
        return Object.values(bundle).flatMap((page) => {
          if (page.type !== 'chunk' || !page.isDynamicEntry) return [];
          const pattern = /\/src\/pages\/([^/]+)\/index\.ts$/;
          const name = page.moduleIds.find((id) => pattern.test(id))?.match(pattern)?.[1];
          if (!name) return [];
          const files = [...assets(page.fileName)].filter(
            (file) => file === page.fileName || file.endsWith('.css'),
          );
          const content = files.map((file) => '/' + file).join(' ');
          return [{ tag: 'meta', attrs: { name: 'page-' + name, content } }];
        });
      },
    },
  ],
  build: {
    commonjsOptions: { include: [/node_modules/, /echarts\.min\.js$/] },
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
    fs: { allow: ['.', '../assets/js/echarts.min.js', '../assets/world.json'] },
    proxy: {
      '/api': process.env.PRISM_DEV_URL ?? 'http://127.0.0.1:8080',
    },
  },
});
