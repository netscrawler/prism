import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { linkTo } from '../../../shared/routes';
import form from '../../../shared/ui/ResourceForm.module.css';
import { panelOptions } from '../api/options';
import type { Panel } from '../model/form';

export function PanelFields({
  dashboard,
  panel,
  writable,
  change,
}: {
  dashboard: string;
  panel: Panel;
  writable: boolean;
  change: (value: Panel) => void;
}) {
  const { version, state, clearFailure } = useSessionState();
  const path = state.failure?.path;
  const denied = path === '/api/v1/crons' || path === '/api/v1/dashboards/' + dashboard + '/view';
  const { data, error, refetch, isFetching } = useSourceQuery(
    ['alert-panel', version, dashboard, panel.id],
    state.status === 'authenticated' && !denied,
    (signal) => panelOptions(dashboard, panel.id, signal),
  );
  const options = denied ? undefined : data;
  const { columns = [], schedules = [] } = options ?? {};
  return (
    <fieldset disabled={!writable} id="rule-scope" tabIndex={-1} aria-describedby="error-scope">
      <legend>Панель дашборда</legend>
      <Link
        to={
          linkTo('/dashboards/:id', { id: dashboard }) +
          '?' +
          new URLSearchParams({ panel: panel.id })
        }
      >
        {options?.title ?? panel.id}
      </Link>
      {isFetching && <p role="status">Загружаем колонки и расписания…</p>}
      {(error || denied) && (
        <div role="alert">
          {error?.message ?? 'Нет доступа к панели или расписаниям.'}{' '}
          <button type="button" onClick={() => (denied ? clearFailure(path) : void refetch())}>
            Повторить загрузку
          </button>
        </div>
      )}
      <div className={form.row}>
        <label>
          Колонка *
          <select
            required
            value={panel.column}
            onChange={(e) => change({ ...panel, column: e.target.value })}
          >
            <option value="">Выберите колонку</option>
            {panel.column && !columns.includes(panel.column) && (
              <option disabled value={panel.column}>
                {panel.column}
              </option>
            )}
            {columns.map((column) => (
              <option key={column}>{column}</option>
            ))}
          </select>
        </label>
        <label>
          Условие *
          <select
            value={panel.operator}
            onChange={(e) => change({ ...panel, operator: e.target.value === 'gt' ? 'gt' : 'lt' })}
          >
            <option value="gt">Выше</option>
            <option value="lt">Ниже</option>
          </select>
        </label>
        <label>
          Порог *
          <input
            required
            type="number"
            step="any"
            value={panel.threshold}
            onChange={(e) => change({ ...panel, threshold: e.target.value })}
          />
        </label>
      </div>
      {options && !columns.length && <p role="status">В панели нет числовых колонок.</p>}
      <div className={form.row}>
        <label>
          Длительность, мин *
          <input
            required
            type="number"
            min={0}
            max={525600}
            value={panel.duration_minutes}
            onChange={(e) => change({ ...panel, duration_minutes: e.target.value })}
          />
        </label>
        <label>
          Расписание проверки *
          <select
            required
            value={panel.cron_id}
            onChange={(e) => change({ ...panel, cron_id: e.target.value })}
          >
            <option value="">Выберите расписание</option>
            {panel.cron_id && !schedules.some((row) => row.id === panel.cron_id) && (
              <option disabled value={panel.cron_id}>
                {options ? 'Недоступное расписание' : 'Сохранённое расписание'}
              </option>
            )}
            {schedules.map((row) => (
              <option key={row.id} value={row.id}>
                {row.name}
              </option>
            ))}
          </select>
        </label>
      </div>
      {options && !schedules.length && (
        <p role="status">
          Нет доступных включённых расписаний. <Link to="/crons">К расписаниям</Link>
        </p>
      )}
    </fieldset>
  );
}
