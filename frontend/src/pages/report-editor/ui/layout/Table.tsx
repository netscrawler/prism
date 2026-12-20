import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { Confirm } from '../../../../shared/ui/Confirm';
import { Code } from '../Code';
import { Format } from './Format';
import type { BlockProps } from './fields';
import styles from './Layout.module.css';

type Column = {
  field: string;
  title?: string;
  width?: number;
  align?: string;
  bar?: { color?: string };
};
type Rule = {
  scale?: { field: string; stops: string[]; min?: number; max?: number };
  when?: string;
  target?: string;
  columns?: string[];
  style?: string;
  bg?: string;
  fg?: string;
  bold?: boolean;
  italic?: boolean;
};
type TableOptions = {
  title?: string;
  columns?: Column[];
  sort?: { field: string; desc?: boolean }[];
  group_by?: string;
  limit?: number;
  totals?: Record<string, string>;
  conditional?: Rule[];
  on_click?: { action: string };
};

const names: Record<string, string> = {
  left: 'По левому краю',
  center: 'По центру',
  right: 'По правому краю',
  sum: 'Сумма',
  avg: 'Среднее',
  min: 'Минимум',
  max: 'Максимум',
  count: 'Количество',
  filter: 'Фильтр',
  open_report: 'Открыть отчёт',
  url: 'Открыть ссылку',
};

