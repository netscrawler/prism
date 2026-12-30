import type { FieldError } from './generated';

const labels: Record<string, string> = {
  code: 'Код Lua',
  timezone: 'Часовой пояс',
  period: 'Период',
  display_name: 'Отображаемое имя',
  permissions: 'Полномочия',
  description: 'Описание',
  definition: 'Определение набора',
  name: 'Имя',
  title: 'Заголовок',
  id: 'Идентификатор',
  comment: 'Комментарий',
  type: 'Тип',
  login: 'Логин',
  password: 'Пароль',
  new_password: 'Новый пароль',
  email: 'Электронная почта',
  groups: 'Группы',
  group_ids: 'Группы',
  owner: 'Права владельца',
  owner_id: 'Владелец',
  everyone: 'Все пользователи',
  role: 'Роль',
  host: 'Сервер',
  ttl_days: 'Срок действия',
  recipients: 'Получатели',
  crons: 'Расписания',
  active: 'Активен',
  evaluation: 'Условие доставки (CEL)',
  default_period: 'Период по умолчанию',
  uses_period: 'Использовать период',
  cache_ttl_minutes: 'Срок кэша, мин',
  days: 'Хранить дней',
  max_versions: 'Максимум версий',
  script: 'Код Lua',
  script_name: 'Скрипт из библиотеки',
  sql: 'SQL',
  query: 'Запрос',
  connection: 'Подключение',
  nodes: 'Узлы отчёта',
  inputs: 'Входы',
  outputs: 'Выходы',
  output: 'Выходная таблица',
  component: 'Компонент',
  formats: 'Форматы',
  layout: 'Макет',
  axis: 'Ось',
  format: 'Формат',
  timeout: 'Тайм-аут, с',
  delimiter: 'Разделитель',
  auth: 'Авторизация',
  auth_header: 'Заголовок авторизации',
  sheet: 'Лист',
  root: 'Корневой элемент',
  columns: 'Столбцы',
  order_by: 'Порядок выбора',
  count: 'Количество строк',
  decimals: 'Точность',
  divisor: 'Делитель',
  base: 'Основание',
  exponent: 'Показатель степени',
  low: 'Нижняя граница',
  high: 'Верхняя граница',
  bounds: 'Пороги',
  labels: 'Подписи',
  on_precision_loss: 'При нехватке точности',
  amount: 'Количество',
  seed: 'Зерно выборки',
  offset: 'Смещение',
  buckets: 'Число частей',
  fields: 'Поля',
  mapping: 'Переименование полей',
  casts: 'Смена типов полей',
  main_table: 'Основная таблица',
  lookups: 'Справочники',
  left_table: 'Левая таблица',
  right_table: 'Правая таблица',
  join_type: 'Вид соединения',
  tables: 'Входные таблицы',
  match_by: 'Сопоставление столбцов',
  keys: 'Пары ключей',
  start_column: 'Начальное поле',
  end_column: 'Конечное поле',
  left_column: 'Левое поле',
  right_column: 'Правое поле',
  left: 'Левое поле',
  right: 'Правое поле',
  op: 'Сравнение',
  column: 'Поле',
  func: 'Функция',
  separator: 'Разделитель',
  suffix: 'Суффикс',
  needle: 'Что искать',
  search: 'Что искать',
  replacement: 'Чем заменить',
  group_index: 'Номер группы',
  group_names: 'Имена групп',
  output_columns: 'Имена полей',
  drop_source: 'Удалить исходное поле',
  algorithm: 'Алгоритм',
  unit: 'Единица длины',
  start: 'Начальная позиция',
  length: 'Длина',
  side: 'Сторона',
  fill: 'Заполнитель',
  time_column: 'Время события',
  gap: 'Порог паузы',
  gap_unit: 'Единица времени',
  session_column: 'Поле номера сессии',
  emit_seq: 'Нумеровать события в сессии',
  seq_column: 'Поле номера события',
  quantile: 'Уровень квантиля',
  output_column: 'Имя результата',
  target_type: 'Тип',
  rounding: 'Округление',
  on_error: 'При ошибке',
  kind: 'Вид графика',
  table: 'Таблица',
  series: 'Ряды',
  pattern: 'Шаблон RE2',
  default: 'Значение по умолчанию',
  options_from: 'Источник вариантов',
  enum: 'Варианты',
  minimum: 'Минимум',
  maximum: 'Максимум',
  required: 'Обязательное поле',
  node_id: 'Узел',
  params: 'Параметры',
  parameters: 'Параметры',
  ad_group_guid: 'Группа AD',
  access_group_id: 'Группа доступа',
  chat_id: 'Чат',
  thread_id: 'Тема',
  remote_path: 'Путь SMB',
  subject: 'Тема письма',
  body: 'Текст письма',
  dest: 'Адресаты',
  copy: 'Копия',
  cron: 'Расписание',
};

