import { useState } from 'react';
import type { DashboardVariable as Variable } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import styles from '../../../shared/ui/Resource.module.css';
import type { Definition } from '../model/grid';
import { panelNames } from '../model/filters';
import { variableTargets, type createVariableEditor } from '../model/variableScope';
import { outputs } from '../model/serialize';
import grid from './Grid.module.css';
import css from './Variables.module.css';

const types = {
  single: 'Одиночный выбор',
  multi: 'Множественный выбор',
  text: 'Текст',
  number: 'Число',
  range: 'Числовой диапазон',
  date: 'Дата',
  period: 'Период',
  toggle: 'Переключатель',
};
const scopes = { dashboard: 'Дашборд', tab: 'Вкладка', group: 'Группа', panel: 'Панель' };
const staticList = { source: undefined, option_column: undefined, depends_on: undefined };
type Props = {
  edit: ReturnType<typeof createVariableEditor>['edit'];
  definition: Definition;
  change: (next: Definition) => void;
};

export function Variables({ definition, change, edit }: Props) {
  const { variables = [], panels } = definition;
  const [index, select] = useState(0);
  const [removing, remove] = useState(false);
  const v = variables[index] ?? variables[0];
  const targets = variableTargets(definition);
  const panelName = panelNames(panels.map(({ id, title }) => [id, title]));
  function add() {
    let i = 1;
    while (variables.some((item) => item.id === 'filter_' + i)) i++;
    select(variables.length);
    change({
      ...definition,
      variables: [
        ...variables,
        { id: 'filter_' + i, scope: 'dashboard', type: 'text', column: '' },
      ],
    });
  }
  function update(patch: Partial<Variable>) {
    change({
      ...definition,
      variables: variables.map((item) => (item === v ? edit(item, patch, targets) : item)),
    });
  }
  const header = (
    <div className={grid.pages}>
      {variables.map((item, i) => (
        <button key={i} aria-pressed={item === v} onClick={() => select(i)}>
          {item.id || 'Без ID'}
        </button>
      ))}
      <button onClick={add}>Добавить переменную</button>
    </div>
  );
  if (!v)
    return (
      <>
        {header}
        <p>Добавьте переменную, чтобы фильтровать данные панелей.</p>
      </>
    );
  const duplicate = variables.some((item) => item !== v && item.id === v.id);
  const used =
    !duplicate &&
    (variables.some((item) => Object.hasOwn(item.depends_on ?? {}, v.id)) ||
      panels.some(
        (panel) =>
          panel.repeat === v.id ||
          panel.actions?.some((a) => a.kind === 'filter' && Object.hasOwn(a.params ?? {}, v.id)),
      ) ||
      targets.group.some((group) => group.repeat === v.id));
  const affected = targets[v.scope].find(({ id }) => id === v.target)?.panels ?? [];
  const exclude = v.exclude ?? [];
  const included = affected.filter((id) => !exclude.includes(id)).map(panelName);
  return (
    <>
      {header}
      <div className={styles.filters}>
        <label>
          ID переменной
          <input
            required
            readOnly={used}
            value={v.id}
            onChange={(e) => update({ id: e.target.value })}
          />
        </label>
        <label>
          Тип
          <select
            aria-label="Тип"
            value={v.type}
            onChange={(e) => {
              const type = e.target.value as Variable['type'];
              if (type === 'single' || type === 'multi')
                update({ type, options: v.source ? undefined : (v.options ?? ['']) });
              else update({ type, ...staticList, options: undefined });
            }}
          >
            {Object.entries(types).map(([id, title]) => (
              <option key={id} value={id}>
                {title}
              </option>
            ))}
          </select>
        </label>
        <label>
          Колонка фильтра
          <input required value={v.column} onChange={(e) => update({ column: e.target.value })} />
        </label>
        <label>
          Область действия
          <select
            aria-label="Область действия"
            value={v.scope}
            onChange={(e) => {
              const scope = e.target.value as Variable['scope'];
              update({ scope });
            }}
          >
            {Object.entries(scopes).map(([id, title]) => (
              <option
                key={id}
                value={id}
                disabled={id !== 'dashboard' && !targets[id as Variable['scope']].length}
              >
                {title}
              </option>
            ))}
          </select>
        </label>
        {v.scope !== 'dashboard' && (
          <label>
            {scopes[v.scope]}
            <select
              aria-label={scopes[v.scope]}
              value={v.target}
              onChange={(e) => update({ scope: v.scope, target: e.target.value })}
            >
              {targets[v.scope].map(({ id }) => (
                <option key={id}>{id}</option>
              ))}
            </select>
          </label>
        )}
      </div>
      {duplicate ? (
        <p role="alert">ID уже занят.</p>
      ) : (
        !/^[a-z0-9_]{1,64}$/.test(v.id) && (
          <p role="alert">Для ID используйте до 64 символов a–z, 0–9 и _.</p>
        )
      )}
      <p role="status" className={css.coverage}>
        {included.length
          ? 'В области фильтра · ' + included.join(', ')
          : 'Фильтр не действует ни на одну панель'}
      </p>
      {!!affected.length && (
        <div className={css.exclusions}>
          {affected.map((id) => (
            <label key={id}>
              <input
                type="checkbox"
                checked={exclude.includes(id)}
                onChange={(e) =>
                  update({
                    exclude: e.target.checked
                      ? [...exclude, id]
                      : exclude.filter((key) => key !== id),
                  })
                }
              />
              Исключить {panelName(id)}
            </label>
          ))}
        </div>
      )}
      {(v.type === 'single' || v.type === 'multi') && (
        <Choices variable={v} definition={definition} update={update} />
      )}
      {used ? (
        <p>Чтобы изменить ID или удалить переменную, снимите зависимости от неё.</p>
      ) : (
        <button className={styles.delete} onClick={() => remove(true)}>
          Удалить переменную
        </button>
      )}
      {removing && (
        <Confirm
          title="Удалить переменную?"
          action="Удалить переменную"
          onCancel={() => remove(false)}
          onConfirm={() => {
            remove(false);
            select(0);
            change({ ...definition, variables: variables.filter((item) => item !== v) });
          }}
        >
          <p>Фильтр {v.id} будет удалён из черновика.</p>
        </Confirm>
      )}
    </>
  );
}

