import { runDate } from '../../../entities/run';
import type { DashboardVersionMetadata } from '../../../shared/api';
import { historyPeriod } from '../model/period';

export function Caption({ item }: { item: DashboardVersionMetadata }) {
  const { created_at, period, params } = item;
  return (
    <>
      <time dateTime={created_at}>{runDate(created_at, period?.timezone)}</time>
      <span>
        {item.report_revision ? 'Редакция ' + item.report_revision : 'Редакция неизвестна'}
      </span>
      <span>{historyPeriod(period)}</span>
      {Object.entries(params).map(([name, value]) => (
        <span key={name}>
          {name} = {String(value)}
        </span>
      ))}
    </>
  );
}
