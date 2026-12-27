import { runDate } from '../../../entities/run';
import type { Cron } from '../../../shared/api';

type Props = { zone: string; runs?: Cron['next_runs']; saved?: Cron; error?: string };

export function NextRuns({ runs, zone, saved, error }: Props) {
  if (!runs)
    return error ? (
      <p role="alert">Не удалось рассчитать даты. {error}</p>
    ) : (
      <p role="status">Рассчитываем ближайшие срабатывания…</p>
    );
  return (
    <>
      <h3>Ближайшие срабатывания</h3>
      <p>
        {zone} ·{' '}
        {!saved
          ? 'Предпросмотр черновика'
          : saved.enabled
            ? 'По сохранённому расписанию'
            : 'Расписание выключено. Предпросмотр'}
      </p>
      {runs.length ? (
        <ul>
          {runs.map((instant) => (
            <li key={instant}>
              <time dateTime={instant}>
                {runDate(instant, zone)}
                <br />
                UTC · {runDate(instant, 'UTC')}
              </time>
            </li>
          ))}
        </ul>
      ) : (
        <p>Нет ближайших срабатываний.</p>
      )}
    </>
  );
}
