import { Link } from 'react-router';
import type { ConnectionUsage, ScriptListItem, SharedEntityReport, Recipient } from '../api';
import { linkTo } from '../routes';

export function Reports({ reports }: { reports?: ConnectionUsage[] | ScriptListItem['usage'] }) {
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
          {'node_ids' in report && report.node_ids.length > 0 && (
            <div>
              Узлы: <code>{report.node_ids.join(', ')}</code>
            </div>
          )}
        </li>
      ))}
    </ul>
  );
}

function ReportLinks({ reports }: { reports?: SharedEntityReport[] }) {
  return (
    <Reports
      reports={reports?.map(({ id, name, archived }) => ({
        report_id: id,
        report_name: name,
        archived,
      }))}
    />
  );
}

type Delivery = Pick<Recipient, 'revision' | 'usages' | 'affected_reports'>;
export function SharedEntityReports({ item, saved }: { item?: Delivery; saved?: Delivery }) {
  const usage = item?.usages;
  const affected = saved?.revision === item?.revision ? saved?.affected_reports : undefined;
  const ids = new Set(affected?.map((report) => report.id));
  const changed = usage
    ? usage.reports.filter((report) => ids.has(report.id))
    : item?.affected_reports;
  const other = usage?.reports.filter((report) => !ids.has(report.id));
  return (
    <>
      {usage?.incomplete && <p>Часть связей недоступна для просмотра.</p>}
      {!!changed?.length && (
        <>
          <h3>Затронутые отчёты</h3>
          <ReportLinks reports={changed} />
        </>
      )}
      {other?.length || (!changed?.length && !usage?.incomplete) ? (
        <>
          <h3>Связанные отчёты</h3>
          <ReportLinks reports={other} />
        </>
      ) : null}
      {!!usage?.alert_rules?.length && (
        <>
          <h3>Правила оповещений</h3>
          <ul>
            {usage.alert_rules.map((rule) => (
              <li key={rule.id}>
                <Link to={linkTo('/alert-rules/:id', { id: rule.id })}>{rule.name}</Link>
                {!rule.enabled && ' · Выключено'}
              </li>
            ))}
          </ul>
        </>
      )}
      {usage?.run_ids?.map((run) => (
        <Link key={run} to={linkTo('/runs/:id', { id: run })}>
          Запуск {run}
        </Link>
      ))}
    </>
  );
}
