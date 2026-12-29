import { useState } from 'react';
import { Trash2 } from 'lucide-react';
import type { DashboardAction } from '../../../shared/api';
import type { Definition, Panel } from '../model/grid';
import css from './Grid.module.css';

const names = {
  details: 'Показать детали',
  filter: 'Применить фильтр',
  tab: 'Перейти на вкладку',
  dashboard: 'Открыть дашборд',
  report: 'Открыть отчёт',
  url: 'Открыть ссылку',
  explore: 'Исследовать данные',
};

type Props = {
  panel: Panel;
  definition: Definition;
  set: (actions: DashboardAction[]) => void;
};

export function PanelActions({ panel, definition, set }: Props) {
  const { visualization: view, actions = [] } = panel;
  const table = !view || ['table', 'pivot', 'conditional_table'].includes(view.kind);
  const fields =
    view && 'series' in view
      ? view.series.map((s) => s.field)
      : view && (view.kind === 'line' || view.kind === 'pie' || view.kind === 'doughnut')
        ? [view.y]
        : [];
  if (!table && !fields.length && !actions.length) return null;
  const scopes = ['', ...new Set(fields.filter(Boolean))];
  const taken = (value: string) => actions.some((a) => (a.series ?? '') === value);
  const free = scopes.find((s) => !taken(s));
  const { tabs = [], variables = [] } = definition;

  return (
    <>
      <h3>Действия по клику</h3>
      {actions.map((action, i) => {
        const { column, series, kind, params, target } = action;
        function change(next: DashboardAction) {
          set(actions.map((a, j) => (i === j ? next : a)));
        }
        const remote = kind === 'dashboard' || kind === 'report';
        const remove = (
          <button
            aria-label={'Удалить действие ' + (i + 1)}
            onClick={() => set(actions.filter((_, j) => j !== i))}
          >
            <Trash2 size={15} aria-hidden />
          </button>
        );
        if (table !== (column !== undefined) || (!table && !fields.length))
          return (
            <div key={i} className={css.series}>
              <p role="alert">{names[kind]} — верните прежний вид панели или удалите действие.</p>
              {remove}
            </div>
          );
        return (
          <div key={i} className={css.action}>
            <div className={css.series}>
              <label>
                Действие {i + 1}
                <select
                  aria-label={'Действие ' + (i + 1)}
                  value={kind}
                  onChange={(e) => {
                    const kind = e.target.value as DashboardAction['kind'];
                    const next: DashboardAction = { kind, series, column };
                    if (kind === 'tab') next.target = tabs[0]?.id;
                    if (kind === 'filter') next.params = { [variables[0]!.id]: column ?? 'x' };
                    if (kind === 'report' || kind === 'dashboard')
                      next.params = { '': column ?? 'x' };
                    change(next);
                  }}
                >
                  {Object.entries(names).map(([key, title]) => (
                    <option
                      key={key}
                      value={key}
                      disabled={
                        (key === 'tab' && !tabs.length) || (key === 'filter' && !variables.length)
                      }
                    >
                      {title}
                    </option>
                  ))}
                </select>
              </label>
              {remove}
            </div>
            {table ? (
              <>
                <label>
                  Столбец таблицы
                  <input
                    required
                    value={column}
                    onChange={(e) => change({ ...action, column: e.target.value })}
                  />
                </label>
                {actions.some((a, j) => j !== i && a.column === column) && (
                  <span role="alert">Для столбца уже задано действие.</span>
                )}
              </>
            ) : (
              <label>
                Область клика
                <select
                  aria-label="Область клика"
                  value={series ?? ''}
                  onChange={(e) => change({ ...action, series: e.target.value || undefined })}
                >
                  {series && !fields.includes(series) && (
                    <option disabled value={series}>
                      Нет серии · {series}
                    </option>
                  )}
                  {scopes.map((s) => (
                    <option key={s} value={s} disabled={s !== (series ?? '') && taken(s)}>
                      {s ? 'Серия · ' + s : 'Весь график'}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {kind === 'tab' && (
              <label>
                Вкладка
                <select
                  aria-label="Вкладка"
                  value={target}
                  onChange={(e) => change({ ...action, target: e.target.value })}
                >
                  {tabs.map(({ id }) => (
                    <option key={id}>{id}</option>
                  ))}
                </select>
              </label>
            )}
            {kind === 'url' && (
              <label>
                Адрес ссылки
                <input
                  type="url"
                  required
                  placeholder="https://"
                  value={action.url ?? ''}
                  onChange={(e) => change({ ...action, url: e.target.value })}
                />
              </label>
            )}
            {kind === 'explore' && (
              <small>В кабинете откроется таблица панели с текущими фильтрами и повтором.</small>
            )}
            {remote && (
              <label>
                {kind === 'dashboard' ? 'ID дашборда' : 'ID отчёта'}
                <input
                  required
                  placeholder="UUID"
                  value={target ?? ''}
                  onChange={(e) => change({ ...action, target: e.target.value })}
                />
              </label>
            )}
            {params && (
              <Parameters
                action={action}
                params={params}
                variables={variables}
                set={(params) => change({ ...action, params })}
              />
            )}
          </div>
        );
      })}
      {(table || fields.length > 0) && (
        <button
          disabled={table ? actions.some((a) => !a.column) : free === undefined}
          onClick={() =>
            set([
              ...actions,
              table
                ? { kind: 'details', column: '' }
                : { kind: 'details', series: free || undefined },
            ])
          }
        >
          Добавить действие
        </button>
      )}
    </>
  );
}

type Mapping = NonNullable<DashboardAction['params']>;

function Parameters({
  action: { kind, column },
  params,
  variables,
  set,
}: {
  action: DashboardAction;
  params: Mapping;
  variables: NonNullable<Definition['variables']>;
  set: (params: Mapping) => void;
}) {
  const entries = Object.entries(params);
  const [conflict, setConflict] = useState<{ index: number; name: string }>();
  return (
    <>
      {entries.map(([key, field], j) => {
        function pair(name: string, value = field) {
          if (name !== key && Object.hasOwn(params, name)) {
            setConflict({ index: j, name });
            return;
          }
          setConflict(undefined);
          set(Object.fromEntries(entries.map((item, k) => (k === j ? [name, value] : item))));
        }
        return (
          <div className={css.series} key={j}>
            {kind === 'filter' ? (
              <label>
                Фильтр
                <select aria-label="Фильтр" value={key} onChange={(e) => pair(e.target.value)}>
                  {variables.map(({ id }) => (
                    <option key={id}>{id}</option>
                  ))}
                </select>
              </label>
            ) : (
              <label>
                Имя параметра
                <input
                  required
                  value={conflict?.index === j ? conflict.name : key}
                  onChange={(e) => pair(e.target.value)}
                  onBlur={() => setConflict(undefined)}
                />
              </label>
            )}
            {column !== undefined ? (
              <label>
                Поле строки
                <input required value={field} onChange={(e) => pair(key, e.target.value)} />
              </label>
            ) : (
              <label>
                Поле точки
                <select
                  aria-label="Поле точки"
                  value={field}
                  onChange={(e) => pair(key, e.target.value)}
                >
                  <option value="x">Категория</option>
                  <option value="y">Значение</option>
                </select>
              </label>
            )}
            {entries.length > 1 && (
              <button
                aria-label={'Удалить параметр ' + (j + 1)}
                onClick={() => set(Object.fromEntries(entries.filter((_, k) => k !== j)))}
              >
                <Trash2 size={15} aria-hidden />
              </button>
            )}
          </div>
        );
      })}
      {conflict && <span role="alert">Это имя параметра уже используется.</span>}
      {kind !== 'filter' && (
        <button
          disabled={Object.hasOwn(params, '')}
          onClick={() => set({ ...params, '': column ?? 'x' })}
        >
          Добавить параметр
        </button>
      )}
    </>
  );
}
