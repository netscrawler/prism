import { expect, it } from 'vitest';
import { serializeLayout } from './serialize';
it('перенос панели сохраняет точные числа общего и локального графов и переменных', () => {
  const raw =
    '{"name":"old","definition":{"schema_version":2,"nodes":[{"a":9007199254740993}],"panels":[{"id":"a","nodes":[{"x":0.1234567890123456789}]},{"id":"b"}],"variables":[{"value":9007199254740995}]}}';
  const doc = JSON.parse(raw);
  doc.definition.panels.reverse();
  doc.name = 'new';
  const saved = serializeLayout(doc, raw);
  expect(saved).toContain('9007199254740993');
  expect(saved).toContain('0.1234567890123456789');
  expect(saved).toContain('9007199254740995');
  expect(JSON.parse(saved)).toEqual(doc);
});
