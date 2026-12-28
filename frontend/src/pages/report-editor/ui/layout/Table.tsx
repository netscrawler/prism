import { paletteOptions } from './Palette';
import { VisualChoice } from './VisualChoice';
import { ColumnField, columnIssue } from './ColumnField';
import { escapeSegment } from '../reveal';
import { Trash2 } from 'lucide-react';
import { ItemActions } from './ItemActions';
import { useState } from 'react';
import { flushSync } from 'react-dom';
import { Confirm } from '../../../../shared/ui/Confirm';
import { Code } from '../../../../shared/ui/code-editor/Code';
import { Format, formatName } from './Format';
import type { BlockProps } from './fields';
import styles from './Layout.module.css';

type Column = {
  field: string;
  format?: string;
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
};

export function Table(props: BlockProps) {
  const { block, set, defs, dictionaries, readOnly } = props;
  const {
    title,
    columns = [],
    sort = [],
    group_by,
    limit,
    totals = {},
    conditional = [],
  } = block as TableOptions;
  const [rowRule, setRowRule] = useState<number>();
  const [clear, setClear] = useState(false);
  const [field, setField] = useState('');
  const [total, setTotal] = useState('');
  const { colors: swatches, presets } = paletteOptions(dictionaries);
  const colors = swatches.map((c) => c.value);
  const table = defs.block?.oneOf?.find((v) => v.then?.properties?.type?.const === 'table')?.then
    ?.properties;
  const operations = table?.totals?.additionalProperties;
  const functions = (operations && operations.enum) || [];
  const hidden = new Set(props.fieldsByTable.get(String(block.table)));
  for (const column of columns) hidden.delete(column.field);
  const lists = { columns, sort, conditional };
  function add(key: keyof typeof lists, value: object) {
    set([key, lists[key].length], value);
  }
  function fieldInput(label: string, path: (string | number)[], value: string) {
    return <ColumnField editor={props} label={label} path={path} value={value} />;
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
          <VisualChoice
            key={n}
            label={'Цвет ' + (n + 1)}
            name={[...path, 'stops', n].join('/')}
            value={color}
            options={swatches}
            onChange={(value) => set([...path, 'stops', n], value)}
          />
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
              name={[...path, key].join('/')}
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
            name={[...path, 'target'].join('/')}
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
            <button
              name={[...path, 'columns'].join('/')}
              onClick={() => set([...path, 'columns', targets.length], '')}
            >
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
          name={[...path, 'when'].join('/')}
          value={rule.when ?? ''}
          onChange={(v) => set([...path, 'when'], v, true)}
        />
        <VisualChoice
          label="Пресет"
          name={[...path, 'style'].join('/')}
          value={rule.style ?? ''}
          options={[{ value: '', label: 'Нет' }, ...presets]}
          onChange={(value) => set([...path, 'style'], value || undefined)}
        />
        {(['bg', 'fg'] as const).map((key) => (
          <VisualChoice
            key={key}
            label={key === 'bg' ? 'Фон' : 'Цвет текста'}
            name={[...path, key].join('/')}
            value={rule[key] ?? ''}
            options={[{ value: '', label: 'По умолчанию' }, ...swatches]}
            onChange={(value) => set([...path, key], value || undefined)}
          />
        ))}
        {(['bold', 'italic'] as const).map((key) => (
          <label key={key}>
            {key === 'bold' ? 'Жирный' : 'Курсив'}
            <select
              name={[...path, key].join('/')}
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
          name="title"
          value={title ?? ''}
          onChange={(e) => set(['title'], e.target.value || undefined, true)}
        />
      </label>
      <h3>Столбцы</h3>
      {!columns.length ? (
        <p>Все поля в исходном порядке.</p>
      ) : (
        <>
          {hidden.size > 0 && (
            <button
              onClick={() =>
                set(['columns'], [...columns, ...Array.from(hidden, (field) => ({ field }))])
              }
            >
              Показать скрытые поля
            </button>
          )}
          <button onClick={() => setClear(true)}>Сбросить порядок и настройки столбцов</button>
        </>
      )}
      {clear && !readOnly && (
        <Confirm
          title="Сбросить порядок и настройки столбцов?"
          action="Сбросить"
          onCancel={() => setClear(false)}
          onConfirm={() => {
            setClear(false);
            set(['columns'], undefined);
          }}
        >
          Все поля вернутся в исходный порядок. Подписи, форматы и другие настройки столбцов будут
          удалены.
        </Confirm>
      )}
      {columns.map((column, i) => {
        const path = ['columns', i];
        const bar = column.bar ? (column.bar.color ?? 'auto') : '';
        return (
          <details
            key={i}
            name="table-column"
            open={i === 0}
            onToggle={({ currentTarget }) => {
              const summary = currentTarget.querySelector('summary');
              if (currentTarget.open && summary?.matches(':focus')) {
                summary.scrollIntoView({ block: 'nearest' });
              }
            }}
          >
            <summary>
              Столбец {i + 1} · {column.field || 'Выберите поле'} ·{' '}
              {column.format ? formatName(column.format) : 'По типу поля'}
            </summary>
            <ItemActions editor={props} list="columns" index={i} />
            {fieldInput('Поле столбца', [...path, 'field'], column.field)}
            <label>
              Подпись столбца
              <input
                name={[...path, 'title'].join('/')}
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
                name={[...path, 'width'].join('/')}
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
                name={[...path, 'align'].join('/')}
                value={column.align ?? ''}
                onChange={(e) => set([...path, 'align'], e.target.value || undefined)}
              >
                <option value="">По типу</option>
                {options(defs.column?.properties?.align?.enum ?? [], column.align)}
              </select>
            </label>
            <VisualChoice
              label="Мини-бар"
              name={[...path, 'bar', 'color'].join('/')}
              field={[...path, 'bar'].join('/')}
              value={bar}
              options={[
                { value: '', label: 'Нет' },
                { value: 'auto', label: 'Авто · числовое поле' },
                ...swatches,
              ]}
              onChange={(color) =>
                set([...path, 'bar'], !color ? undefined : color === 'auto' ? {} : { color })
              }
            />
            <Format {...props} value={column} path={path} />
          </details>
        );
      })}
      <button
        id="add-columns"
        name="columns"
        onClick={(event) => {
          flushSync(() => add('columns', { field: '' }));
          const section = event.currentTarget.previousElementSibling;
          if (section instanceof HTMLDetailsElement) {
            section.open = true;
            section.querySelector('input')?.focus();
          }
        }}
      >
        Добавить столбец
      </button>
      <h3>Строки и итоги</h3>
      {sort.map(({ field, desc }, i) => (
        <fieldset key={i}>
          <legend>Сортировка {i + 1}</legend>
          <ItemActions editor={props} list="sort" index={i} />
          {fieldInput('Поле сортировки', ['sort', i, 'field'], field)}
          <label>
            Направление
            <select
              name={'sort/' + i + '/desc'}
              value={desc ? 'desc' : 'asc'}
              onChange={(e) => set(['sort', i, 'desc'], e.target.value === 'desc')}
            >
              <option value="asc">По возрастанию</option>
              <option value="desc">По убыванию</option>
            </select>
          </label>
        </fieldset>
      ))}
      <button id="add-sort" name="sort" onClick={() => add('sort', { field: '' })}>
        Добавить сортировку
      </button>
      <label>
        Лимит строк
        <input
          type="number"
          min={0}
          name="limit"
          aria-describedby="limit-note"
          value={limit ?? ''}
          onChange={(e) =>
            set(['limit'], e.target.value ? e.target.valueAsNumber : undefined, true)
          }
        />
      </label>
      <p id="limit-note">
        Лимит ограничивает только показ. Итоги учитывают все доступные строки таблицы или группы.
      </p>
      <ColumnField
        editor={props}
        label="Группировать по"
        path={['group_by']}
        value={group_by}
        optional
      />
      {Object.entries(totals).map(([name, value]) => {
        const issue = columnIssue(props.fieldsByTable.get(String(block.table)), name);
        return (
          <div key={name} className={styles.bar}>
            <span>{name}</span>
            <select
              name={'totals/' + escapeSegment(name)}
              aria-label={'Итог по ' + name}
              aria-invalid={!!issue}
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
            {issue && (
              <span role="alert" className={styles.error}>
                {issue}
              </span>
            )}
          </div>
        );
      })}
      <ColumnField editor={props} label="Поле итога" value={field} optional onChange={setField} />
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
            <ItemActions editor={props} list="conditional" index={i} />
            {scale ? scaleFields(scale, [...path, 'scale']) : ruleFields(rule, path)}
          </details>
        );
      })}
      <div className={styles.bar}>
        <button
          id="add-conditional"
          name="conditional"
          onClick={() => add('conditional', { target: 'row', when: '' })}
        >
          Добавить правило
        </button>
        <button
          disabled={colors.length < 2}
          onClick={() => add('conditional', { scale: { field: '', stops: colors.slice(0, 2) } })}
        >
          Добавить шкалу
        </button>
      </div>
    </>
  );
}
