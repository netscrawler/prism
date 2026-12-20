import { CircleAlert, CircleCheck } from 'lucide-react';
import { Fragment } from 'react';
import { Link } from 'react-router';
import type { Connection, ConnectionCheckResult, ConnectionUsage } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import type { Failure } from '../api/connections';
import styles from './Connections.module.css';

export function Properties({ connection }: { connection: Connection }) {
  // Карточку редактора сервер отдаёт без схемы, но с полным набором секретных путей.
  for (const path of Object.keys(connection.secrets)) {
    const value = path
      .split('.')
      .reduce<unknown>(
        (group, key) =>
          group && typeof group === 'object' ? (group as Record<string, unknown>)[key] : undefined,
        connection.properties,
      );
    if (value !== undefined) return <p role="alert">Открытые свойства не соответствуют схеме.</p>;
  }
  return (
    <dl className={styles.values}>
      {Object.entries(connection.properties).map(([field, value]) => (
        <Fragment key={field}>
          <dt>{field}</dt>
          <dd>
            {value == null || value === ''
              ? '—'
              : typeof value === 'string'
                ? value
                : JSON.stringify(value)}
          </dd>
        </Fragment>
      ))}
      {Object.entries(connection.secrets).map(([field, set]) => (
        <Fragment key={field}>
          <dt>{field}</dt>
          <dd>{set ? 'Задано' : 'Не задано'}</dd>
        </Fragment>
      ))}
    </dl>
  );
}

export function Reports({ reports }: { reports?: ConnectionUsage[] }) {
  if (!reports) return <p>Сведения об отчётах недоступны.</p>;
  if (!reports.length) return <p>Нет связанных отчётов.</p>;
  return (
    <ul>
      {reports.map((report) => (
        <li key={report.report_id}>
          <Link to={linkTo('/reports/:id/edit', { id: report.report_id })}>
            {report.report_name}
          </Link>
          {report.archived && ' · В архиве'}
          {report.node_ids.length > 0 && (
            <div>
              Узлы: <code>{report.node_ids.join(', ')}</code>
            </div>
          )}
        </li>
      ))}
    </ul>
  );
}

const paths = {
  report: '/reports/:id/edit',
  connection: '/connections/:id',
  run: '/runs/:id',
} as const;

export function CommandError({ failure }: { failure: Failure }) {
  const wait = Number(failure.retryAfter);
  return (
    <div role="alert">
      <CircleAlert aria-hidden size={15} />{' '}
      {failure.error === 'connection_name_conflict'
        ? 'Подключение с таким именем и видом уже существует.'
        : failure.message}
      {failure.status === 429 && wait > 0 && ' Повторите через ' + wait + ' с.'}
      {failure.dependencies.map(({ type, id }) => (
        <div key={type + id}>
          {type === 'report' || type === 'connection' || type === 'run' ? (
            <Link to={linkTo(paths[type], { id })}>
              {type === 'report' ? 'Отчёт' : type === 'connection' ? 'Подключение' : 'Запуск'} {id}
            </Link>
          ) : (
            id
          )}
        </div>
      ))}
      {failure.truncated && <p>Показаны не все зависимости.</p>}
      {failure.requestId && <RequestId requestId={failure.requestId} />}
    </div>
  );
}

const reasons = {
  timeout: 'Превышено время ожидания',
  dns_failed: 'Не удалось определить адрес сервера',
  connect_failed: 'Не удалось подключиться к серверу',
  tls_failed: 'Не удалось установить защищённое соединение',
  auth_failed: 'Сервер отклонил учётные данные',
  redirect_rejected: 'Перенаправление запрещено',
  bad_response: 'Некорректный ответ источника',
};

export function CheckResult({ result }: { result: ConnectionCheckResult }) {
  return result.ok ? (
    <p role="status" className={styles.success}>
      <CircleCheck aria-hidden size={15} /> Проверка пройдена · {result.latency_ms} мс
    </p>
  ) : (
    <p role="alert">
      <CircleAlert aria-hidden size={15} /> Проверка не пройдена · {result.latency_ms} мс
      {result.error && ' · ' + reasons[result.error.code]}
    </p>
  );
}
