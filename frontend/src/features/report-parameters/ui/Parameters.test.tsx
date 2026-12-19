import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { Parameters } from './Parameters';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
const fields = ['x', 'y'].map((name) => ({
  name,
  type: 'string' as const,
  required: true,
  has_options: true,
}));
it('показывает ошибки вместе, скрывает варианты изменённого объявления и блокирует применение', () => {
  const html = renderToStaticMarkup(
    <Parameters
      zone="UTC"
      reportId="1"
      changed={new Set(['x'])}
      fields={fields}
      errors={fields.map(({ name }) => ({
        path: '/params/' + name,
        message: 'Ошибка ' + name,
        code: 'invalid',
      }))}
      onApply={() => {}}
    />,
  );
  expect(html).toContain('Ошибка x');
  expect(html).toContain('Ошибка y');
  expect(html).not.toContain('Варианты · x');
  expect(html).toContain('Варианты · y');
  expect(html).not.toContain('Период');
  expect(html).toMatch(/type="submit" disabled/);
});
it('показывает фактические границы и разрешает применение умолчаний', () => {
  const html = renderToStaticMarkup(
    <Parameters
      zone="UTC"
      presets={['today']}
      actual={{ from: '2026-03-01T00:00:00Z', to: '2026-03-02T00:00:00Z' }}
      fields={[]}
      onApply={() => {}}
    />,
  );
  expect(html).toContain('[2026-03-01T00:00:00Z, 2026-03-02T00:00:00Z)');
  expect(html).toContain('type="submit">Применить');
});
