import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { AppliedConditions } from './AppliedConditions';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('различает два вхождения одного часа при переводе часов', () => {
  const draft = {
    preset: 'custom',
    from: '2026-10-25T02:30',
    to: '2026-10-25T02:30',
    fromOffset: '+02:00',
    toOffset: '+01:00',
  };
  const period = { from: '2026-10-25T02:30:00+02:00', to: '2026-10-25T02:30:00+01:00' };
  const applied = { json: JSON.stringify({ period, params: {} }), input: { draft, values: {} } };
  const html = renderToStaticMarkup(<AppliedConditions applied={applied} fields={[]} />);
  expect(html).toContain(period.from);
  expect(html).toContain(period.to);
});

it('в предупреждении о сбросе перечисляет период и значения без округления', () => {
  const values = { city: 'Казань', code: '9007199254740993', paid: 'false', count: '0' };
  const draft = { preset: 'yesterday', from: '', to: '', fromOffset: '', toOffset: '' };
  const applied = { json: '{"period":{"preset":"yesterday"}}', input: { values, draft } };
  const fields = Object.keys(values).map((name) => ({
    name,
    type: 'string' as const,
    required: false,
    has_options: false,
  }));
  const html = renderToStaticMarkup(<AppliedConditions applied={applied} fields={fields} />);
  expect(html).toContain('Вчера');
  for (const [name, value] of Object.entries(values)) expect(html).toContain(name + ' = ' + value);
});
