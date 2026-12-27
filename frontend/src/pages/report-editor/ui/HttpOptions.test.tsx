import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { HttpOptions } from './HttpOptions';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it.each([
  ['1.001ms', '0.001001'],
  ['+30s', '30'],
  ['.5s', '.5'],
  ['3000h', '10800000'],
  ['1h30m1ns', '5400.000000001'],
])('показывает %s в секундах', (timeout, expected) => {
  const html = renderToStaticMarkup(
    <HttpOptions
      schema={{ properties: { timeout: { type: 'string' } } }}
      value={{ timeout }}
      onChange={vi.fn()}
    />,
  );
  expect(html).toContain('value="' + expected + '"');
  expect(html).not.toContain('aria-invalid="true"');
});
it.each([
  ['json', 'root'],
  ['xml', 'root'],
  ['yaml', 'root'],
  ['csv', 'delimiter'],
  ['xlsx', 'sheet'],
  ['ndjson', ''],
  ['text', ''],
])('выводит только настройки формата %s', (format, key) => {
  const properties = Object.fromEntries(
    ['sheet', 'delimiter', 'root', 'auth_header', 'timeout'].map((name) => [
      name,
      { type: 'string' },
    ]),
  );
  const html = renderToStaticMarkup(
    <HttpOptions
      schema={{ type: 'object', properties }}
      value={{ format, auth: 'bearer', timeout: '1m30s', auth_header: 'X-Hidden' }}
      onChange={vi.fn()}
    />,
  );
  for (const name of ['sheet', 'delimiter', 'root'])
    expect(html.includes('/properties/options/' + name)).toBe(name === key);
  expect(html).not.toContain('X-Hidden');
  expect(html).toContain('value="90"');
});
