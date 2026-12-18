import { deepStrictEqual } from 'node:assert';
import { mkdtempSync, readdirSync, readFileSync, rmSync, statSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createClient } from '@hey-api/openapi-ts';

const generated = 'src/shared/api/generated';
const output = mkdtempSync(join(tmpdir(), 'prism-api-'));
const hint = 'Клиент устарел. Выполните npm --prefix frontend run generate';

try {
  await createClient({ output });
  const files = readdirSync(output, { recursive: true }).sort();
  deepStrictEqual(readdirSync(generated, { recursive: true }).sort(), files, hint);
  for (const name of files) {
    const expected = join(output, name);
    if (statSync(expected).isDirectory()) continue;
    if (!readFileSync(expected).equals(readFileSync(join(generated, name)))) {
      throw new Error(`${name}: ${hint}`);
    }
  }
} finally {
  rmSync(output, { recursive: true, force: true });
}
