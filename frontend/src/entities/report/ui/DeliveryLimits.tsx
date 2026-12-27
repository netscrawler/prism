import type { DeliveryIssue } from '../../../shared/api';
import { DeliveryWarning } from '../../../shared/ui/DeliveryWarning';

export function RecipientLimit({ name, issue }: { name?: string; issue: DeliveryIssue }) {
  return (
    <DeliveryWarning issue={issue}>
      {name && '«' + name + '». '}Отправка недоступна даже при ручном запуске.
    </DeliveryWarning>
  );
}

export function DisabledCron({ name }: { name?: string }) {
  return (
    <DeliveryWarning issue={{ reason: 'unavailable' }}>
      {name
        ? 'Расписание «' + name + '» выключено и не запустит отчёт автоматически.'
        : 'Есть выключенные расписания. По ним отчёт не запустится автоматически.'}{' '}
      Ручной запуск от расписания не зависит.
    </DeliveryWarning>
  );
}
