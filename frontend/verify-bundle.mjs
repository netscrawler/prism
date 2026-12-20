import { readFileSync, statSync } from 'node:fs';
import { resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(
  process.argv[2] ?? fileURLToPath(new URL('../internal/web/dist/site', import.meta.url)),
);
const manifest = JSON.parse(readFileSync(resolve(root, '.vite/manifest.json'), 'utf8'));
if (!manifest['index.html']?.isEntry) {
  throw new Error('В манифесте нет входной страницы');
}

function requireFile(name) {
  if (
    name !== 'index.html' &&
    !/^assets\/[A-Za-z0-9_-]+-[A-Za-z0-9_-]+\.[A-Za-z0-9]+$/.test(name)
  ) {
    throw new Error(`Путь не поддерживается internal/web/assets.go: ${name}`);
  }
  const file = resolve(root, name);
  if (!file.startsWith(root + sep) || !statSync(file).isFile()) {
    throw new Error(`Отсутствует файл сборки: ${name}`);
  }
}

requireFile('index.html');
for (const chunk of Object.values(manifest)) {
  requireFile(chunk.file);
  for (const file of [...(chunk.css ?? []), ...(chunk.assets ?? [])]) requireFile(file);
  for (const key of [...(chunk.imports ?? []), ...(chunk.dynamicImports ?? [])]) {
    if (!Object.hasOwn(manifest, key)) throw new Error(`Отсутствует модуль сборки: ${key}`);
  }
}
