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
