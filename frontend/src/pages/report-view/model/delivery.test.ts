import { expect, test } from 'vitest';
import { deliveryFormats } from './delivery';

test('пригодность Telegram определяется только выбранными выходами', () => {
  const outputs = [
    { node_id: 'page', title: 'Страница', formats: ['html' as const], dashboard: true },
    { node_id: 'file', title: 'Файл', formats: ['pdf' as const], dashboard: false },
  ];
  expect(deliveryFormats(outputs, []).telegram).toBe(false);
  expect(deliveryFormats(outputs, ['page']).telegram).toBe(false);
  expect(deliveryFormats(outputs, ['file']).telegram).toBe(true);
  expect(deliveryFormats(outputs, ['page', 'file'])).toEqual({
    formats: new Set(['html', 'pdf']),
    telegram: true,
  });
});
