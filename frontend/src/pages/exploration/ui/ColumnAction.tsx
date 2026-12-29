import { useState } from 'react';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import type { Step, ColumnStep } from '../model/columns';
import css from './Result.module.css';

export const labels = {
  asc: 'По возрастанию',
  desc: 'По убыванию',
  contains: 'Содержит',
  hide: 'Скрыть',
  pin: 'Закрепить',
  unpin: 'Открепить',
  rename: 'Переименовать',
  cast: 'Изменить тип',
  split: 'Разделить',
  replace: 'Заменить',
  trim: 'Убрать пробелы по краям',
  calculate: 'Вычислить',
  group: 'Группировать',
  aggregate: 'Агрегировать',
  unique: 'Уникальные значения',
  keep: 'равно',
  exclude: 'не равно',
};

type Props = {
  columns: Table['columns'];
  pinned: boolean;
  initial: Step;
  editing: boolean;
  last: boolean;
  apply: (step?: Step) => void;
  close: () => void;
};

function show(node: HTMLDialogElement | null) {
  node?.showModal();
}

export function ColumnAction({ columns, pinned, initial, editing, last, apply, close }: Props) {
  const { column } = initial;
  const field = columns[column]!;
  const [op, setOp] = useState(initial.op);
  const [error, setError] = useState('');
  const exact = op === 'keep' || op === 'exclude';
  const options = Object.keys(labels).filter((key) => {
    if (exact) return key === 'keep' || key === 'exclude';
    if (editing && !last)
      return key === op || (['asc', 'desc'].includes(op) && ['asc', 'desc'].includes(key));
    if (key === 'pin' || key === 'unpin') return key === (pinned && column === 0 ? 'unpin' : 'pin');
    if (key === 'hide') return columns.length > 1;
    return key !== 'keep' && key !== 'exclude';
  });
  const defaults: Partial<ColumnStep> = 'value' in initial ? {} : initial;
  function save(step?: Step) {
    try {
      apply(step);
    } catch (e) {
      setError((e as Error).message);
    }
  }
  function submit(form: HTMLFormElement) {
    const data = new FormData(form);
    const arg = String(data.get('arg') ?? '');
    if (op === 'contains') return save({ column, op, value: arg });
    if (op === 'keep' || op === 'exclude') {
      if ('value' in initial) save({ column, op, value: initial.value });
      return;
    }
    const step: ColumnStep = { column, op };
    if (data.has('arg')) step.arg = arg;
    if (op === 'replace') step.replacement = String(data.get('replacement'));
    if (op === 'calculate') step.operator = data.get('operator') as ColumnStep['operator'];
    if (op === 'group') step.metric = Number(data.get('metric'));
    if (op === 'group' || op === 'aggregate') step.fn = data.get('fn') as ColumnStep['fn'];
    save(step);
  }
  return (
    <dialog className={css.card} ref={show} aria-label="Действия с колонкой" onClose={close}>
      <strong>
        {field.name} · {field.type}
      </strong>
      <form
        className={css.action}
        onSubmit={(e) => {
          e.preventDefault();
          submit(e.currentTarget);
        }}
      >
        <label>
          {exact ? 'Условие' : 'Действие'}
          <select
            value={op}
            onChange={(e) => {
              setOp(e.target.value as Step['op']);
              setError('');
            }}
          >
            {options.map((key) => (
              <option key={key} value={key}>
                {labels[key as Step['op']]}
              </option>
            ))}
          </select>
        </label>
        {exact && 'value' in initial && (
          <span>{initial.value === null ? 'NULL' : JSON.stringify(initial.value)}</span>
        )}
        {op === 'contains' && (
          <label>
            Фрагмент
            <input
              name="arg"
              required
              defaultValue={initial.op === 'contains' ? String(initial.value) : ''}
            />
          </label>
        )}
        {op === 'rename' && (
          <label>
            Новое имя
            <input name="arg" required defaultValue={defaults.arg ?? field.name} />
          </label>
        )}
        {op === 'cast' && (
          <label>
            Тип данных
            <select name="arg" defaultValue={defaults.arg ?? 'number'}>
              <option value="number">Число</option>
              <option value="integer">Целое</option>
              <option value="string">Текст</option>
            </select>
          </label>
        )}
        {op === 'split' && (
          <label>
            Разделить по первому вхождению
            <input name="arg" required defaultValue={defaults.arg} />
          </label>
        )}
        {op === 'replace' && (
          <>
            <label>
              Найти
              <input name="arg" required defaultValue={defaults.arg} />
            </label>
            <label>
              Заменить на
              <input name="replacement" defaultValue={defaults.replacement} />
            </label>
          </>
        )}
        {op === 'calculate' && (
          <>
            <label>
              Операция
              <select name="operator" defaultValue={defaults.operator}>
                <option value="+">Прибавить</option>
                <option value="-">Вычесть</option>
                <option value="*">Умножить на</option>
                <option value="/">Разделить на</option>
              </select>
            </label>
            <label>
              Число
              <input name="arg" required type="number" step="any" defaultValue={defaults.arg} />
            </label>
          </>
        )}
        {op === 'group' && (
          <label>
            Показатель
            <select name="metric" defaultValue={defaults.metric ?? column}>
              {columns.map(({ name }, i) => (
                <option key={i} value={i}>
                  {name}
                </option>
              ))}
            </select>
          </label>
        )}
        {(op === 'group' || op === 'aggregate') && (
          <label>
            Агрегат
            <select name="fn" defaultValue={defaults.fn}>
              <option value="count">Количество строк</option>
              <option value="sum">Сумма</option>
              <option value="avg">Среднее</option>
              <option value="min">Минимум</option>
              <option value="max">Максимум</option>
            </select>
          </label>
        )}
        {error && <span role="alert">{error}</span>}
        <div className={css.tools}>
          <button>Применить</button>
          {editing &&
            (last ||
              !['pin', 'split', 'calculate', 'group', 'aggregate', 'unique'].includes(
                initial.op,
              )) && (
              <button type="button" onClick={() => save()}>
                {initial.op === 'hide'
                  ? 'Показать колонку'
                  : 'value' in initial
                    ? 'Удалить фильтр'
                    : 'Удалить шаг'}
              </button>
            )}
          <button type="button" onClick={close}>
            Отмена
          </button>
        </div>
      </form>
    </dialog>
  );
}
