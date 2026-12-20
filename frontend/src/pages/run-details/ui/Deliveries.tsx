import { CircleCheck, CircleX, Clock, TriangleAlert } from 'lucide-react';
import { runInstant } from '../../../entities/run';
import type { RunJournalDelivery } from '../../../shared/api';
import styles from './Deliveries.module.css';

const channels = { tg: 'Telegram', max: 'MAX', email: 'Email', smb: 'SMB' };
const states = {
  pending: { icon: Clock, label: 'В ожидании' },
  sent: { icon: CircleCheck, label: 'Отправлено' },
  failed: { icon: CircleX, label: 'Ошибка' },
  unknown: { icon: TriangleAlert, label: 'Исход неизвестен' },
};

export function Deliveries({ deliveries }: { deliveries: RunJournalDelivery[] }) {
  return (
    <section className={styles.deliveries}>
      <h3>Доставки</h3>
      <ul>
        {deliveries.map(
          ({ id, target, state, created_at, updated_at, artifact_ids, error_code }) => {
            const { icon: Icon, label } = states[state];
            return (
              <li key={id}>
                <div>
                  <span className={styles[state]}>
                    <Icon size={14} aria-hidden /> {label}
                  </span>
                  {error_code && (
                    <div>
                      <code>{error_code}</code>
                    </div>
                  )}
                </div>
                <div>
                  {channels[target.channel]}
                  {target.chat_id && (
                    <>
                      {' '}
                      · чат <code>{target.chat_id}</code>
                    </>
                  )}
                  {target.thread_id != null && <> · тема {target.thread_id}</>}
                  {target.addresses?.length ? ' · ' + target.addresses.join(', ') : null}
                  {artifact_ids.length > 0 && (
                    <p>
                      ID файлов <code>{artifact_ids.join(', ')}</code>
                    </p>
                  )}
                  {state === 'unknown' && (
                    <p className={styles.unknown}>
                      Сообщение могло дойти. При повторной отправке возможен дубликат.
                    </p>
                  )}
                </div>
                <div>
                  <p>Создано {runInstant(created_at)}</p>
                  <p>Обновлено {runInstant(updated_at)}</p>
                </div>
              </li>
            );
          },
        )}
      </ul>
    </section>
  );
}
