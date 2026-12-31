import type { ReportRunAccepted } from '../../../shared/api';

export function acceptedRun(data: ReportRunAccepted | undefined): ReportRunAccepted {
  if (
    typeof data?.run_id !== 'string' ||
    !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(data.run_id) ||
    data.status_url !== '/api/v1/runs/' + data.run_id
  )
    throw Object.assign(
      new Error('Не удалось проверить адрес запуска. Проверьте журнал перед новой отправкой.'),
      { canRetry: false },
    );
  return { run_id: data.run_id, status_url: data.status_url };
}
