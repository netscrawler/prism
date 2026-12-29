import { getAuditFilterOptions, readError } from '../../../shared/api';

const kinds = new Map([
  ['account', ['Учётная запись', 'учётной записи']],
  ['alert_rule', ['Правило оповещений', 'правила оповещений']],
  ['api_token', ['API-токен', 'API-токена']],
  ['chat', ['Чат', 'чата']],
  ['connection', ['Подключение', 'подключения']],
  ['cron', ['Расписание', 'расписания']],
  ['database', ['База данных', 'базы данных']],
  ['exploration', ['Исследование', 'исследования']],
  ['exploration_limits', ['Лимиты исследования', 'лимитов исследования']],
  ['group', ['Группа доступа', 'группы доступа']],
  ['integration', ['Настройки интеграции', 'настроек интеграции']],
  ['ldap_mapping', ['Сопоставление AD', 'сопоставления AD']],
  ['ldap_tombstone', ['Удалённая учётная запись AD', 'метки удаления AD']],
  ['public_link', ['Публичная ссылка', 'публичной ссылки']],
  ['recipient', ['Получатель', 'получателя']],
  ['report', ['Отчёт', 'отчёта']],
  ['run', ['Запуск', 'запуска']],
  ['script', ['Скрипт', 'скрипта']],
  ['secret', ['Секрет', 'секрета']],
  ['session', ['Сеанс', 'сеанса']],
]);

const actions = new Map([
  ['account.unlock', 'Разблокировка учётной записи'],
  ['auth.login', 'Вход в кабинет'],
  ['auth.logout', 'Выход из кабинета'],
  ['chat.topic_create', 'Создание темы Telegram'],
  ['connection.test', 'Проверка подключения'],
  ['cron.apply', 'Применение расписания'],
  ['exploration.access', 'Изменение доступа к исследованию'],
  ['exploration.copy', 'Копирование исследования'],
  ['exploration.draft', 'Автосохранение черновика исследования'],
  ['integration.check', 'Проверка настроек интеграции'],
  ['ldap.sync.revoke', 'Отзыв доступа при синхронизации AD'],
  ['ldap_mapping.preview', 'Предпросмотр сопоставления AD'],
  ['maintenance.after_restore', 'Обслуживание после восстановления'],
  ['password.change', 'Смена пароля'],
  ['password.reset', 'Сброс пароля'],
  ['preview', 'Предпросмотр узла'],
  ['public_link.revoke', 'Отзыв публичной ссылки'],
  ['report.access', 'Изменение доступа к отчёту'],
  ['report.archive', 'Архивация отчёта'],
  ['report.copy', 'Копирование отчёта'],
  ['report.restore', 'Восстановление отчёта'],
  ['report.rollback', 'Откат отчёта'],
  ['report.validate', 'Проверка отчёта'],
  ['run.create', 'Запуск отчёта'],
  ['script.access', 'Изменение доступа к скрипту'],
  ['script.recover', 'Восстановление владельца скрипта'],
  ['script.rollback', 'Откат скрипта'],
  ['session.evict', 'Завершение сеанса'],
  ['telegram_link.apply', 'Привязка Telegram'],
  ['telegram_link.issue', 'Выдача кода привязки Telegram'],
  ['telegram_link.unlink', 'Отвязка Telegram'],
  ['token.create', 'Создание API-токена'],
  ['token.revoke', 'Отзыв API-токена'],
]);

for (const [type, [, object]] of kinds) {
  actions.set(type + '.create', actions.get(type + '.create') ?? 'Создание ' + object);
  actions.set(type + '.update', 'Изменение ' + object);
  actions.set(type + '.delete', 'Удаление ' + object);
}

function title(...parts: string[]) {
  return parts.filter(Boolean).join(' · ');
}

function objectType(type: string) {
  return kinds.get(type)?.[0] ?? type;
}

export function objectLabel(type: string, key: string, name?: string, filter = false) {
  if (type === 'connection' && key === '') return 'Подключение без сохранения';
  if (filter) return title(name ?? '', objectType(type), JSON.stringify(key));
  return title(objectType(type), name || key || 'Ключ не указан');
}

export function actionName(action: string) {
  return actions.get(action) ?? action;
}

export async function readOptions({ signal }: { signal: AbortSignal }) {
  const result = await getAuditFilterOptions({ signal, cache: 'no-store' });
  const data = result.data;
  if (
    !data ||
    !Array.isArray(data.actors) ||
    !Array.isArray(data.actions) ||
    !Array.isArray(data.object_types) ||
    !Array.isArray(data.objects) ||
    !data.actors.every(
      (actor) =>
        actor &&
        (actor.id === null || typeof actor.id === 'string') &&
        typeof actor.login === 'string' &&
        typeof actor.name === 'string' &&
        typeof actor.method === 'string',
    ) ||
    !data.objects.every(
      (object) =>
        object &&
        typeof object.type === 'string' &&
        typeof object.key === 'string' &&
        typeof object.name === 'string',
    ) ||
    !data.actions.every((value) => typeof value === 'string' && value) ||
    !data.object_types.every((value) => typeof value === 'string' && value)
  )
    throw readError(result);

  const actors = data.actors.map(({ id, name, login, method }) => {
    if (id) return { id, name: title(name, login) || id };
    const system = method === 'system' || method === 'ctl';
    return {
      id: JSON.stringify([method, login]),
      name: title(system ? 'Система' : '', login || (system ? '' : 'Логин не указан'), method),
    };
  });
  const seen = new Set<string>();
  const duplicates = new Set<string>();
  for (const { name } of actors) {
    if (seen.has(name)) duplicates.add(name);
    seen.add(name);
  }
  return {
    actors: actors.map(({ id, name }) => ({
      id,
      name: duplicates.has(name) && !id.startsWith('[') ? title(name, id) : name,
    })),
    actions: data.actions.map((id) => ({ id, name: title(actions.get(id) ?? '', id) })),
    object_types: data.object_types.map((id) => ({ id, name: objectType(id) })),
    objects: data.objects.map(({ type, key, name }) => ({
      id: JSON.stringify([type, key]),
      name: objectLabel(type, key, name, true),
    })),
  };
}
