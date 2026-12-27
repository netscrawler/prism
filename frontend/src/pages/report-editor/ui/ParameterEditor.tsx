import { orderActions, removeAction } from './listActions';
import { findNodeAtLocation as at, type JSONPath, type Node } from 'jsonc-parser';
import { kinds, parameters, value } from '../model/parameters';
import type { GraphNode } from '../model/graph';
import styles from './Editor.module.css';

type Props = {
  text: string;
  nodes: GraphNode[];
  onCommit: (text: string, group?: string) => void;
};

export function ParameterEditor({ text, nodes, onCommit }: Props) {
  const model = parameters(text);
  return (
    <>
      {model.items.map((item, index) => (
        <Declaration key={index} {...{ model, item, index, nodes, onCommit }} />
      ))}
      <button id="add-parameters" type="button" onClick={() => onCommit(model.add())}>
        Добавить параметр
      </button>
    </>
  );
}

type RowProps = Omit<Props, 'text'> & {
  model: ReturnType<typeof parameters>;
  item: Node;
  index: number;
};

function Declaration({ model, item, index, nodes, onCommit }: RowProps) {
  const { name, type, errors, dependencies, fallback, ordered, enumerable, options } =
    model.declaration(item);
  const base = '/parameters/' + index + '/';
  function set(key: string, next: unknown, group = false) {
    onCommit(model.set(index, [key], next), group ? base + key : undefined);
  }
  function input(key: string, label: string, optional = false) {
    return (
      <label>
        {label}
        <input
          name={base + key}
          value={value(item, [key])}
          onChange={(e) => set(key, optional && !e.target.value ? undefined : e.target.value, true)}
        />
      </label>
    );
  }
  function scalar(path: JSONPath, label: string, node?: Node) {
    const pointer = base + path.join('/');
    return (
      <label>
        {label}
        <input
          name={pointer}
          disabled={path[0] === 'enum' && !enumerable}
          value={node ? model.display(node) : ''}
          onChange={(e) => {
            const v = e.target.value;
            if (!v && ['minimum', 'maximum'].includes(String(path[0])))
              set(String(path[0]), undefined, true);
            else onCommit(model.scalar(index, path, type, v), pointer);
          }}
        />
      </label>
    );
  }
  const order = orderActions('parameters', index, model.items.length, (delta) =>
    onCommit(model.move(index, index + delta)),
  );
  const source = at(item, ['options_from']);
  const initial = type === 'boolean' ? false : type === 'integer' || type === 'number' ? 0 : '';
  return (
    <fieldset>
      <legend>Параметр {index + 1}</legend>
      {dependencies && (
        <p>
          Фильтр по клику на блоке {dependencies.join(', ')}. При смене имени или удалении обновите
          фильтр.
        </p>
      )}
      <div className={styles.row}>
        {input('name', 'Имя параметра')}
        {input('title', 'Подпись', true)}
        {input('description', 'Описание', true)}
        <label>
          Тип параметра
          <select name={base + 'type'} value={type} onChange={(e) => set('type', e.target.value)}>
            {!Object.hasOwn(kinds, type) && <option value={type}>{type || 'Выберите тип'}</option>}
            {Object.entries(kinds).map(([v, label]) => (
              <option key={v} value={v}>
                {label}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className={styles.row}>
        <label>
          <input
            type="checkbox"
            name={base + 'required'}
            checked={!!at(item, ['required'])?.value}
            onChange={(e) => set('required', e.target.checked)}
          />
          Обязательный
        </label>
        <label>
          <input
            type="checkbox"
            checked={!!fallback}
            onChange={(e) => set('default', e.target.checked ? initial : undefined)}
          />
          Задать умолчание
        </label>
        {fallback &&
          (type === 'boolean' ? (
            <label>
              Умолчание
              <select
                name={base + 'default'}
                value={fallback.type === 'boolean' ? model.display(fallback) : ''}
                onChange={(e) => set('default', e.target.value === 'true')}
              >
                {fallback.type !== 'boolean' && (
                  <option value="">{model.display(fallback) || 'Выберите значение'}</option>
                )}
                <option value="false">Нет</option>
                <option value="true">Да</option>
              </select>
            </label>
          ) : (
            scalar(['default'], 'Умолчание', fallback)
          ))}
      </div>
      {type === 'date' && <small>ГГГГ-ММ-ДД</small>}
      {type === 'datetime' && <small>Например, 2026-01-01T10:00:00+03:00</small>}
      <div className={styles.row}>
        {(['minimum', 'maximum'] as const).map((key) => {
          const bound = at(item, [key]);
          return (
            (ordered || bound) && (
              <div key={key}>
                {scalar([key], key === 'minimum' ? 'Минимум' : 'Максимум', bound)}
              </div>
            )
          );
        })}
        {(type === 'string' || at(item, ['pattern'])) && (
          <>
            {input('pattern', 'Шаблон RE2', true)}
            <small>Выражение проверит сервер.</small>
          </>
        )}
        <label>
          Источник вариантов
          <select
            name={base + (options && !source ? 'enum' : 'options_from')}
            value={options && source ? 'conflict' : options ? 'enum' : source ? 'node' : 'none'}
            onChange={(e) => onCommit(model.changeSource(index, e.target.value, initial))}
          >
            {options && source && (
              <option disabled value="conflict">
                Два источника
              </option>
            )}
            <option value="none">Без вариантов</option>
            {(enumerable || options) && <option value="enum">Список</option>}
            <option value="node">Из узла</option>
          </select>
        </label>
      </div>
      {options && (
        <>
          {options.map((option, i) => (
            <div className={styles.row} key={i}>
              {scalar(['enum', i], 'Вариант ' + (i + 1), option)}
              <button
                type="button"
                onClick={() => onCommit(model.set(index, ['enum', i], undefined))}
              >
                Удалить вариант {i + 1}
              </button>
            </div>
          ))}
          <button
            type="button"
            disabled={!enumerable}
            onClick={() => onCommit(model.set(index, ['enum', -1], initial))}
          >
            Добавить вариант
          </button>
        </>
      )}
      {source && <Source {...{ model, index, nodes, onCommit, source }} />}
      {errors.map((error) => (
        <p role="alert" key={error}>
          {error}
        </p>
      ))}
      <div className={styles.row}>
        <button type="button" {...order.up}>
          Переместить вверх
        </button>
        <button type="button" {...order.down}>
          Переместить вниз
        </button>
        <button
          type="button"
          {...removeAction('parameters', index, model.items.length, () =>
            onCommit(model.remove(index)),
          )}
        >
          Удалить параметр {name || index + 1}
        </button>
      </div>
    </fieldset>
  );
}

function Source({
  source,
  model,
  index,
  nodes,
  onCommit,
}: Omit<RowProps, 'item'> & { source: Node }) {
  const base = '/parameters/' + index + '/options_from/';
  function set(key: string, v: string) {
    onCommit(
      model.set(index, ['options_from', key], v || undefined),
      key === 'field' ? base + key : undefined,
    );
  }
  const id = value(source, ['node']);
  const table = value(source, ['table']);
  const choices = nodes.filter((n) => n.tables.length);
  const tables = choices.find((n) => n.id === id)?.tables ?? [];
  const selected = table || (tables.length === 1 ? tables[0]! : '');
  const columns = tables.includes(selected) ? model.columns(id, selected) : [];
  const list = 'parameter-columns-' + index;
  return (
    <div className={styles.row}>
      <label>
        Узел
        <select name={base + 'node'} value={id} onChange={(e) => set('node', e.target.value)}>
          <option value="">Выберите узел</option>
          {id && !tables.length && <option value={id}>{id} (недоступен)</option>}
          {choices.map((n) => (
            <option key={n.id} value={n.id}>
              {n.id}
            </option>
          ))}
        </select>
      </label>
      <label>
        Таблица
        <select name={base + 'table'} value={table} onChange={(e) => set('table', e.target.value)}>
          <option value="">
            {tables.length === 1 ? 'Автоматически (' + tables[0] + ')' : 'Выберите таблицу'}
          </option>
          {table && !tables.includes(table) && <option value={table}>{table} (недоступна)</option>}
          {tables.map((t, i) => (
            <option key={i} value={t}>
              {t}
            </option>
          ))}
        </select>
      </label>
      <label>
        Поле
        <input
          name={base + 'field'}
          list={list}
          value={value(source, ['field'])}
          onChange={(e) => set('field', e.target.value)}
        />
      </label>
      <datalist id={list}>
        {columns.map((column, i) => (
          <option key={i} value={column} />
        ))}
      </datalist>
      {!tables.length && <p role="alert">Укажите узел с выходной таблицей.</p>}
      {((tables.length > 1 && !table) || (table && !tables.includes(table))) && (
        <p role="alert">Выберите таблицу.</p>
      )}
      {!value(source, ['field']) && <p role="alert">Укажите поле.</p>}
    </div>
  );
}
