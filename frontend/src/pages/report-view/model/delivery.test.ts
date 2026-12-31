import { expect, test } from 'vitest';
import { deliveryFormats, deliveryKey } from './delivery';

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

test('в пересчёте поля управляют стрелками, Escape закрывает один уровень', () => {
  expect(deliveryKey('Escape', true, true)).toBe('collapse');
  expect(deliveryKey('Escape', true, false)).toBe('close');
  for (const key of ['Tab', 'ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight']) {
    expect(deliveryKey(key, true, true)).toBeUndefined();
    expect(deliveryKey(key, true, false)).toBe('switch');
  }
  expect(deliveryKey('Enter', true, false)).toBeUndefined();
});

test('в личной отправке Escape сразу закрывает панель', () => {
  expect(deliveryKey('Escape', false, true)).toBe('close');
  expect(deliveryKey('Tab', false, false)).toBeUndefined();
});
