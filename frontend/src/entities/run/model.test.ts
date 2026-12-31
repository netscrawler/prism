import { expect, test } from 'vitest';
import { nodeOutcome, runDuration, runInstant } from './model';

test('Длительность запуска отличает ноль от отсутствующих и неверных границ', () => {
  const start = '2026-12-31T21:05:51.150Z';
  const end = '2027-01-01T00:05:51.425+03:00';
  expect(runDuration(start, end)).toBe('275 мс');
  const later = '2026-12-31T21:05:51.150999Z';
  expect(runDuration(later, start)).toBeNull();
  expect(runDuration(start, later)).toBe('0 мс');
  expect(runDuration(start, start)).toBe('0 мс');
  expect(runDuration(null, end)).toBeNull();
  expect(runDuration(start, null)).toBeNull();
  expect(runDuration(end, start)).toBeNull();
  expect(runDuration(start, 'invalid')).toBeNull();
  expect(runInstant('invalid')).toBe('—');
});

test('Причина отказа и действие не зависят от сырого сообщения', () => {
  const failed = {
    node_id: 'summary',
    component: 'xf.sql',
    state: 'failed',
    duration_ms: 2,
    message: 'private-marker',
  } as const;
  expect(nodeOutcome({ ...failed, component: 'xf.num.bucketize', code: 'string_failed' })).toBe(
    'Не удалось разбить значения на интервалы. Проверьте числовое поле и границы.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.num.sqrt', code: 'string_failed' })).toBe(
    'Не удалось вычислить квадратный корень. Выберите числовое поле.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.num.abs', code: 'string_failed' })).toBe(
    'Не удалось вычислить модуль числа. Выберите числовое поле.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.num.log', code: 'string_failed' })).toBe(
    'Не удалось вычислить логарифм. Проверьте числовое поле и основание.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.num.power', code: 'string_failed' })).toBe(
    'Не удалось возвести в степень. Проверьте числовое поле и показатель степени.',
  );
  const mod = { ...failed, component: 'xf.num.mod' };
  expect(nodeOutcome({ ...mod, code: 'string_failed' })).toContain('числовое поле');
  expect(nodeOutcome({ ...mod, code: 'precision_loss' })).toContain('38 цифр');
  expect(nodeOutcome({ ...mod, code: 'zero_divisor' })).toContain('стал нулём');
  expect(nodeOutcome({ ...failed, component: 'xf.num.round', code: 'string_failed' })).toBe(
    'Не удалось округлить значения. Выберите числовое поле.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.epoch', code: 'string_failed' })).toBe(
    'Не удалось преобразовать время Unix. Проверьте направление, тип поля и диапазон значений.',
  );
  const now = { ...failed, component: 'xf.dt.now' };
  expect(nodeOutcome({ ...now, code: 'expression_failed' })).toBe(
    'Не удалось добавить время расчёта. Проверьте входную таблицу и имя нового поля.',
  );
  expect(nodeOutcome({ ...now, code: 'duplicate_field' })).toContain('Имена полей совпадают.');
  expect(nodeOutcome({ ...now, code: 'table_not_found' })).toContain('Таблица не найдена.');
  const hash = { ...failed, component: 'xf.hash' };
  expect(nodeOutcome({ ...failed, component: 'xf.dt.bin', code: 'string_failed' })).toBe(
    'Не удалось определить начало интервала. Проверьте тип поля и размер интервала.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.tz', code: 'string_failed' })).toBe(
    'Не удалось перевести время. Проверьте часовой пояс, тип поля и диапазон дат.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.trunc', code: 'string_failed' })).toBe(
    'Не удалось определить начало периода. Проверьте тип поля и диапазон дат.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.add', code: 'string_failed' })).toBe(
    'Не удалось сдвинуть дату. Проверьте тип поля и величину сдвига.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.diff', code: 'string_failed' })).toBe(
    'Проверьте оба поля. В каждом нужна дата, дата со временем или момент времени.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.extract', code: 'string_failed' })).toBe(
    'Проверьте тип поля. Нужна дата, дата со временем или момент времени.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.format', code: 'string_failed' })).toBe(
    'Выберите поле с датой или временем. Форматы со смещением доступны только для моментов.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.dt.parse', code: 'string_failed' })).toBe(
    'Не удалось разобрать дату и время. Проверьте поле и формат.',
  );
  expect(nodeOutcome({ ...failed, component: 'xf.text.tocolumns', code: 'string_failed' })).toBe(
    'Не удалось разбить текст на поля. Проверьте поле и разделитель.',
  );
  const stripHTML = { ...failed, component: 'xf.text.strip_html' };
  expect(nodeOutcome({ ...stripHTML, code: 'string_failed' })).toBe(
    'Не удалось удалить HTML-теги. Проверьте исходное поле.',
  );
  const slug = { ...failed, component: 'xf.text.slug' };
  expect(nodeOutcome({ ...slug, code: 'string_failed' })).toBe(
    'Не удалось преобразовать значение в slug. Проверьте исходное поле.',
  );
  const repeat = { ...failed, component: 'xf.text.repeat' };
  expect(nodeOutcome({ ...repeat, code: 'string_failed' })).toBe(
    'Не удалось повторить строку. Проверьте поле и число повторов. Предел результата — 1 МиБ на ячейку.',
  );
  const reverse = { ...failed, component: 'xf.text.reverse' };
  expect(nodeOutcome({ ...reverse, code: 'string_failed' })).toBe(
    'Не удалось развернуть строку. Проверьте исходное поле.',
  );
  const padding = { ...failed, component: 'xf.text.padding' };
  expect(nodeOutcome({ ...padding, code: 'string_failed' })).toBe(
    'Не удалось дополнить строку. Проверьте поле, длину и заполнитель.',
  );
  const base64 = { ...failed, component: 'xf.text.base64' };
  expect(nodeOutcome({ ...base64, code: 'invalid_base64' })).toBe(
    'Неверный Base64. Проверьте алфавит, знаки «=» в конце и отсутствие пробелов и переносов.',
  );
  expect(nodeOutcome({ ...base64, code: 'invalid_utf8' })).toBe(
    'После декодирования получен неверный UTF-8. Выберите поле с закодированным текстом UTF-8.',
  );
  expect(nodeOutcome({ ...base64, code: 'string_failed' })).toBe(
    'Не удалось преобразовать Base64. Проверьте, что поле текстовое и режим выбран верно.',
  );
  const similarity = { ...failed, component: 'xf.text.similarity' };
  expect(nodeOutcome({ ...similarity, code: 'string_failed' })).toBe(
    'Не удалось сравнить строки. Проверьте, что оба поля текстовые и каждое значение содержит не более 1024 символов.',
  );
  const url = { ...failed, component: 'xf.url.parse' };
  expect(nodeOutcome({ ...url, code: 'string_failed' })).toBe(
    'Не удалось разобрать URL. Проверьте поле и выбранную часть URL.',
  );
  const match = { ...failed, component: 'xf.text.match' };
  const replace = { ...failed, component: 'xf.text.replace' };
  expect(nodeOutcome({ ...replace, code: 'string_failed' })).toContain('1 МиБ');
  const regex = { ...failed, component: 'xf.regex.match' };
  expect(nodeOutcome({ ...regex, code: 'string_failed' })).toBe(
    'Не удалось выполнить поиск. Проверьте поле и регулярное выражение.',
  );
  const extract = { ...failed, component: 'xf.regex.extract' };
  expect(nodeOutcome({ ...extract, code: 'string_failed' })).toBe(
    'Не удалось извлечь текст. Проверьте поле, регулярное выражение и группы.',
  );
  const regexReplace = { ...failed, component: 'xf.regex' };
  expect(nodeOutcome({ ...regexReplace, code: 'string_failed' })).toBe(
    'Не удалось заменить текст. Проверьте поле, регулярное выражение и подстановки. Предел результата — 1 МиБ на ячейку.',
  );
  for (const node of [
    base64,
    padding,
    repeat,
    slug,
    stripHTML,
    similarity,
    url,
    hash,
    match,
    replace,
    regex,
    extract,
    regexReplace,
  ]) {
    expect(nodeOutcome({ ...node, code: 'duplicate_field' })).toBe(
      'Имена полей совпадают. Проверьте входные поля и задайте уникальное имя результата.',
    );
    expect(nodeOutcome({ ...node, code: 'field_not_found' })).toBe(
      'Поле не найдено. Выберите поле входной таблицы.',
    );
    expect(nodeOutcome({ ...node, code: 'table_not_found' })).toBe(
      'Таблица не найдена. Проверьте выход предыдущего узла.',
    );
  }
  expect(nodeOutcome({ ...match, code: 'string_failed' })).toBe(
    'Не удалось выполнить поиск. Проверьте поле и текст поиска.',
  );
  expect(nodeOutcome({ ...hash, code: 'string_failed' })).toBe(
    'Не удалось вычислить хеш. Проверьте поле и алгоритм.',
  );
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
