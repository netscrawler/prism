import { MemoryRouter } from 'react-router';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { httpReferences, matchesHost, targetHost } from '../api/httpReferences';
import { Connection, connectionLabels } from './Connection';
import type { EditorComponent, EditorDictionaries } from '../../../shared/api';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('показывает умолчание и оставляет неподходящее имя видимым до исправления', () => {
  const component = { connection: { kinds: ['metabase'], default: 'default' } } as EditorComponent;
  const dictionaries = {
    connections: [
      { name: 'default', kind: 'metabase' },
      { name: 'other', kind: 'jira' },
    ],
  } as EditorDictionaries;
  const render = (connection?: string) =>
    renderToStaticMarkup(
      <MemoryRouter>
        <Connection
          component={component}
          dictionaries={dictionaries}
          properties={{}}
          connection={connection}
          readOnly={false}
          onChange={() => {}}
        />
      </MemoryRouter>,
    );
  expect(render()).not.toContain('href="/connections"');
  expect(render()).toContain('По умолчанию · default');
  expect(render()).not.toContain('other');
  expect(render('other')).toContain('неподходящий вид');
  expect(render('other')).toContain('other · недоступно');
});

it.each([
  ['σ.test', 'https://ς.test', false],
  ['bücher.test', 'https://xn--bcher-kva.test:8443', true],
  ['XN--BCHER-KVA.TEST:8443', 'https://bücher.test:8443', true],
  ['bücher.test:443', 'https://xn--bcher-kva.test:0443', false],
  ['bücher.test:443', 'https://xn--bcher-kva.test', false],
  ['bücher.test:443', 'https://xn--bcher-kva.test:443/items', true],
  ['2001:DB8::1', 'https://[2001:db8::1]:443', true],
  ['[2001:DB8::1]:443', 'https://[2001:db8::1]:443', true],
  ['[::1]', 'https://[::1]:443', false],
  ['a.test', 'https://b.test', false],
  ['a.test', 'https://guest@a.test', false],
  ['a.test', 'file://a.test', false],
])('сопоставляет секрет %s с %s', (host, url, result) => {
  expect(matchesHost(host, targetHost(url))).toBe(result);
});

it('читает страницы метаданных без запросов к источнику и настройкам подключений', async () => {
  const urls: string[] = [];
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = new URL((input as Request).url);
    urls.push(url.pathname + url.search);
    return Response.json({
      total: 2,
      items: [{ name: 's' + url.searchParams.get('offset'), host: 'demo.test', usages: [] }],
    });
  });
  try {
    const metadata = await httpReferences(new AbortController().signal);
    expect(metadata).toEqual([
      { name: 's0', host: 'demo.test' },
      { name: 's1', host: 'demo.test' },
    ]);
    expect(urls).toEqual([
      '/api/v1/secrets?limit=200&offset=0',
      '/api/v1/secrets?limit=200&offset=1',
    ]);
    fetch.mockResolvedValue(Response.json({ error: 'internal_error' }, { status: 500 }));
    await expect(httpReferences(new AbortController().signal)).rejects.toThrow();
  } finally {
    fetch.mockRestore();
  }
});

it('уточняет только неразличимые локальные подписи, включая совпавшие начала ID', () => {
  const items = [
    '11111111-2222-4222-8222-222222222222',
    '11111111-3333-4333-8333-333333333333',
  ].map((id) => ({
    id,
    scope: 'report' as const,
    name: '@report:' + id,
    display_name: 'db',
    kind: 'postgres',
  }));
  const labels = connectionLabels(items);
  expect([...labels.values()]).toEqual([
    'db · postgres · Только этот отчёт · 11111111-2',
    'db · postgres · Только этот отчёт · 11111111-3',
  ]);
});
