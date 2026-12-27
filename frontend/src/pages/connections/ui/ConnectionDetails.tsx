import { CircleAlert, CircleCheck } from 'lucide-react';
import { Fragment } from 'react';
import type { Connection, ConnectionCheckResult } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';

export function Properties({ connection }: { connection: Connection }) {
  // При недоступной схеме проверяем секретные пути из самой карточки.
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

const reasons = {
  timeout: 'Превышено время ожидания',
  dns_failed: 'Не удалось определить адрес сервера',
  connect_failed: 'Не удалось подключиться к серверу',
  tls_failed: 'Не удалось установить защищённое соединение',
  auth_failed: 'Сервер отклонил учётные данные',
  redirect_rejected: 'Перенаправление запрещено',
  bad_response: 'Некорректный ответ источника',
};

export function CheckResult({ result, source }: { result: ConnectionCheckResult; source: string }) {
  return result.ok ? (
    <p role="status" className={styles.success}>
      <CircleCheck aria-hidden size={15} /> {source} · Проверка пройдена · {result.latency_ms} мс
    </p>
  ) : (
    <p role="alert">
      <CircleAlert aria-hidden size={15} /> {source} · Проверка не пройдена · {result.latency_ms} мс
      {result.error && ' · ' + reasons[result.error.code]}
    </p>
  );
}
