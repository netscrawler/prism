import { TriangleAlert } from 'lucide-react';
import type { ReactNode } from 'react';
import { Link } from 'react-router';
import type { DeliveryIssue } from '../api';
import { linkTo } from '../routes';
import styles from './DeliveryWarning.module.css';

const reasons = {
  unavailable: '',
  channel_disabled: 'Канал доставки недоступен.',
  chat_disabled: 'Рассылка в чат запрещена.',
  bot_left: 'Бот вышел из чата.',
  membership_unknown: 'Участие бота не подтверждено.',
  topic_closed: 'Тема Telegram закрыта.',
};

export function DeliveryWarning({
  issue,
  children,
}: {
  issue: DeliveryIssue;
  children?: ReactNode;
}) {
  return (
    <span className={styles.warning}>
      <TriangleAlert size={15} aria-hidden="true" />
      <span>
        {children ?? 'Отправка приостановлена.'} {reasons[issue.reason]}
      </span>
      {issue.chat_id ? (
        <Link to={linkTo('/chats/:id', { id: issue.chat_id })}>Открыть чат</Link>
      ) : (
        issue.recipient_id && (
          <Link to={linkTo('/recipients/:id', { id: issue.recipient_id })}>Открыть получателя</Link>
        )
      )}
    </span>
  );
}
