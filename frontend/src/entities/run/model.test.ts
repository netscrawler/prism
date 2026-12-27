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
  expect(nodeOutcome({ ...failed, code: 'sql_failed' })).toBe(
    'Ошибка преобразования SQL. Проверьте запрос и поля входной таблицы.',
  );
  expect(
    nodeOutcome({ ...failed, component: 'snk.report', code: 'timeout', failed_format: 'pdf' }),
  ).toBe('Истекло время формирования PDF. Повторите запуск.');
});
