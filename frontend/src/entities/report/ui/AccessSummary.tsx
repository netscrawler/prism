import type { ObjectRights, ReportViewer } from '../../../shared/api';

export function permissions({ view, use, edit }: ObjectRights) {
  return (
    [
      view && 'Просмотр результата',
      use && (view ? 'Запуск' : 'Запуск и свой результат'),
      view && edit && 'Работа с описанием',
    ]
      .filter(Boolean)
      .join(' · ') || 'Нет разрешённых действий'
  );
}

export function AccessSummary({
  report,
}: {
  report: Pick<ReportViewer, 'actions' | 'group_names' | 'groups_partial'>;
}) {
  return (
    <>
      {permissions(report.actions)}
      {report.group_names.length > 0 && <div>Группы — {report.group_names.join(', ')}</div>}
      {report.groups_partial && <div>Часть групп скрыта.</div>}
    </>
  );
}
