import type {
  RunJournalNode,
  RunKind,
  RunState,
  RunJournalCommon,
  RunJournalEntry,
} from '../../shared/api';

export const states: Record<RunState, string> = {
  queued: 'В очереди',
  running: 'Выполняется',
  succeeded: 'Успешно',
  skipped: 'Пропущен',
  partial: 'Частично',
  failed: 'Ошибка',
  interrupted: 'Прерван',
  cancelled: 'Отменён',
};
const common = {
  dataset: 'Набор данных',
  cron: 'По расписанию',
  manual: 'Ручной запуск',
  test: 'Тест',
  telegram: 'Telegram',
  public: 'Публичная ссылка',
  cleanup: 'Очистка',
  preview: 'Предпросмотр',
  view: 'Просмотр',
};
export const kinds: Record<RunKind, string> = { ...common, web: 'Кабинет' };
export const modes: Record<RunJournalCommon['mode'], string> = {
  ...common,
  file: 'Файл',
  email: 'Почта',
};

const options: Intl.DateTimeFormatOptions = {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  timeZoneName: 'shortOffset',
};
const local = new Intl.DateTimeFormat('ru-RU', options);
const createdTime = new Intl.DateTimeFormat('ru-RU', { ...options, second: '2-digit' });

export function runContext(run: RunJournalEntry) {
  const full = 'type' in run ? run : undefined;
  const draft = full?.type === 'test' && full.document_source === 'draft';
  const type = draft ? 'Тест черновика' : full && kinds[full.type];
  const mode = full?.type !== run.mode ? modes[run.mode] : undefined;
  const target = full?.type === 'preview' ? full.preview_node : undefined;
  return {
    title: run.mode === 'dataset' ? run.dataset_name : run.report_title,
    created: createdTime.format(new Date(run.created_at)),
    description: [type, mode, target].filter(Boolean).join(' · '),
    author: full?.actor_name,
  };
}

const precise = new Intl.DateTimeFormat('ru-RU', {
  ...options,
  second: '2-digit',
  fractionalSecondDigits: 3,
});
export function runInstant(value: string) {
  const instant = Date.parse(value);
  return Number.isFinite(instant) ? precise.format(instant) : '—';
}

// Date.parse отбрасывает доли миллисекунды, которые ещё могут изменить порядок отметок.
function fractionalSecond(value: string) {
  return Number(value.match(/\.\d+/)?.[0] ?? 0);
}

export function runDuration(from: string | null, to: string | null) {
  if (!from || !to) return null;
  const ms = Date.parse(to) - Date.parse(from);
  if (ms === 0 && fractionalSecond(from) > fractionalSecond(to)) return null;
  return ms >= 0 ? ms.toLocaleString('ru-RU') + ' мс' : null;
}

export function runDate(value: string, timeZone?: string) {
  if (!Number.isFinite(Date.parse(value))) return '—';
  try {
    const date = timeZone ? new Intl.DateTimeFormat('ru-RU', { ...options, timeZone }) : local;
    return date.format(new Date(value));
  } catch {
    return value;
  }
}

const reasons: Record<string, string> = {
  dataset_failed: 'Не удалось выполнить набор данных',
  run_failed: 'Не удалось выполнить отчёт',
  busy: 'Отчёт уже выполняется',
  queue_full: 'Очередь заполнена',
  duplicate: 'Повторный запуск',
  evaluate: 'Условие отчёта не выполнено',
  no_artifacts: 'Нет готовых файлов',
  no_recipients: 'Нет получателей',
  nothing_to_deliver: 'Нет результатов для доставки',
  sql_failed: 'Ошибка преобразования SQL',
  postgres_syntax_error: 'Синтаксическая ошибка в запросе PostgreSQL',
  sample_unavailable: 'Выборка источника недоступна.',
  sample_memory_limit:
    'Недостаточно памяти для выборки. Уменьшите объём данных или повторите через пять минут.',
  source_failed: 'Не удалось получить данные источника',
  lua_failed: 'Ошибка преобразования Lua',
  lua_outputs_mismatch: 'Выходы Lua не совпали с ожидаемыми',
  assertion_failed: 'Проверка данных не пройдена',
  evaluation_failed: 'Не удалось проверить условие отчёта',
  dependency_changed: 'Зависимость отчёта изменилась до запуска',
  run_timeout: 'Истекло время выполнения',
  queue_timeout: 'Истекло время ожидания в очереди',
  timeout: 'Истекло время операции',
  process_restarted: 'Сервис перезапущен',
  process_interrupted: 'Выполнение прервано',
  account_disabled: 'Учётная запись отключена',
  telegram_unlinked: 'Telegram отвязан',
  report_archived: 'Отчёт в архиве',
  report_unavailable: 'Отчёт недоступен',
  cancelled: 'Операция отменена',
  authorization_failed: 'Не удалось проверить доступ',
  render_failed: 'Не удалось сформировать результат отчёта',
  delivery_failed: 'Не удалось доставить отчёт',
  delivery_unknown: 'Доставка не подтверждена',
  cleanup_failed: 'Не удалось удалить сообщение',
  result_too_large: 'Результат превышает допустимый размер',
  storage_full: 'Хранилище файлов заполнено',
  workspace_limit_exceeded: 'Превышен лимит рабочего пространства',
};