function key(field: Pick<FieldError, 'field' | 'path'>) {
  return (
    (field.path ?? field.field ?? '')
      .replace(/\/\d+$/, '')
      .split('/')
      .at(-1) ?? ''
  );
}

export function fieldLabel(
  field: Pick<FieldError, 'field' | 'path'>,
  nodes?: readonly { id?: string; component?: string }[],
  parameters?: readonly { name?: string; title?: string }[],
) {
  const path = field.path ?? field.field ?? '';
  const parameter = /^\/(?:dsl\/)?params\/([^/]+)$/.exec(path);
  if (parameter) {
    const name = parameter[1]!.replaceAll('~1', '/').replaceAll('~0', '~');
    const declared = Array.isArray(parameters) && parameters.find((p) => p?.name === name);
    if (!declared) return 'Параметр';
    const title = (typeof declared.title === 'string' && declared.title) || name;
    return 'Параметр ' + title;
  }
  const part = key(field);
  const label = Object.hasOwn(labels, part) ? labels[part] : undefined;
  const match = /^\/(?:dsl\/)?(nodes|parameters)\/(\d+)(?:\/|$)/.exec(path);
  if (!match) return label ?? 'Документ';
  const i = Number(match[2]);
  const node = match[1] === 'nodes';
  const name = node ? nodes?.[i]?.id : parameters?.[i]?.name;
  const object =
    (node ? 'Узел ' : 'Параметр ') + (typeof name === 'string' && name ? name : '№ ' + (i + 1));
  if (part === 'parameters') return object;
  if (part === 'buckets' && nodes?.[i]?.component === 'xf.num.bucketize')
    return object + ' · Число интервалов';
  if (path.endsWith('/properties/pattern'))
    return (
      object +
      (nodes?.[i]?.component?.startsWith('xf.regex') ? ' · Регулярное выражение' : ' · Шаблон')
    );
  if (path.endsWith('/properties/values')) return object + ' · Значения для подстановки';
  if (path.endsWith('/properties/value') && nodes?.[i]?.component === 'xf.fill_constant')
    return object + ' · Константа';
  if (path.endsWith('/properties/column') && nodes?.[i]?.component?.startsWith('xf.fill_'))
    return object + ' · Заполняемое поле';
  const order = /\/properties\/order_by(?:\/(\d+)(?:\/(column|direction|nulls))?)?$/.exec(path);
  if (
    order &&
    (order[2] ||
      [
        'xf.sort',
        'xf.topn',
        'xf.skip',
        'xf.rank.filter',
        'xf.aggwin',
        'xf.cumulative',
        'xf.rownum',
        'xf.rank',
        'xf.denserank',
        'xf.first',
        'xf.last',
        'xf.ntile',
        'xf.lead',
        'xf.lag',
        'xf.fill_forward',
        'xf.fill_backward',
      ].includes(nodes?.[i]?.component ?? ''))
  ) {
    if (!order[1]) return object + ' · Ключи сортировки';
    const names: Record<string, string> = {
      column: 'Поле сортировки',
      direction: 'Направление',
      nulls: 'Положение NULL',
    };
    return object + ' · ' + (names[part] ?? 'Ключ') + ' ' + (Number(order[1]) + 1);
  }
  const lookup =
    /\/properties\/lookups\/(\d+)(?:\/(table|join_type|keys)(?:\/(\d+)(?:\/(left|right))?)?)?$/.exec(
      path,
    );
  if (lookup) {
    const number = Number(lookup[1]) + 1;
    if (lookup[3]) {
      const title =
        lookup[4] === 'left'
          ? 'Основное поле'
          : lookup[4] === 'right'
            ? 'Поле справочника'
            : 'Пара';
      return object + ' · ' + title + ' ' + number + '.' + (Number(lookup[3]) + 1);
    }
    const title =
      lookup[2] === 'keys'
        ? 'Пары ключей справочника'
        : lookup[2] === 'join_type'
          ? 'Вид соединения'
          : 'Справочник';
    return object + ' · ' + title + ' ' + number;
  }
  const mapped = /\/properties\/fields\/(\d+)(?:\/(table|field|name))?$/.exec(path);
  if (mapped) {
    if (!mapped[2]) return object + ' · Поле ' + (Number(mapped[1]) + 1);
    const title =
      part === 'table' ? 'Таблица поля' : part === 'field' ? 'Исходное поле' : 'Имя результата';
    return object + ' · ' + title + ' ' + (Number(mapped[1]) + 1);
  }
  const table = /\/properties\/tables\/(\d+)$/.exec(path);
  if (table) return object + ' · Таблица ' + (Number(table[1]) + 1);
  const group = /\/properties\/group_by(?:\/(\d+))?$/.exec(path);
  if (group)
    return object + (group[1] ? ' · Ключ ' + (Number(group[1]) + 1) : ' · Ключи группировки');
  const aggregation = /\/properties\/aggregations(?:\/(\d+)(?:\/(func|column|output))?)?$/.exec(
    path,
  );
  if (aggregation) {
    if (!aggregation[1]) return object + ' · Показатели';
    const names: Record<string, string> = {
      func: 'Функция',
      column: 'Поле',
      output: 'Имя результата',
    };
    return object + ' · ' + (names[part] ?? 'Показатель') + ' ' + (Number(aggregation[1]) + 1);
  }
  const distinct = /\/properties\/(columns|order_by)(?:\/(\d+))?$/.exec(path);
  if (distinct) {
    const keys = distinct[1] === 'columns';
    if (!distinct[2]) return object + (keys ? ' · Ключевые поля' : ' · Порядок выбора');
    return object + (keys ? ' · Ключевое поле ' : ' · Поле порядка ') + (Number(distinct[2]) + 1);
  }
  const condition = /\/properties\/conditions\/(\d+)(?:\/(column|op|values)(?:\/(\d+))?)?$/.exec(
    path,
  );
  if (condition) {
    const number = Number(condition[1]) + 1;
    const names: Record<string, string> = { values: 'Значение', op: 'Оператор', column: 'Поле' };
    const title = names[part] ?? 'Условие';
    return (
      object + ' · ' + title + ' ' + number + (condition[3] ? '.' + (Number(condition[3]) + 1) : '')
    );
  }
  if (path.endsWith('/properties/conditions')) return object + ' · Условия';
  if (path.endsWith('/properties/match')) return object + ' · Должны выполняться';
  if (path.endsWith('/properties/count') && nodes?.[i]?.component === 'xf.dt.bin')
    return object + ' · Размер интервала';
  if (path.endsWith('/properties/count') && nodes?.[i]?.component === 'xf.text.repeat')
    return object + ' · Число повторов';
  if (
    path.endsWith('/properties/unit') &&
    ['xf.dt.diff', 'xf.dt.add', 'xf.dt.bin'].includes(nodes?.[i]?.component ?? '')
  )
    return object + ' · Единица времени';
  if (path.endsWith('/properties/unit') && nodes?.[i]?.component === 'xf.dt.trunc')
    return object + ' · Период';
  if (path.endsWith('/properties/unit') && nodes?.[i]?.component === 'xf.dt.extract')
    return object + ' · Часть даты';
  if (path.endsWith('/properties/kind') && nodes?.[i]?.component === 'xf.url.parse')
    return object + ' · Часть URL';
  if (path.endsWith('/properties/mode') && nodes?.[i]?.component === 'xf.dt.epoch')
    return object + ' · Направление';
  if (path.endsWith('/properties/mode') && nodes?.[i]?.component === 'xf.text.base64')
    return object + ' · Режим';
  if (path.endsWith('/properties/mode') && nodes?.[i]?.component === 'xf.case')
    return object + ' · Регистр';
  if (path.endsWith('/properties/mode') && nodes?.[i]?.component === 'xf.text.match')
    return object + ' · Где искать';
  if (path.endsWith('/properties/mode'))
    return (
      object + (nodes?.[i]?.component === 'xf.surrogatekey' ? ' · Тип ключа' : ' · Оставить строки')
    );
  const expression =
    /\/properties\/expression((?:\/(?:left|right))*)(?:\/(op|column|type|value))?$/.exec(path);
  const position = /\/properties\/values\/(\d+)(?:\/(column|type|value))?$/.exec(path);
  if (expression || position) {
    const number = position
      ? String(Number(position[1]) + 1)
      : expression![1]!
          .split('/')
          .slice(1)
          .map((side) => (side === 'left' ? '1' : '2'))
          .join('.');
    const names: Record<string, string> = {
      column: 'Поле',
      type: 'Тип константы',
      value: 'Константа',
      op: 'Выражение',
    };
    const title = names[part] ?? (position ? 'Источник' : 'Выражение');
    return object + ' · ' + title + (number ? ' ' + number : '');
  }
  const cast = /\/properties\/casts\/(\d+)\//.exec(path);
  if (cast && label)
    return (
      object + ' · ' + (part === 'format' ? 'Формат даты' : label) + ' ' + (Number(cast[1]) + 1)
    );
  const join = /\/properties\/keys\/(\d+)(?:\/(left|right))?$/.exec(path);
  if (join) return object + ' · ' + (join[2] ? label : 'Пара') + ' ' + (Number(join[1]) + 1);
  const pair = /\/properties\/mapping\/(\d+)\/(from|to)$/.exec(path);
  if (pair)
    return (
      object + (part === 'from' ? ' · Исходное имя ' : ' · Новое имя ') + (Number(pair[1]) + 1)
    );
  return label ? object + ' · ' + label : object;
}