function Choices({
  variable: v,
  definition,
  update,
}: {
  variable: Variable;
  definition: Definition;
  update: (patch: Partial<Variable>) => void;
}) {
  const tables = outputs(definition.nodes);
  const selected = tables.findIndex((t) => t.node === v.source?.node && t.table === v.source.table);
  const parents = definition.variables?.filter((item) => item !== v && item.id) ?? [];
  const dependencies = v.depends_on ?? {};
  return (
    <>
      <div className={styles.filters}>
        <label>
          Варианты
          <select
            aria-label="Варианты"
            value={v.source ? String(selected) : ''}
            onChange={(e) => {
              const table = tables[Number(e.target.value)];
              update(
                e.target.value && table
                  ? {
                      source: { scope: 'shared', ...table },
                      options: undefined,
                      option_column: v.option_column ?? v.column,
                    }
                  : { ...staticList, options: [''] },
              );
            }}
          >
            <option value="">Статический список</option>
            {v.source && selected === -1 && (
              <option value="-1" disabled>
                Нет выхода {v.source.node} · {v.source.table}
              </option>
            )}
            {tables.map(({ node, table }, i) => (
              <option key={i} value={i}>
                {node} · {table}
              </option>
            ))}
          </select>
        </label>
        {v.source ? (
          <label>
            Колонка вариантов
            <input
              required
              value={v.option_column ?? ''}
              onChange={(e) => update({ option_column: e.target.value })}
            />
          </label>
        ) : (
          <label>
            По одному значению в строке
            <textarea
              className={css.options}
              required
              rows={3}
              value={v.options?.join('\n') ?? ''}
              onChange={(e) => update({ options: e.target.value.split('\n') })}
            />
          </label>
        )}
      </div>
      {v.source && selected === -1 && <p role="alert">Выберите доступную таблицу общего графа.</p>}
      {v.source && !!parents.length && (
        <>
          <h3>Зависимости списка</h3>
          <div className={styles.filters}>
            {parents.map(({ id }, i) => (
              <label key={i}>
                Колонка для {id}
                <input
                  placeholder="Без зависимости"
                  value={Object.hasOwn(dependencies, id) ? (dependencies[id] ?? '') : ''}
                  onChange={(e) => {
                    const next = { ...dependencies, [id]: e.target.value };
                    if (!e.target.value) delete next[id];
                    update({ depends_on: Object.keys(next).length ? next : undefined });
                  }}
                />
              </label>
            ))}
          </div>
        </>
      )}
    </>
  );
}
