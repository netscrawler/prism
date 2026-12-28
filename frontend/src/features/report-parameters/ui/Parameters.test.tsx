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
  expect(html).toContain('Источник вариантов не проверен');
  expect(html).toContain('Варианты · y');
  expect(html).not.toContain('Период');
  expect(html).toMatch(/type="submit" disabled/);
});
it('@D10 не выдаёт ручной ввод за проверку источника черновика', () => {
  const html = renderToStaticMarkup(
    <Parameters zone="UTC" fields={fields} initial={{ values: { x: 'Север' } }} />,
  );
  expect(html).toContain('Источник вариантов не проверен');
  expect(html).not.toContain('Варианты · x');
  expect(html).toContain('Север');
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
it('показывает сводку и ошибки только у неизменённых полей, включая период и точное int64', () => {
  const render = (value: string, preset: string) =>
    renderToStaticMarkup(
      <Parameters
        zone="UTC"
        presets={['today', 'yesterday']}
        defaultPeriod={preset}
        fields={[
          { name: 'amount', type: 'integer', required: true, has_options: false },
          ...fields,
        ]}
        initial={{
          draft: { preset, from: '', to: '', fromOffset: '', toOffset: '' },
          values: { amount: value, x: 'изменён', y: 'тот же' },
        }}
        errorsFor='{"period":{"preset":"today"},"params":{"amount":9007199254740993,"x":"старый","y":"тот же"}}'
        errors={['/period', '/params/amount', '/params/x', '/params/y'].map((path) => ({
          path,
          code: 'invalid',
          message: 'Ошибка ' + path,
        }))}
      />,
    );
  const html = render('9007199254740993', 'today');
  expect(html).toContain('Ошибка /period');
  expect(html).toContain('Ошибка /params/amount');
  expect(html).toContain('Ошибка /params/y');
  expect(html).not.toContain('Ошибка /params/x');
  const controls = Array.from(html.matchAll(/aria-controls="([^"]+)"/g), (match) => match[1]);
  expect(controls).toHaveLength(3);
  for (const id of controls) expect(html).toContain('id="' + id + '"');
  const changed = render('9007199254740992', 'yesterday');
  expect(changed).not.toContain('Ошибка /period');
  expect(changed).not.toContain('Ошибка /params/amount');
  expect(changed).toContain('Ошибка /params/y');
});