const reasons: Record<string, string> = {
  incompatible_dataset: 'Проверьте совместимость таблиц, колонок, параметров и зависимостей.',
  invalid_groups: 'Выберите существующие группы без повторов.',
  invalid_owner:
    'Учётная запись недоступна или меняется. Повторите попытку или выберите другого владельца.',
  invalid_owner_rights: 'Владельцу нужны просмотр и изменение.',
  cycle: 'В графе есть цикл. Удалите обратную связь между узлами.',
  input_count: 'Число входов не подходит компоненту. Проверьте связи узла.',
  sink_as_input: 'Выход отчёта нельзя использовать как вход. Выберите источник или обработку.',
  unknown_component: 'Компонент не найден. Выберите доступный компонент.',
  invalid_node_id: 'Исправьте идентификатор узла.',
  reserved_table_name: 'Имя таблицы зарезервировано. Выберите другое имя.',
  reserved_parameter_name: 'Имя параметра зарезервировано. Выберите другое имя.',
  invalid_parameter_constraint:
    'Ограничение не подходит типу параметра. Исправьте ограничение или смените тип.',
  invalid_options_node: 'Выберите источник вариантов из доступных узлов.',
  unknown_options_table: 'Выберите существующую таблицу вариантов.',
  param_unknown: 'Параметр не объявлен. Проверьте список параметров отчёта.',
  nothing_to_deliver: 'Выберите получателя или включите панель отчёта.',
  x_ui_too_large: 'Размер настроек превышает 256 КиБ. Сократите настройки редактора.',
  required_field: 'Заполните обязательное поле.',
  required: 'Заполните обязательное поле.',
  missing: 'Заполните обязательное поле.',
  empty: 'Заполните обязательное поле.',
  unknown_field: 'Неизвестное поле. Удалите его или исправьте имя.',
  duplicate_reference: 'Удалите повторяющееся значение.',
  duplicate_node_id: 'Имя узла занято. Выберите другое имя.',
  duplicate_parameter_name: 'Имя параметра занято. Выберите другое имя.',
  missing_report_output: 'Добавьте хотя бы один выход отчёта.',
  connection_not_found: 'Подключение не найдено. Выберите доступное подключение.',
  connection_kind_mismatch: 'Выберите подключение подходящего типа.',
  connection_choice: 'Укажите подключение или прямой адрес.',
  script_not_found: 'Скрипт не найден. Выберите скрипт из библиотеки.',
  secret_not_found: 'Секрет не найден. Выберите доступный секрет.',
  recipient_not_found: 'Получатель не найден. Выберите другого получателя.',
  cron_not_found: 'Расписание не найдено. Выберите другое расписание.',
  unknown_input: 'Вход не найден. Выберите существующий узел.',
  unknown_node: 'Узел не найден. Выберите существующий узел.',
  parameter_options_conflict: 'Выберите один источник',
  param_missing: 'Укажите значение параметра.',
  param_range: 'Вне диапазона. Проверьте границы параметра.',
  param_enum: 'Выберите значение из списка.',
  param_type: 'Проверьте тип значения параметра.',
  param_pattern: 'Значение не соответствует шаблону. Проверьте формат.',
  cel_compile: 'Проверьте синтаксис условия CEL.',
  empty_code: 'Добавьте инструкцию Lua. Одних комментариев недостаточно.',
  lua_compile: 'Ошибка компиляции Lua. Проверьте код.',
  invalid_json: 'Исправьте синтаксис JSON.',
  invalid_type: 'Проверьте тип значения.',
  table_name_conflict: 'Имя таблицы занято. Выберите другое имя.',
  not_found: 'Объект не найден. Выберите доступный объект.',
};

