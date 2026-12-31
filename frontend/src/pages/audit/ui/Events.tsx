import {
  ChevronDown,
  ChevronRight,
  Ban,
  CircleMinus,
  CircleX,
  TriangleAlert,
  CircleCheck,
} from 'lucide-react';
import { useRef } from 'react';
import type { AuditEvent } from '../../../shared/api';
import { EventTime } from '../../../shared/ui/EventTime';
import styles from '../../../shared/ui/Resource.module.css';
import { actionName, objectLabel } from '../model/options';
import css from './Audit.module.css';

const results = {
  success: [CircleCheck, 'Успех', 'good'],
  denied: [Ban, 'Отказ', 'warn'],
  conflict: [TriangleAlert, 'Конфликт', 'warn'],
  failed: [CircleX, 'Ошибка', 'bad'],
} as const;

export function Events({
  events,
  opened,
  toggle,
}: {
  events: AuditEvent[];
  opened: number[];
  toggle: (id: number) => void;
}) {
  return (
    <table className={styles.list + ' ' + css.events}>
      <thead>
        <tr>
          <th>Время</th>
          <th>Исполнитель</th>
          <th>Действие</th>
          <th>Объект</th>
          <th>Результат</th>
          <th>Событие</th>
        </tr>
      </thead>
      {events.map((event) => (
        <EventRow
          key={event.id}
          event={event}
          open={opened.includes(event.id)}
          toggle={() => toggle(event.id)}
        />
      ))}
    </table>
  );
}

function EventRow({
  event,
  open,
  toggle,
}: {
  event: AuditEvent;
  open: boolean;
  toggle: () => void;
}) {
  const trigger = useRef<HTMLButtonElement>(null);
  const Chevron = open ? ChevronDown : ChevronRight;
  const [Icon, label, color] = Object.hasOwn(results, event.result)
    ? results[event.result]
    : ([CircleMinus, 'Неизвестно', 'second'] as const);
  const detailsId = 'audit-details-' + event.id;
  const system = event.method === 'system' || event.method === 'ctl';
  const details =
    open &&
    JSON.stringify(
      event.details,
      (key, value) => (/^(?:x[-_])?request[-_]?id$/i.test(key) ? undefined : value),
      2,
    );
  return (
    <tbody
      onKeyDown={(e) => {
        if (e.key === 'Escape' && open) {
          toggle();
          trigger.current?.focus();
        }
      }}
    >
      <tr>
        <td>
          <EventTime value={event.created_at} />
        </td>
        <td>{event.actor_login || (system ? 'Система' : 'Логин не указан')}</td>
        <td>{actionName(event.action)}</td>
        <td>{objectLabel(event.object_type, event.object_key, event.object_name)}</td>
        <td>
          <span className={css.result} style={{ color: 'var(--' + color + ')' }}>
            <Icon aria-hidden="true" size={15} /> {label}
          </span>
        </td>
        <td>
          <button
            ref={trigger}
            aria-label={'Подробности события ' + event.id}
            aria-controls={open ? detailsId : undefined}
            aria-expanded={open}
            onClick={toggle}
          >
            <Chevron size={15} aria-hidden />
          </button>
        </td>
      </tr>
      {open && (
        <tr id={detailsId}>
          <td colSpan={6} className={css.details}>
            <dl className={styles.values}>
              <dt>Время по UTC</dt>
              <dd>
                <time dateTime={event.created_at}>
                  {new Date(event.created_at).toLocaleString('ru-RU', { timeZone: 'UTC' })} UTC
                </time>
              </dd>
              <dt>ID исполнителя</dt>
              <dd>{event.actor_id ?? 'Нет данных'}</dd>
              {event.actor_ip && (
                <>
                  <dt>IP</dt>
                  <dd>{event.actor_ip}</dd>
                </>
              )}
              <dt>Код действия</dt>
              <dd>
                <code>{event.action}</code>
              </dd>
              <dt>Тип объекта</dt>
              <dd>
                <code>{event.object_type}</code>
              </dd>
              <dt>Ключ объекта</dt>
              <dd>{event.object_key ? <code>{event.object_key}</code> : 'Не указан'}</dd>
              <dt>Метод</dt>
              <dd>{event.method}</dd>
              <dt>Детали</dt>
              <dd>{details === '{}' ? 'Нет подробностей' : <code>{details}</code>}</dd>
            </dl>
          </td>
        </tr>
      )}
    </tbody>
  );
}
