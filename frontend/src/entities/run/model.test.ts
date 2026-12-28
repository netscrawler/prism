import { expect, test } from 'vitest';
import { nodeOutcome } from './model';

test('Причина отказа и действие не зависят от сырого сообщения', () => {
  const failed = {
    node_id: 'summary',
    component: 'xf.sql',
    state: 'failed',
    duration_ms: 2,
    message: 'private-marker',
  } as const;
  expect(nodeOutcome({ ...failed, component: 'xf.format', code: 'string_failed' })).toBe(
    'Не удалось получить текст. Проверьте шаблон и тип поля.',
  );
  expect(nodeOutcome({ ...failed, code: 'sql_failed' })).toBe(
    'Ошибка преобразования SQL. Проверьте запрос и поля входной таблицы.',
  );
  expect(
    nodeOutcome({ ...failed, component: 'snk.report', code: 'timeout', failed_format: 'pdf' }),
  ).toBe('Истекло время формирования PDF. Повторите запуск.');
});

test('@D11.11 · размеры входов доступны только в проверенном сообщении', () => {
  const message = 'Число пар (101 × 1000) превышает 100 000 строк. Сократите входные таблицы.';
  const node = {
    node_id: 'pairs',
    component: 'xf.join.cross',
    state: 'failed',
    duration_ms: 2,
    code: 'cross_join_limit',
    message,
  } as const;
  expect(nodeOutcome(node)).toBe(message);
  expect(nodeOutcome({ ...node, message: message + 'private-marker' })).toBe(
    'Лимит в 100 000 пар превышен. Сократите входные таблицы.',
  );
});
