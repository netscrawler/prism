import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import type { Schema } from '../model/schema';
import { SchemaFields } from './SchemaFields';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

function render(fields: Record<string, Schema>, value: Record<string, unknown>) {
  return renderToStaticMarkup(
    <SchemaFields
      fields={fields}
      required={['query', 'formats']}
      value={value}
      onChange={vi.fn()}
    />,
  );
}

it('сохраняет различие между пустой строкой в enum и отсутствием, показывает границы и дубли форматов', () => {
  const format = { enum: ['', 'json'] };
  const fields = {
    format,
    query: { type: 'string', minLength: 1 },
    delimiter: { type: 'string', maxLength: 1 },
    formats: { type: 'array', minItems: 1, uniqueItems: true, items: { enum: ['csv', 'pdf'] } },
  };
  const empty = render(fields, { format: '', delimiter: '🪐', formats: ['csv', 'csv'] });
  expect(empty).toContain('value="" selected=""');
  expect(empty).toMatch(/aria-label="Запрос"[^>]+required/);
  expect(empty).not.toContain('Максимум');
  expect(empty).toContain('Повтор формата');
  const absent = render(fields, { delimiter: 'a🪐' });
  expect(absent).not.toContain('value="" selected=""');
  expect(absent).toContain('Максимум');
  expect(absent).toContain('Выберите хотя бы один формат');
});

it('различает столбцы и таблицы внутри массива и показывает только объявленные типы', () => {
  const name = { type: 'string', minLength: 1 };
  const columns = {
    type: 'array',
    items: {
      type: 'object',
      properties: { name, type: { enum: ['date', 'duration'] } },
      required: ['name', 'type'],
    },
  };
  const outputs = {
    type: 'array',
    items: { type: 'object', properties: { name, columns }, required: ['name'] },
  };
  const html = render(
    { outputs },
    { outputs: [{ name: 'a', columns: [{ name: 'started', type: 'date' }] }, { name: 'b' }] },
  );
  for (const label of [
    'Имя таблицы',
    'Имя столбца',
    'Тип',
    'Поднять таблицу 2',
    'Удалить столбец 1',
  ])
    expect(html).toContain('aria-label="' + label + '"');
  expect(html).toContain('value="date" selected=""');
  expect(html).toContain('value="duration"');
  expect(html).not.toContain('value="string"');
});

it('свободные имена, совпадающие с ключами прототипа, остаются данными', () => {
  const html = render(
    { params: { type: 'object', additionalProperties: { type: 'string' } } },
    { params: { ['__proto__']: '<script>', constructor: 'abc' } },
  );
  expect(html).toContain('Значение __proto__');
  expect(html).toContain('Значение constructor');
  expect(html).toContain('&lt;script&gt;');
});
