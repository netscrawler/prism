import { Link } from 'react-router';
import type { GroupRemovalImpact } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';

const labels = {
  report: 'Отчёт',
  report_alert: 'Оповещения отчёта',
  dashboard: 'Дашборд',
  library_panel: 'Библиотечная панель',
  exploration: 'Исследование',
  exploration_limits: 'Лимиты исследования',
  dataset: 'Набор данных',
  ldap: 'Сопоставление AD',
  alert_scope: 'Охват правила',
  script: 'Скрипт',
  connection: 'Подключение',
  secret: 'HTTP-секрет',
  recipient: 'Получатель',
  chat: 'Чат',
  cron: 'Расписание',
  alert_rule: 'Доступ к правилу',
};

export function RemovalImpact({ impact }: { impact: GroupRemovalImpact }) {
  return (
    <>
      <p>Участников: {impact.member_count}</p>
      {impact.blocked && (
        <p className={styles.warning}>
          Группа входит в охват оповещений. Сначала измените охват или удалите{' '}
          <Link to="/alert-rules">правило</Link>.
        </p>
      )}
      {!impact.assignments.length && <p>Назначений нет.</p>}
      {impact.assignments.map(({ kind, name, lost, retained }, index) => (
        <p key={index}>
          <strong>
            {labels[kind]}: {name || 'закрытое назначение'}
          </strong>
          {kind === 'report' && name && (
            <>
              <br />
              Потеряют доступ: {lost?.join(', ') || 'никто'}
              <br />
              Сохранят доступ: {retained?.join(', ') || 'никто'}
            </>
          )}
        </p>
      ))}
    </>
  );
}