export function diagnosticPosition(message: string) {
  const match = /(?:line|строка)\s+(\d+)(?:[:, ]+(?:column|столбец)?\s*(\d+))?/i.exec(message);
  if (!match) return;
  const line = Number(match[1]);
  const column = Number(match[2] ?? 1);
  if (Number.isSafeInteger(line) && line > 0 && Number.isSafeInteger(column) && column > 0)
    return { line, column, hasColumn: match[2] !== undefined };
}

const languages: Record<string, string> = {
  script: 'Lua',
  code: 'Lua',
  query: 'SQL',
  sql: 'SQL',
  evaluation: 'CEL',
};

// Текст ответа может содержать фрагменты запроса. Для кода берём только координаты.
export function fieldReason(field: FieldError, message: unknown) {
  const path = (field.path ?? '').replace(/^\/dsl(?=\/)/, '');
  const part = path.startsWith('/params/') ? '' : key(field);
  if (path.endsWith('/properties/lookups'))
    return 'Укажите по одной таблице от каждого входа. Допустимо до трёх справочников.';
  if (/\/properties\/fields\/\d+\/table$/.test(path))
    return 'Укажите основную таблицу или один из справочников.';
  if (/\/properties\/fields\/\d+\/name$/.test(path))
    return 'Укажите уникальное имя поля результата.';
  if (/\/properties\/fields\/\d+\/field$/.test(path)) return 'Укажите исходное поле.';
  if (path.endsWith('/properties/tables'))
    return 'Укажите по одной таблице от каждого из двух или трёх входов.';
  if (/\/properties\/(?:(?:left|right|main)_table|lookups\/\d+\/table|tables\/\d+)$/.test(path)) {
    if (field.code === 'duplicate_reference') return 'Выберите таблицы разных входных узлов.';
    if (field.code === 'invalid_schema' || field.code === 'unknown_table')
      return 'Укажите таблицу входного узла.';
  }
  if (field.code === 'invalid_schema') {
    if (/\/properties\/(?:lookups\/\d+\/)?keys$/.test(path))
      return 'Добавьте хотя бы одну пару полей.';
    if (/\/properties\/(?:lookups\/\d+\/)?keys\/\d+\/(left|right)$/.test(path))
      return 'Укажите имя поля.';
    if (path.endsWith('/properties/match_by'))
      return 'Выберите сопоставление по имени или позиции.';
    if (/\/properties\/(?:lookups\/\d+\/)?join_type$/.test(path)) return 'Выберите вид соединения.';
    if (path.endsWith('/properties/aggregations')) return 'Добавьте хотя бы один показатель.';
    if (/\/properties\/aggregations\/\d+\/func$/.test(path)) return 'Выберите функцию.';
    if (path.endsWith('/properties/group_by')) return 'Укажите ключи группировки списком полей.';
    if (/\/properties\/group_by\/\d+$/.test(path)) return 'Укажите имя поля.';
    if (/\/properties\/(count|seed)$/.test(path))
      return 'Введите целое число от 0 до 2 147 483 647.';
    if (/\/properties\/order_by\/\d+\/direction$/.test(path))
      return 'Выберите направление сортировки.';
    if (/\/properties\/order_by\/\d+\/nulls$/.test(path)) return 'Выберите положение NULL.';
    if (path.endsWith('/properties/order_by'))
      return 'Укажите порядок выбора списком полей и добавьте хотя бы одно ключевое поле.';
    if (path.endsWith('/properties/conditions')) return 'Добавьте хотя бы одно условие.';
    if (/\/properties\/conditions\/\d+\/values(?:\/\d+)?$/.test(path))
      return 'Проверьте значения для выбранного оператора.';
    if (path.endsWith('/properties/values')) return 'Укажите от 1 до 32 значений.';
    if (/\/properties\/expression(?:\/(?:left|right))*(?:\/op)?$/.test(path))
      return 'Выберите поле, константу или операцию.';
    if (/\/properties\/values\/\d+$/.test(path)) return 'Выберите поле или константу.';
  }
  if (part === 'kind' && field.path?.includes('/blocks/')) return 'Выберите вид графика';
  if (part === 'ad_group_guid' && field.code === 'invalid') return 'Проверьте GUID группы AD.';
  if (
    !Object.hasOwn(labels, part) &&
    !Object.hasOwn(reasons, field.code) &&
    /^\/(dsl|nodes|parameters)\//.test(field.path ?? '') &&
    !field.path?.includes('/params/')
  )
    return 'Проверьте значение в JSON.';
  if (part === 'script' && message === 'Введите код Lua.') return message;
  if (field.code === 'lua_compile' && part === 'script_name')
    return 'Проверьте код скрипта в библиотеке.';
  if (
    typeof message === 'string' &&
    (Object.hasOwn(languages, part) || field.path?.includes('/properties/params/'))
  ) {
    const pos = diagnosticPosition(message);
    if (pos) {
      const language = Object.hasOwn(languages, part) ? languages[part] : 'CEL';
      const reason =
        message.startsWith('Ошибка компиляции') ||
        (part === 'code' && !message.endsWith('syntax error'))
          ? 'компиляции'
          : 'синтаксиса';
      const column =
        pos.column > 1 || (language === 'Lua' && pos.hasColumn) ? ', столбец ' + pos.column : '';
      return `Ошибка ${reason} ${language}, строка ${pos.line}${column}. Проверьте код.`;
    }
  }
  if (path.endsWith('/properties/pattern')) return 'Проверьте шаблон.';
  if (part === 'pattern') return 'Проверьте синтаксис регулярного выражения RE2.';
  if (path === '/live/cache_ttl_minutes') return 'Введите от 1 до 1 440 минут.';
  if (path === '/history/days') return 'Введите от 1 до 3 650 дней.';
  if (path === '/history/max_versions') return 'Введите от 1 до 10 000 версий.';
  if (part === 'connection' && field.code === 'not_found') return reasons.connection_not_found!;

  if (message === 'Invalid email template') return 'Ошибка шаблона. Проверьте синтаксис выражений.';
  return Object.hasOwn(reasons, field.code)
    ? reasons[field.code]!
    : 'Проверьте значение и повторите проверку.';
}

export function fieldSummary(field: FieldError) {
  return fieldLabel(field) + ' · ' + (field.message ?? 'Проверьте значение.');
}
