import { useQuery } from '@tanstack/react-query';
import {
  CircleAlert,
  CircleCheck,
  CircleMinus,
  Clock,
  LoaderCircle,
  RefreshCw,
  TriangleAlert,
} from 'lucide-react';
import { useSessionState } from '../../../entities/session';
import { getSystemStatus, readError, type SystemStatus } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import css from './System.module.css';

const path = '/api/v1/system/status';
const cleanupNames = {
  artifacts: 'Артефакты',
  dashboards: 'Дашборды',
  live_results: 'Результаты просмотра',
  audit: 'Аудит',
  runs: 'Запуски',
  idempotency_keys: 'Ключи идемпотентности',
  api_tokens: 'Токены API',
  sessions: 'Сеансы',
  telegram_link_codes: 'Коды привязки Telegram',
  telegram_link_issues: 'Выдача кодов Telegram',
};

function time(value: string | number | null) {
  return value === null
    ? indicator('second', 'Нет данных')
    : new Date(value).toLocaleString('ru-RU', { timeZone: 'UTC' }) + ' UTC';
}

function measurement(value: number | null, unit = '') {
  return value === null
    ? indicator('second', 'Нет измерения')
    : value.toLocaleString('ru-RU') + unit;
}

const icons = { good: CircleCheck, warn: Clock, bad: CircleAlert, second: CircleMinus };

function indicator(tone: keyof typeof icons, label: string) {
  const Icon = icons[tone];
  return (
    <span>
      <Icon size={15} aria-hidden style={{ color: `var(--${tone})` }} /> {label}
    </span>
  );
}

function failure(code?: 'timeout' | 'unavailable') {
  if (code) return indicator('bad', code === 'timeout' ? 'Превышено время ожидания' : 'Недоступно');
}

const schedulerStates = {
  error: indicator('bad', 'Ошибка применения'),
  pending: indicator('warn', 'Ожидание применения'),
  applied: indicator('good', 'Применено'),
};

const schedulerErrors = {
  load_failed: 'Ошибка загрузки',
  apply_failed: 'Сбой применения',
  invalid_cron: 'Некорректное расписание',
  unknown: 'Неизвестная ошибка',
};

export function System() {
  const { version, state, clearFailure } = useSessionState();
  const denied = state.failure?.path === path;
  const { data, error, isFetching, refetch, dataUpdatedAt } = useQuery({
    queryKey: ['system', version],
    queryFn: async ({ signal }) => {
      const result = await getSystemStatus({ signal });
      const status = result.data;
      if (
        !status?.database ||
        !status.schema ||
        !status.ldap ||
        !status.worker ||
        !status.queue ||
        !status.scheduler ||
        !status.artifacts ||
        !status.connections ||
        !status.cleanup ||
        !status.time ||
        typeof status.build_version !== 'string'
      )
        throw readError(result);
      return status;
    },
    enabled: !denied,
    networkMode: 'always',
    retry: false,
    gcTime: 0,
  });
  const blocked =
    denied || (error && 'status' in error && (error.status === 401 || error.status === 403));
  const snapshot = !blocked && data;
  const AlertIcon = snapshot ? TriangleAlert : CircleAlert;
  return (
    <section className={styles.page}>
      <header className={styles.row}>
        <h2>Состояние системы</h2>
        <span role="status">
          {snapshot && <>Последнее успешное чтение {time(dataUpdatedAt)} </>}
          {isFetching && (
            <>
              <LoaderCircle aria-hidden size={15} /> {snapshot ? 'Обновляем…' : 'Загружаем…'}
            </>
          )}
        </span>
        <button
          disabled={isFetching}
          onClick={() => (denied ? clearFailure(path) : void refetch())}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
      </header>
      {!denied && error && (
        <div role="alert" style={snapshot ? { color: 'var(--warn)' } : undefined}>
          <AlertIcon aria-hidden size={15} /> {snapshot && 'Сведения устарели. '}
          {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
        </div>
      )}
      {snapshot && <Snapshot data={snapshot} />}
    </section>
  );
}

function Snapshot({ data }: { data: SystemStatus }) {
  const { database, schema, worker, ldap, queue, scheduler, artifacts, connections, cleanup } =
    data;
  return (
    <>
      <div className={css.metrics}>
        <section>
          <h3>Сервер</h3>
          <dl className={styles.values}>
            <dt>Версия</dt>
            <dd>{data.build_version}</dd>
            <dt>Время сервера</dt>
            <dd>{time(data.time)}</dd>
            <dt>База данных</dt>
            <dd>
              {failure(database.error_code) ??
                (database.available
                  ? indicator('good', 'Доступна')
                  : indicator('bad', 'Недоступна'))}
            </dd>
            <dt>Версия схемы</dt>
            <dd>{failure(schema.error_code) ?? measurement(schema.version)}</dd>
            <dt>LDAP</dt>
            <dd>
              {!ldap.configured ? (
                indicator('second', 'Отключён')
              ) : (
                <>
                  {ldap.last_error_code
                    ? indicator(
                        'bad',
                        ldap.last_error_code === 'database'
                          ? 'Ошибка базы данных (database)'
                          : 'Ошибка каталога (directory)',
                      )
                    : indicator('good', 'Настроен')}
                  <div>Последний успех {time(ldap.last_success)}</div>
                </>
              )}
            </dd>
            <dt>Подключения из БД</dt>
            <dd>{failure(connections.error_code) ?? measurement(connections.count)}</dd>
            <dt>Занято в хранилище</dt>
            <dd>{failure(artifacts.error_code) ?? measurement(artifacts.used_bytes, ' Б')}</dd>
            <dt>Очистка артефактов</dt>
            <dd>{time(artifacts.last_cleanup)}</dd>
          </dl>
        </section>
        <section>
          <h3>Исполнение и расписания</h3>
          <dl className={styles.values}>
            <dt>Исполнитель</dt>
            <dd>{worker.ready ? indicator('good', 'Готов') : indicator('bad', 'Не готов')}</dd>
            <dt>Длина очереди</dt>
            <dd>{failure(queue.error_code) ?? measurement(queue.length)}</dd>
            <dt>Планировщик</dt>
            <dd>
              {failure(scheduler.error_code) ??
                schedulerStates[scheduler.state] ??
                indicator('second', 'Нет измерения')}
              {scheduler.last_error_code && <div>{schedulerErrors[scheduler.last_error_code]}</div>}
            </dd>
            <dt>Требуемая ревизия</dt>
            <dd>{measurement(scheduler.desired_revision)}</dd>
            <dt>Применённая ревизия</dt>
            <dd>{measurement(scheduler.applied_revision)}</dd>
            <dt>Отставание</dt>
            <dd>{measurement(scheduler.lag_seconds, ' с')}</dd>
          </dl>
        </section>
      </div>
      <h3>Последние попытки очистки с запуска сервера</h3>
      <table className={styles.list + ' ' + css.cleanup}>
        <thead>
          <tr>
            <th>Объекты</th>
            <th>Завершение</th>
            <th>Результат</th>
          </tr>
        </thead>
        <tbody>
          {Object.entries(cleanupNames).map(([key, name]) => {
            const item = cleanup[key];
            return (
              <tr key={key}>
                <td>{name}</td>
                <td>{item ? time(item.finished_at) : '—'}</td>
                <td>
                  {!item
                    ? indicator('second', 'Нет данных')
                    : item.error_code
                      ? indicator('bad', 'Ошибка очистки')
                      : indicator('good', 'Успешно')}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </>
  );
}