export function Table(props: BlockProps) {
  const { block, set, move, defs, dictionaries, readOnly } = props;
  const {
    title,
    columns = [],
    sort = [],
    group_by,
    limit,
    totals = {},
    conditional = [],
    on_click,
  } = block as TableOptions;
  const [rowRule, setRowRule] = useState<number>();
  const [clear, setClear] = useState(false);
  const [field, setField] = useState('');
  const [total, setTotal] = useState('');
  const colors = (dictionaries.palette ?? []).map((c) => c.name);
  const table = defs.block?.oneOf?.find((v) => v.then?.properties?.type?.const === 'table')?.then
    ?.properties;
  const operations = table?.totals?.additionalProperties;
  const functions = (operations && operations.enum) || [];
  const actions = defs.onClick?.oneOf?.map((v) => v.then?.properties?.action?.const);
  const lists = { columns, sort, conditional };
  function add(key: keyof typeof lists, value: object) {
    set([key, lists[key].length], value);
  }
  function controls(key: keyof typeof lists, index: number, name: string) {
    const label = name + ' ' + (index + 1);
    return (
      <div className={styles.bar}>
        <button
          disabled={!index}
          aria-label={label + ' выше'}
          onClick={() => move([key], index, index - 1)}
        >
          <ArrowUp size={15} />
        </button>
        <button
          disabled={index === lists[key].length - 1}
          aria-label={label + ' ниже'}
          onClick={() => move([key], index, index + 1)}
        >
          <ArrowDown size={15} />
        </button>
        <button
          aria-label={
            'Удалить ' + (key === 'sort' ? 'сортировку ' + (index + 1) : label.toLowerCase())
          }
          onClick={() => set([key, index], undefined)}
        >
          <Trash2 size={15} />
        </button>
      </div>
    );
  }
  function fieldInput(label: string, path: (string | number)[], value: string) {
    return (
      <label>
        {label}
        <input
          required
          list="block-fields"
          value={value ?? ''}
          onChange={(event) => set(path, event.target.value, true)}
        />
      </label>
    );
  }
  function options(values: string[], current?: string) {
    return (
      <>
        {current && !values.includes(current) && (
          <option value={current} disabled>
            {current} · недоступно
          </option>
        )}
        {values.map((name) => (
          <option key={name} value={name}>
            {Object.hasOwn(names, name) ? names[name] : name}
          </option>
        ))}
      </>
    );
  }
  function scaleFields(scale: NonNullable<Rule['scale']>, path: (string | number)[]) {
    return (
      <>
        {fieldInput('Поле шкалы', [...path, 'field'], scale.field)}
        {scale.stops.map((color, n) => (
          <label key={n}>
            Цвет {n + 1}
            <select value={color} onChange={(e) => set([...path, 'stops', n], e.target.value)}>
              {options(colors, color)}
            </select>
          </label>
        ))}
        {scale.stops.length === 2 ? (
          <button
            disabled={colors.length < 3}
            onClick={() =>
              set(
                [...path, 'stops', 2],
                colors.find((c) => !scale.stops.includes(c)),
              )
            }
          >
            Добавить третий цвет
          </button>
        ) : (
          <button onClick={() => set([...path, 'stops', 2], undefined)}>Убрать третий цвет</button>
        )}
        {(['min', 'max'] as const).map((key) => (
          <label key={key}>
            {key === 'min' ? 'Минимум' : 'Максимум'}
            <input
              type="number"
              step="any"
              placeholder="По столбцу"
              value={scale[key] ?? ''}
              onChange={(e) =>
                set([...path, key], e.target.value ? e.target.valueAsNumber : undefined, true)
              }
            />
          </label>
        ))}
      </>
    );
  }
  function ruleFields(rule: Rule, path: (string | number)[]) {
    const targets = rule.columns ?? [];
    return (
      <>
        <label>
          Область
          <select
            value={rule.target}
            onChange={(e) => {
              if (e.target.value === 'row' && targets.length) setRowRule(Number(path[1]));
              else set([...path, 'target'], e.target.value);
            }}
          >
            <option value="row">Строка</option>
            <option value="cell">Ячейка</option>
          </select>
        </label>
        {rule.target === 'cell' && (
          <>
            {!targets.length && <p>Выберите хотя бы одно поле.</p>}
            {targets.map((name, j) => (
              <div key={j} className={styles.bar}>
                {fieldInput('Поле ячейки', [...path, 'columns', j], name)}
                <button
                  aria-label={'Удалить поле ' + (j + 1)}
                  onClick={() => set([...path, 'columns', j], undefined)}
                >
                  <Trash2 size={15} />
                </button>
              </div>
            ))}
            <button onClick={() => set([...path, 'columns', targets.length], '')}>
              Добавить поле
            </button>
          </>
        )}
        <Code
          language="cel"
          required
          label="Условие CEL"
          readOnly={readOnly}
          hints={[
            'row',
            'value',
            'rows',
            ...(props.fieldsByTable.get(String(block.table)) ?? []).map(
              (field) => 'row[' + JSON.stringify(field) + ']',
            ),
          ]}
          value={rule.when ?? ''}
          onChange={(v) => set([...path, 'when'], v, true)}
        />
        <label>
          Пресет
          <select
            value={rule.style ?? ''}
            onChange={(e) => set([...path, 'style'], e.target.value || undefined)}
          >
            <option value="">Нет</option>
            {options(Object.keys(dictionaries.style_presets ?? {}), rule.style)}
          </select>
        </label>
        {(['bg', 'fg'] as const).map((key) => (
          <label key={key}>
            {key === 'bg' ? 'Фон' : 'Цвет текста'}
            <select
              value={rule[key] ?? ''}
              onChange={(e) => set([...path, key], e.target.value || undefined)}
            >
              <option value="">По умолчанию</option>
              {options(colors, rule[key])}
            </select>
          </label>
        ))}
        {(['bold', 'italic'] as const).map((key) => (
          <label key={key}>
            {key === 'bold' ? 'Жирный' : 'Курсив'}
            <select
              value={rule[key]?.toString() ?? ''}
              onChange={(e) =>
                set([...path, key], e.target.value ? e.target.value === 'true' : undefined)
              }
            >
              <option value="">По умолчанию</option>
              <option value="true">Да</option>
              <option value="false">Нет</option>
            </select>
          </label>
        ))}
      </>
    );
  }
  return (
    <>
      <label>
        Заголовок таблицы
        <input
          value={title ?? ''}
          onChange={(e) => set(['title'], e.target.value || undefined, true)}
        />
      </label>
      <h3>Столбцы</h3>
      {!columns.length ? (
        <p>Все поля в исходном порядке.</p>
      ) : (
        <button onClick={() => setClear(true)}>Показать все поля</button>
      )}
      {clear && !readOnly && (
        <Confirm
          title="Вернуть все поля?"
          action="Показать все поля"
          onCancel={() => setClear(false)}
          onConfirm={() => {
            setClear(false);
            set(['columns'], undefined);
          }}
        >
          Настройки и порядок столбцов будут удалены.
        </Confirm>
      )}
      {columns.map((column, i) => {
        const path = ['columns', i];
        const bar = column.bar ? (column.bar.color ?? 'auto') : '';
        return (
          <details key={i} open>
            <summary>
              Столбец {i + 1} · {column.field || 'Выберите поле'}
            </summary>
            {controls('columns', i, 'Столбец')}
            {fieldInput('Поле столбца', [...path, 'field'], column.field)}
            <label>
              Подпись столбца
              <input
                value={column.title ?? ''}
                onChange={(e) => set([...path, 'title'], e.target.value || undefined, true)}
              />
            </label>
            <label>
              Относительная ширина
              <input
                type="number"
                step="any"
                min="0"
                value={column.width ?? ''}
                onChange={(e) =>
                  set([...path, 'width'], e.target.value ? e.target.valueAsNumber : undefined, true)
                }
              />
            </label>
            {column.width !== undefined && column.width <= 0 && (
              <p role="alert">Ширина должна быть больше нуля.</p>
            )}
            <label>
              Выравнивание
              <select
                value={column.align ?? ''}
                onChange={(e) => set([...path, 'align'], e.target.value || undefined)}
              >
                <option value="">По типу</option>
                {options(defs.column?.properties?.align?.enum ?? [], column.align)}
              </select>
            </label>
            <label>
              Мини-бар
              <select
                value={bar}
                onChange={(e) => {
                  const color = e.target.value;
                  set([...path, 'bar'], !color ? undefined : color === 'auto' ? {} : { color });
                }}
              >
                <option value="">Нет</option>
                <option value="auto">Авто · числовое поле</option>
                {options(colors, column.bar?.color)}
              </select>
            </label>
            <Format {...props} value={column} path={path} />
          </details>
        );
      })}
      <button onClick={() => add('columns', { field: '' })}>Добавить столбец</button>
      <h3>Строки и итоги</h3>
      {sort.map(({ field, desc }, i) => (
        <fieldset key={i}>
          <legend>Сортировка {i + 1}</legend>
          {controls('sort', i, 'Сортировка')}
          {fieldInput('Поле сортировки', ['sort', i, 'field'], field)}
          <label>
            Направление
            <select
              value={desc ? 'desc' : 'asc'}
              onChange={(e) => set(['sort', i, 'desc'], e.target.value === 'desc')}
            >
              <option value="asc">По возрастанию</option>
              <option value="desc">По убыванию</option>
            </select>
          </label>
        </fieldset>
      ))}
      <button onClick={() => add('sort', { field: '' })}>Добавить сортировку</button>
      <label>
        Лимит строк
        <input
          type="number"
          min={0}
          value={limit ?? ''}
          onChange={(e) =>
            set(['limit'], e.target.value ? e.target.valueAsNumber : undefined, true)
          }
        />
      </label>
      <label>
        Группировать по
        <input
          list="block-fields"
          value={group_by ?? ''}
          onChange={(e) => set(['group_by'], e.target.value || undefined, true)}
        />
      </label>
      {Object.entries(totals).map(([name, value]) => (
        <div key={name} className={styles.bar}>
          <span>{name}</span>
          <select
            aria-label={'Итог по ' + name}
            value={value}
            onChange={(e) => set(['totals', name], e.target.value)}
          >
            {options(functions, value)}
          </select>
          <button
            aria-label={'Удалить итог по ' + name}
            onClick={() => set(['totals', name], undefined)}
          >
            <Trash2 size={15} />
          </button>
        </div>
      ))}
      <label>
        Поле итога
        <input list="block-fields" value={field} onChange={(e) => setField(e.target.value)} />
      </label>
      {Object.hasOwn(totals, field) && <p>Итог для этого поля уже добавлен.</p>}
      <label>
        Функция итога
        <select value={total || functions[0]} onChange={(e) => setTotal(e.target.value)}>
          {options(functions)}
        </select>
      </label>
      <button
        disabled={!field.trim() || Object.hasOwn(totals, field) || !functions.length}
        onClick={() => {
          set(['totals', field], total || functions[0]);
          setField('');
        }}
      >
        Добавить итог
      </button>
      <h3>Условное оформление</h3>
      {rowRule !== undefined && !readOnly && (
        <Confirm
          title="Применить правило ко всей строке?"
          action="Применить к строке"
          onCancel={() => setRowRule(undefined)}
          onConfirm={() => {
            props.patch(['conditional', rowRule], { target: 'row', columns: undefined });
            setRowRule(undefined);
          }}
        >
          Список полей правила будет удалён. Условие и оформление сохранятся.
        </Confirm>
      )}
      <p>
        Правило ячейки сильнее правила строки. При равном приоритете действует последнее совпадение.
      </p>
      {conditional.map((rule, i) => {
        const path = ['conditional', i];
        const { scale } = rule;
        return (
          <details key={i} open>
            <summary>
              Правило {i + 1} · {scale ? 'Шкала' : rule.target === 'cell' ? 'Ячейка' : 'Строка'}
            </summary>
            {controls('conditional', i, 'Правило')}
            {scale ? scaleFields(scale, [...path, 'scale']) : ruleFields(rule, path)}
          </details>
        );
      })}
      <div className={styles.bar}>
        <button onClick={() => add('conditional', { target: 'row', when: '' })}>
          Добавить правило
        </button>
        <button
          disabled={colors.length < 2}
          onClick={() => add('conditional', { scale: { field: '', stops: colors.slice(0, 2) } })}
        >
          Добавить шкалу
        </button>
      </div>
      <h3>Действие по клику</h3>
      <p>
        Сейчас — {on_click?.action ?? 'без действия'}. Можно назначить одно действие или оставить
        таблицу без действия.
      </p>
      {actions?.map(
        (id) =>
          typeof id === 'string' && (
            <span key={id}>
              {Object.hasOwn(names, id) && names[id] + ' · '}
              <code>{id}</code>
            </span>
          ),
      )}
    </>
  );
}
