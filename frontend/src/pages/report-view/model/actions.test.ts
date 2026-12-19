import { expect, test, vi } from 'vitest';
import { clickFields, safeUrl } from './actions';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://prism.test/')));

test('клик содержит только идентификатор блока и индекс строки в пределах OpenAPI', () => {
  const valid = { type: 'on_click', block_id: 'sales', row_index: 0 };
  for (const row_index of [0, 2147483647])
    expect(clickFields({ ...valid, row_index })).toEqual({ block_id: 'sales', row_index });
  for (const data of [
    null,
    {},
    [],
    { ...valid, type: 'click' },
    { ...valid, action: 'url' },
    ...[undefined, '', '  ', 1].map((block_id) => ({ ...valid, block_id })),
    ...[undefined, '1', NaN, -1, 0.1, 2147483648].map((row_index) => ({ ...valid, row_index })),
  ])
    expect(clickFields(data)).toBeUndefined();
});

test('переход разрешён только по абсолютной ссылке HTTP(S)', () => {
  for (const url of ['http://example.org/', 'HTTPS://example.org/a'])
    expect(safeUrl(url)).toBe(new URL(url).href);
  for (const url of [
    '//example.org',
    '/path',
    'https:foo',
    'https://',
    'http:///a',
    'javascript:alert(1)',
    'data:text/html,test',
  ])
    expect(() => safeUrl(url)).toThrow('Небезопасная ссылка.');
});