export function runReason(code: string) {
  return Object.hasOwn(reasons, code) ? reasons[code] : 'Причина не уточнена';
}

export function nodeOutcome(node: RunJournalNode) {
  if (node.component === 'qa.assert') {
    if (node.state === 'succeeded') return 'Условие выполнено.';
    if (node.state === 'warned') return 'Условие не выполнено. Выполнение продолжено.';
    if (node.state === 'failed' && node.code === 'assertion_failed')
      return 'Условие не выполнено. Выполнение остановлено.';
  }
  if (node.state === 'failed') {
    if (node.component === 'xf.text.base64') {
      if (node.code === 'invalid_base64')
        return 'Неверный Base64. Проверьте алфавит, знаки «=» в конце и отсутствие пробелов и переносов.';
      if (node.code === 'invalid_utf8')
        return 'После декодирования получен неверный UTF-8. Выберите поле с закодированным текстом UTF-8.';
    }
    if (node.component === 'xf.join.cross' && node.code === 'cross_join_limit') {
      const limit =
        /^Число пар \([1-9]\d{0,18} × [1-9]\d{0,18}\) превышает 100 000 строк\. Сократите входные таблицы\.$/;
      return node.message && limit.test(node.message)
        ? node.message
        : 'Лимит в 100 000 пар превышен. Сократите входные таблицы.';
    }
    if (node.component === 'xf.num.mod') {
      if (node.code === 'precision_loss')
        return 'Для деления нужно больше 38 цифр. Выберите «Округлить» или уменьшите точность исходных данных.';
      if (node.code === 'zero_divisor')
        return 'После округления делитель стал нулём. Укажите больший по модулю делитель.';
      if (node.code === 'string_failed')
        return 'Не удалось вычислить остаток. Проверьте числовое поле и делитель.';
    }
    if (node.component === 'xf.dt.now' && node.code === 'expression_failed')
      return 'Не удалось добавить время расчёта. Проверьте входную таблицу и имя нового поля.';
    if (
      [
        'xf.text.similarity',
        'xf.text.base64',
        'xf.text.padding',
        'xf.text.reverse',
        'xf.text.repeat',
        'xf.text.slug',
        'xf.text.strip_html',
        'xf.text.tocolumns',
        'xf.num.round',
        'xf.num.mod',
        'xf.num.abs',
        'xf.num.sqrt',
        'xf.num.bucketize',
        'xf.num.log',
        'xf.num.power',
        'xf.dt.parse',
        'xf.dt.format',
        'xf.dt.epoch',
        'xf.dt.extract',
        'xf.dt.diff',
        'xf.dt.bin',
        'xf.dt.now',
        'xf.dt.tz',
        'xf.dt.trunc',
        'xf.dt.add',
        'xf.url.parse',
        'xf.hash',
        'xf.text.match',
        'xf.text.replace',
        'xf.regex.match',
        'xf.regex',
        'xf.regex.extract',
      ].includes(node.component)
    ) {
      switch (node.code) {
        case 'duplicate_field':
          return 'Имена полей совпадают. Проверьте входные поля и задайте уникальное имя результата.';
        case 'field_not_found':
          return 'Поле не найдено. Выберите поле входной таблицы.';
        case 'table_not_found':
          return 'Таблица не найдена. Проверьте выход предыдущего узла.';
        case 'string_failed':
          if (node.component === 'xf.num.power')
            return 'Не удалось возвести в степень. Проверьте числовое поле и показатель степени.';
          if (node.component === 'xf.num.log')
            return 'Не удалось вычислить логарифм. Проверьте числовое поле и основание.';
          if (node.component === 'xf.num.bucketize')
            return 'Не удалось разбить значения на интервалы. Проверьте числовое поле и границы.';
          if (node.component === 'xf.num.sqrt')
            return 'Не удалось вычислить квадратный корень. Выберите числовое поле.';
          if (node.component === 'xf.num.abs')
            return 'Не удалось вычислить модуль числа. Выберите числовое поле.';
          if (node.component === 'xf.num.round')
            return 'Не удалось округлить значения. Выберите числовое поле.';
          if (node.component === 'xf.dt.epoch')
            return 'Не удалось преобразовать время Unix. Проверьте направление, тип поля и диапазон значений.';
          if (node.component === 'xf.dt.bin')
            return 'Не удалось определить начало интервала. Проверьте тип поля и размер интервала.';
          if (node.component === 'xf.dt.tz')
            return 'Не удалось перевести время. Проверьте часовой пояс, тип поля и диапазон дат.';
          if (node.component === 'xf.dt.trunc')
            return 'Не удалось определить начало периода. Проверьте тип поля и диапазон дат.';
          if (node.component === 'xf.dt.add')
            return 'Не удалось сдвинуть дату. Проверьте тип поля и величину сдвига.';
          if (node.component === 'xf.dt.diff')
            return 'Проверьте оба поля. В каждом нужна дата, дата со временем или момент времени.';
          if (node.component === 'xf.dt.extract')
            return 'Проверьте тип поля. Нужна дата, дата со временем или момент времени.';
          if (node.component === 'xf.dt.format')
            return 'Выберите поле с датой или временем. Форматы со смещением доступны только для моментов.';
          if (node.component === 'xf.dt.parse')
            return 'Не удалось разобрать дату и время. Проверьте поле и формат.';
          if (node.component === 'xf.text.tocolumns')
            return 'Не удалось разбить текст на поля. Проверьте поле и разделитель.';
          if (node.component === 'xf.text.strip_html')
            return 'Не удалось удалить HTML-теги. Проверьте исходное поле.';
          if (node.component === 'xf.text.slug')
            return 'Не удалось преобразовать значение в slug. Проверьте исходное поле.';
          if (node.component === 'xf.text.repeat')
            return 'Не удалось повторить строку. Проверьте поле и число повторов. Предел результата — 1 МиБ на ячейку.';
          if (node.component === 'xf.text.reverse')
            return 'Не удалось развернуть строку. Проверьте исходное поле.';
          if (node.component === 'xf.text.padding')
            return 'Не удалось дополнить строку. Проверьте поле, длину и заполнитель.';
          if (node.component === 'xf.text.base64')
            return 'Не удалось преобразовать Base64. Проверьте, что поле текстовое и режим выбран верно.';
          if (node.component === 'xf.text.similarity')
            return 'Не удалось сравнить строки. Проверьте, что оба поля текстовые и каждое значение содержит не более 1024 символов.';
          if (node.component === 'xf.url.parse')
            return 'Не удалось разобрать URL. Проверьте поле и выбранную часть URL.';
          if (node.component === 'xf.regex')
            return 'Не удалось заменить текст. Проверьте поле, регулярное выражение и подстановки. Предел результата — 1 МиБ на ячейку.';
          if (node.component === 'xf.regex.extract')
            return 'Не удалось извлечь текст. Проверьте поле, регулярное выражение и группы.';
          if (node.component === 'xf.regex.match')
            return 'Не удалось выполнить поиск. Проверьте поле и регулярное выражение.';
          if (node.component === 'xf.text.replace')
            return 'Не удалось заменить текст. Проверьте поле и сократите замену, чтобы результат не превышал 1 МиБ на ячейку.';
          return node.component === 'xf.hash'
            ? 'Не удалось вычислить хеш. Проверьте поле и алгоритм.'
            : 'Не удалось выполнить поиск. Проверьте поле и текст поиска.';
      }
    }
    if (node.component === 'xf.format' && node.code === 'string_failed')
      return 'Не удалось получить текст. Проверьте шаблон и тип поля.';
    if (node.code === 'sql_failed')
      return node.missing_column
        ? 'Столбец «' + node.missing_column + '» не найден. Проверьте имена полей входной таблицы.'
        : 'Ошибка преобразования SQL. Проверьте запрос и поля входной таблицы.';
    if (node.failed_format || node.code === 'render_failed') {
      const format = node.failed_format?.toUpperCase() ?? 'результат отчёта';
      if (node.code === 'timeout')
        return 'Истекло время формирования ' + format + '. Повторите запуск.';
      const reason =
        node.code === 'renderer_unavailable'
          ? 'Сервис рендеринга недоступен. Обратитесь к администратору.'
          : 'Проверьте макет и повторите запуск.';
      return 'Не удалось сформировать ' + format + '. ' + reason;
    }
    if (!node.code || node.code === 'run_failed' || !Object.hasOwn(reasons, node.code))
      return 'Не удалось выполнить узел. Подробности недоступны. Проверьте настройки узла.';
  }
  return node.code ? runReason(node.code) : undefined;
}
