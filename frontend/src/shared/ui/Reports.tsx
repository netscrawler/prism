import { Link } from 'react-router';
import type { ConnectionUsage, ScriptListItem, SharedEntityReport } from '../api';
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

export function SharedEntityReports({ reports }: { reports?: SharedEntityReport[] }) {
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
