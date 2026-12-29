import { orderActions, removeAction } from './listActions';
import { findNodeAtLocation as at, type JSONPath, type Node } from 'jsonc-parser';
import { displayedPeriod, offsetsInZone } from '../../../features/report-parameters';
import type { PreviewArtifact } from '../../../shared/api';
import { kinds, parameters, value, type Kind } from '../model/parameters';
import type { GraphNode } from '../model/graph';
import styles from './Editor.module.css';

type Props = {
  text: string;
  past?: string[];
  zone?: string;
  columns?: (id: string, table: string) => PreviewArtifact['tables'][number]['columns'] | undefined;
  nodes: GraphNode[];
  onCommit: (text: string, group?: string) => void;
};

export function ParameterEditor({ text, ...props }: Props) {
  const model = parameters(text);
  return (
    <>
      {model.items.map((item, index) => (
        <Declaration key={index} {...{ model, item, index, ...props }} />
      ))}
      <button id="add-parameters" type="button" onClick={() => props.onCommit(model.add())}>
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

function Declaration({ model, item, index, nodes, onCommit, past, zone, columns }: RowProps) {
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
    const current = node ? model.display(node) : '';
    function update(input: string) {
      if (!input && ['minimum', 'maximum'].includes(String(path[0])))
        set(String(path[0]), undefined, true);
      else onCommit(model.scalar(index, path, type, input), pointer);
    }
    if (type === 'datetime' && path[0] !== 'enum')
      return (
        <DateTime
          label={label}
          pointer={pointer}
          zone={zone ?? 'UTC'}
          current={current}
          update={update}
        />
      );
    return (
      <label>
        {label}
        <input
          name={pointer}
          disabled={path[0] === 'enum' && !enumerable}
          type={type === 'date' ? 'date' : 'text'}
          value={current}
          onChange={(e) => update(e.target.value)}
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
          <select
            name={base + 'type'}
            value={type}
            onChange={(e) => onCommit(model.changeType(index, e.target.value as Kind))}
          >
            {!Object.hasOwn(kinds, type) && <option value={type}>{type || 'Выберите тип'}</option>}
            {Object.entries(kinds).map(([v, label]) => (
              <option key={v} value={v}>
                {label}
              </option>
            ))}
          </select>
        </label>
      </div>
      <small>
        При смене типа несовместимые значения удаляются.
        {past && ' Чтобы вернуть их, нажмите «Отменить».'}
      </small>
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
            onChange={(e) => {
              if (e.target.checked && enumerable && options?.length)
                onCommit(model.scalar(index, ['default'], type, model.display(options[0]!)));
              else set('default', e.target.checked ? initial : undefined);
            }}
          />
          Задать умолчание
        </label>
        {fallback &&
          (enumerable && options ? (
            <label>
              Умолчание
              <select
                name={base + 'default'}
                value={model.display(fallback)}
                onChange={(e) => onCommit(model.scalar(index, ['default'], type, e.target.value))}
              >
                {!options.some((o) => model.display(o) === model.display(fallback)) && (
                  <option disabled value={model.display(fallback)}>
                    {model.display(fallback) || 'Пустая строка'} (нет в списке)
                  </option>
                )}
                {options.map((o, i) => (
                  <option key={i} value={model.display(o)}>
                    {model.display(o) || 'Пустая строка'}
                  </option>
                ))}
              </select>
            </label>
          ) : type === 'boolean' ? (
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
      {type === 'datetime' && <small>Часовой пояс отчётов · {zone}</small>}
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
            onChange={(e) => onCommit(model.changeSource(index, e.target.value, initial, past))}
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
      {source && <Source {...{ model, index, nodes, onCommit, source, columns }} />}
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

function DateTime({
  label,
  pointer,
  zone,
  current,
  update,
}: {
  label: string;
  pointer: string;
  zone: string;
  current: string;
  update: (input: string) => void;
}) {
  const offsets = offsetsInZone(zone);
  const exact =
    offsets && Number.isFinite(Date.parse(current)) && /(Z|[+-]\d\d:\d\d)$/.test(current)
      ? displayedPeriod({ from: current, to: current }, zone)
      : undefined;
  const local = exact?.from ?? current;
  const choices = offsets?.(local) ?? [];
  function change(time: string) {
    const available = offsets?.(time);
    update(available?.length === 1 ? time + ':00' + available[0] : time);
  }
  return (
    <div>
      <label>
        {label}
        <input
          type="datetime-local"
          name={pointer}
          value={local}
          onChange={(e) => change(e.target.value)}
        />
      </label>
      {!offsets ? (
        <small role="alert">Неизвестный часовой пояс отчётов.</small>
      ) : choices.length > 1 ? (
        <label>
          Смещение · {label}
          <select
            value={exact?.fromOffset ?? ''}
            onChange={(e) => update(local + ':00' + e.target.value)}
          >
            <option value="" disabled>
              Выберите смещение
            </option>
            {choices.map((offset) => (
              <option key={offset} value={offset}>
                UTC{offset}
              </option>
            ))}
          </select>
        </label>
      ) : exact ? (
        <small>UTC{exact.fromOffset}</small>
      ) : (
        local && !choices.length && <small role="alert">Проверьте время в зоне {zone}.</small>
      )}
    </div>
  );
}

function Source({
  columns: lookup,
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
  const valid =
    tables.includes(selected) &&
    choices.filter((n) => n.id === id).length === 1 &&
    tables.indexOf(selected) === tables.lastIndexOf(selected);
  const schema = valid ? lookup?.(id, selected) : undefined;
  const columns = schema?.map((c) => c.name) ?? (valid ? model.columns(id, selected) : []);
  const field = value(source, ['field']);
  const path = selected + '.' + field;
  const actual = schema?.find((c) => c.name === field)?.type;
  const type = value(model.items[index]!, ['type']) as keyof typeof kinds;
  const compatible = actual === type || (type === 'number' && actual === 'integer');
  const error = !!schema && !!field && !compatible;
  function checkMessage() {
    if (!schema || !field)
      return 'Источник вариантов не проверен. Выполните предпросмотр узла на схеме.';
    if (!actual) return path + ' — в таблице нет такого поля.';
    if (compatible) return path + ' — тип поля совместим с параметром.';
    const label = actual === 'duration' ? 'Длительность' : kinds[actual];
    return path + ' — тип поля «' + label + '», нужен «' + kinds[type] + '».';
  }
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
          aria-describedby={list + '-check'}
          aria-invalid={error || undefined}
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
      {!field && <p role="alert">Укажите поле.</p>}
      <small id={list + '-check'} role={error ? 'alert' : 'status'}>
        {checkMessage()}
      </small>
    </div>
  );
}
