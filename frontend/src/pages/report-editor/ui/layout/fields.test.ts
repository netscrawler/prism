import { expect, it } from 'vitest';
import { validFields } from './fields';

it('защищает неизвестные свойства и повреждённые шкалы в JSON', () => {
  const defs = {
    block: {
      oneOf: [
        {
          then: {
            type: 'object',
            properties: {
              type: { const: 'table' },
              columns: { type: 'array', items: { $ref: '#/$defs/column' } },
              conditional: {
                type: 'array',
                items: {
                  type: 'object',
                  properties: {
                    scale: {
                      type: 'object',
                      properties: { stops: { type: 'array', items: { type: 'string' } } },
                    },
                  },
                },
              },
            },
          },
        },
      ],
    },
    column: {
      type: 'object',
      properties: {
        scale: { type: 'number' },
        bar: { type: 'object', properties: { color: { type: 'string' } } },
      },
    },
  };
  const valid = (value: object) => validFields({ type: 'table', ...value }, defs);
  expect(
    valid({ columns: [{ scale: 1 }], conditional: [{ scale: { stops: ['red', 'green'] } }] }),
  ).toBe(true);
  for (const value of [
    { conditional: [{ scale: 1 }] },
    { conditional: [{ scale: {} }] },
    { columns: [null] },
    { columns: [{ bar: { color: 'red', future: 'keep' } }] },
  ])
    expect(valid(value)).toBe(false);
});
