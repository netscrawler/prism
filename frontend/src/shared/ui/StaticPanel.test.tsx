import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import type { DashboardStatic } from '../api';
import { StaticPanel } from './StaticPanel';

function render(view: DashboardStatic) {
  return renderToStaticMarkup(<StaticPanel view={view} />);
}

it('сохраняет переносы текста, форматирует только Markdown и не создаёт активную разметку', () => {
  const content =
    '# Сводка\n**Важно** и *срочно*\n<img src="https://example.org" onerror="alert(1)"> [x](javascript:alert(1))';
  const text = render({ kind: 'text', content });
  expect(text).toContain('# Сводка\n**Важно** и *срочно*\n&lt;img');
  const markdown = render({ kind: 'markdown', content });
  expect(markdown).toContain('<h4>Сводка</h4>');
  expect(markdown).toContain('<strong>Важно</strong> и <em>срочно</em>');
  expect(markdown).toContain('&lt;img');
  expect(markdown).not.toMatch(/<(img|a|script)\b/);
});

it('показывает разделитель, встроенную иллюстрацию и подписанную ссылку', () => {
  expect(render({ kind: 'divider' })).toContain('<hr');
  const content =
    'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
  const image = render({ kind: 'image', content, label: 'Схема' });
  expect(image).toContain('src="' + content + '"');
  expect(image).toContain('alt="Схема"');
  const link = render({ kind: 'link', content: 'https://example.org/help', label: 'Справка' });
  expect(link).toContain('href="https://example.org/help"');
  expect(link).toContain('>Справка</a>');
});

it('не запрашивает внешние картинки и не активирует небезопасные ссылки', () => {
  for (const content of ['https://example.org', 'data:image/svg+xml,<svg/>'])
    expect(render({ kind: 'image', content, label: 'Схема' })).not.toContain('src=');
  for (const content of [
    'javascript:alert(1)',
    'data:text/html,test',
    '//example.org',
    'https://a:b@example.org',
  ])
    expect(render({ kind: 'link', content, label: 'Справка' })).not.toContain('href=');
});

it('длинный Markdown показывает целиком без создания элементов для каждой строки', () => {
  const content = '**a**\n'.repeat(5461) + 'ab';
  expect(render({ kind: 'markdown', content })).toContain('<strong>a</strong>');
  expect(render({ kind: 'markdown', content: content + '!' })).toContain(content + '!');
});
