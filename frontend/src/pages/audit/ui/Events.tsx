import { ChevronDown, ChevronRight, CircleAlert, CircleCheck } from 'lucide-react';
import { useRef } from 'react';
import type { AuditEvent } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';
import { actionName, objectType } from '../model/options';
import css from './Audit.module.css';

const results = { success: 'Успех', denied: 'Отказ', conflict: 'Конфликт', failed: 'Ошибка' };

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
          <th>Время, UTC</th>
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
  const Icon = event.result === 'success' ? CircleCheck : CircleAlert;
  const system = event.method === 'system' || event.method === 'ctl';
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
          <time dateTime={event.created_at}>
            {new Date(event.created_at).toLocaleString('ru-RU', { timeZone: 'UTC' })}
          </time>
        </td>
        <td>{event.actor_login || (system ? 'Система' : 'Логин не указан')}</td>
        <td>{actionName(event.action)}</td>
        <td>
          {objectType(event.object_type)} <code>{event.object_key}</code>
        </td>
        <td>
          <Icon aria-hidden size={15} /> {results[event.result]}
        </td>
        <td>
          <button ref={trigger} aria-expanded={open} onClick={toggle}>
            <Chevron size={15} aria-hidden />
            Подробности
          </button>
        </td>
      </tr>
      {open && (
        <tr>
          <td colSpan={6} className={css.details}>
            <dl className={styles.values}>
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
              <dt>Метод</dt>
              <dd>{event.method}</dd>
              <dt>Детали</dt>
              <dd>
                <code>
                  {JSON.stringify(
                    event.details,
                    (key, value) => (/^(?:x[-_])?request[-_]?id$/i.test(key) ? undefined : value),
                    2,
                  )}
                </code>
              </dd>
            </dl>
          </td>
        </tr>
      )}
    </tbody>
  );
}
