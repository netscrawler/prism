import { orderActions, removeAction } from './listActions';
import { ArrowDown, ArrowUp, Check, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import type { Schema } from '../model/schema';
import { Code } from '../../../shared/ui/code-editor/Code';
import { escapeSegment } from './reveal';
import styles from './SchemaFields.module.css';

type Values = Record<string, unknown>;
type Props = {
  base?: string;
  cel?: {
    hints: string[];
    readOnly: boolean;
    error?: { field: string; line: number; column: number };
  };
  fields: Record<string, Schema>;
  required: string[];
  value: Values;
  onChange: (key: string, value: unknown) => void;
};

const labels: Record<string, string> = {
  auth: 'Авторизация',
  auth_header: 'Заголовок авторизации',
  card_uuid: 'Идентификатор',
  delimiter: 'Разделитель',
  file_name: 'Имя файла без расширения',
  format: 'Формат',
  on_fail: 'При нарушении',
  query: 'Запрос',
  root: 'Корневой элемент',
  sheet: 'Лист',
  title: 'Заголовок',
  type: 'Тип',
};

function update(value: Values, key: string, next: unknown) {
  const copy = { ...value, [key]: next };
  if (next === undefined) delete copy[key];
  return copy;
}

export function SchemaFields({
  base = '/properties',
  fields,
  required,
  value,
  onChange,
  cel,
}: Props) {
  return Object.entries(fields).map(([key, schema]) => {
    const path = base + '/' + escapeSegment(key);
    const current = value[key];
    const change = (next: unknown) => onChange(key, next);
    if (schema.type === 'object') {
      const object = (current ?? {}) as Values;
      if (schema.additionalProperties)
        return (
          <Pairs
            path={path}
            cel={key === 'params' ? cel : undefined}
            key={key}
            headers={key === 'headers'}
            value={object}
            onChange={change}
          />
        );
      return (
        <section key={key} className={styles.group}>
          <h3>Настройки запроса</h3>
          <SchemaFields
            base={path}
            fields={schema.properties ?? {}}
            required={schema.required ?? []}
            value={object}
            onChange={(name, v) => change(update(object, name, v))}
          />
        </section>
      );
    }
    if (schema.type === 'array') {
      const items = Array.isArray(current) ? current : [];
      if (schema.items?.enum)
        return <Formats key={key} options={schema.items.enum} value={items} onChange={change} />;
      return (
        <List
          path={path}
          key={key}
          columns={key === 'columns'}
          items={items}
          schema={schema}
          onChange={change}
        />
      );
    }
    const label =
      key === 'name' ? (fields.type ? 'Имя столбца' : 'Имя таблицы') : (labels[key] ?? key);
    const mandatory = required.includes(key);
    const absent = mandatory && !schema.enum?.includes('') ? '' : '__absent';
    const text = String(current ?? '');
    const length = schema.maxLength !== undefined ? [...text].length : text.length;
    const error =
      schema.maxLength !== undefined && length > schema.maxLength
        ? 'Максимум символов — ' + schema.maxLength
        : current !== undefined && length < (schema.minLength ?? 0)
          ? 'Введите значение.'
          : '';
    const props = {
      'aria-label': label,
      name: path,
      required: mandatory,
      value: text,
      onChange: (
        e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>,
      ) => change(e.target.value),
    };
    return (
      <label key={key}>
        <span>
          {label}
          {mandatory ? ' *' : ''}
        </span>
        {schema.enum ? (
          <select
            {...props}
            value={current === undefined ? absent : text}
            onChange={(e) => change(e.target.value === absent ? undefined : e.target.value)}
          >
            <option value={absent}>
              {schema.default ? 'По умолчанию · ' + schema.default : 'Не задано'}
            </option>
            {current !== undefined && !schema.enum.includes(text) && (
              <option disabled value={text}>
                {text} · недоступно
              </option>
            )}
            {schema.enum.map((option) => (
              <option key={option} value={option}>
                {option || 'Пустая строка'}
              </option>
            ))}
          </select>
        ) : key === 'query' ? (
          <textarea
            {...props}
            className={styles.query}
            rows={3}
            minLength={schema.minLength}
            spellCheck={false}
          />
        ) : (
          <input
            {...props}
            aria-invalid={!!error}
            minLength={schema.minLength}
            pattern={schema.pattern}
          />
        )}
        {error && <span className={styles.error}>{error}</span>}
      </label>
    );
  });
}

function Formats({
  options,
  value,
  onChange,
}: {
  options: string[];
  value: string[];
  onChange: (value: string[]) => void;
}) {
  return (
    <section className={styles.group}>
      <h3>Форматы *</h3>
      <div className={styles.formats} data-error-anchor>
        {[...new Set([...options, ...value])].map((format, index) => (
          <label key={format}>
            <input
              type="checkbox"
              data-field={index === 0 ? '/properties/formats' : undefined}
              name={
                value.includes(format) ? '/properties/formats/' + value.indexOf(format) : undefined
              }
              checked={value.includes(format)}
              onChange={(e) =>
                onChange(
                  e.target.checked ? [...value, format] : value.filter((item) => item !== format),
                )
              }
            />
            {format.toUpperCase()}
          </label>
        ))}
      </div>
      {!value.length && <p className={styles.error}>Выберите хотя бы один формат.</p>}
      {new Set(value).size !== value.length && (
        <p className={styles.error}>Повтор формата. Снимите отметку и выберите формат один раз.</p>
      )}
      {value.some((item) => !options.includes(item)) && (
        <p className={styles.error}>В наборе есть неподдерживаемый формат.</p>
      )}
    </section>
  );
}

function List({
  path,
  columns,
  items,
  schema,
  onChange,
}: {
  path: string;
  columns: boolean;
  items: Values[];
  schema: Schema;
  onChange: (items: Values[]) => void;
}) {
  const name = columns ? 'столбец' : 'таблицу';
  const fields = schema.items?.properties ?? {};
  const ordered = !columns && fields.name ? { name: fields.name, ...fields } : fields;
  function move(index: number, delta: number) {
    const next = items.slice();
    next.splice(index, 1);
    next.splice(index + delta, 0, items[index]!);
    onChange(next);
  }
  return (
    <section className={styles.group}>
      <h3>{columns ? 'Столбцы' : 'Выходные таблицы'}</h3>
      {items.map((item, index) => {
        const label = name + ' ' + (index + 1);
        const order = orderActions(path, index, items.length, (delta) => move(index, delta));
        return (
          <section key={index} className={styles.item}>
            <div className={styles.row}>
              <strong>
                {columns ? 'Столбец' : 'Таблица'} {index + 1}
                {!columns && item.name ? ' · ' + item.name : ''}
              </strong>
              <button aria-label={'Поднять ' + label} {...order.up}>
                <ArrowUp size={14} />
              </button>
              <button aria-label={'Опустить ' + label} {...order.down}>
                <ArrowDown size={14} />
              </button>
              <button
                aria-label={'Удалить ' + label}
                {...removeAction(path, index, items.length, () =>
                  onChange(items.filter((_, i) => i !== index)),
                )}
              >
                <Trash2 size={14} />
              </button>
            </div>
            <SchemaFields
              base={path + '/' + index}
              fields={ordered}
              required={schema.items?.required ?? []}
              value={item}
              onChange={(key, v) =>
                onChange(items.map((entry, i) => (i === index ? update(entry, key, v) : entry)))
              }
            />
          </section>
        );
      })}
      <button
        id={'add-' + path}
        data-field={path}
        disabled={schema.maxItems !== undefined && items.length >= schema.maxItems}
        onClick={() => onChange([...items, {}])}
      >
        <Plus size={14} />
        Добавить {name}
      </button>
    </section>
  );
}

type PairsProps = {
  path: string;
  cel?: Props['cel'];
  headers: boolean;
  value: Values;
  onChange: (value: Values) => void;
};
function Pairs(props: PairsProps) {
  return (
    <section className={styles.group}>
      <h3>{props.headers ? 'Заголовки HTTP' : 'Параметры'} · строки</h3>
      {props.headers && (
        <p>
          Пустое значение заменяет значение подключения. Удалите строку, чтобы наследовать
          заголовок.
        </p>
      )}
      {props.cel && <p>Начните значение с = для выражения CEL.</p>}
      {Object.keys(props.value).map((name) => (
        <Pair key={name} {...props} name={name} />
      ))}
      <Pair {...props} />
    </section>
  );
}

function Pair({ path, headers, value, onChange, name, cel }: PairsProps & { name?: string }) {
  const [key, setKey] = useState(name ?? '');
  const pointer = name === undefined ? undefined : path + '/' + escapeSegment(name);
  const duplicate = headers
    ? Object.keys(value).some(
        (other) => other !== name && other.toLowerCase() === key.toLowerCase(),
      )
    : key !== name && Object.hasOwn(value, key);
  const noun = headers ? 'заголовок' : 'параметр';
  const label = headers ? 'Имя заголовка' : 'Имя параметра';
  return (
    <section>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!key || duplicate || name === key) return;
          if (name === undefined) {
            onChange({ ...value, [key]: '' });
            setKey('');
          } else onChange({ ...update(value, name, undefined), [key]: value[name] });
        }}
      >
        <label>
          {label}
          <input
            data-local-key
            name={name === undefined ? path : headers ? pointer : undefined}
            aria-label={name === undefined ? label : label + ' ' + name}
            value={key}
            aria-invalid={duplicate}
            onChange={(e) => setKey(e.target.value)}
          />
        </label>
        {name !== undefined && !cel && (
          <label>
            Значение
            <input
              name={headers ? undefined : pointer}
              aria-label={'Значение ' + name}
              value={String(value[name])}
              onChange={(e) => onChange(update(value, name, e.target.value))}
            />
          </label>
        )}
        {key !== name && (
          <button
            type="submit"
            disabled={!key || duplicate}
            aria-label={
              name === undefined ? 'Добавить ' + noun : 'Переименовать ' + noun + ' ' + name
            }
          >
            {name === undefined ? (
              <>
                <Plus size={14} />
                Добавить
              </>
            ) : (
              <Check size={14} />
            )}
          </button>
        )}
        {name !== undefined && (
          <button
            type="button"
            aria-label={'Удалить ' + noun + ' ' + name}
            onClick={() => onChange(update(value, name, undefined))}
          >
            <Trash2 size={14} />
          </button>
        )}
      </form>
      {cel && name !== undefined && (
        <Code
          name={pointer}
          label={'Значение ' + name}
          language="cel"
          hints={cel.hints}
          readOnly={cel.readOnly}
          value={String(value[name])}
          onChange={(v) => onChange(update(value, name, v))}
          error={cel.error?.field === pointer ? cel.error : undefined}
        />
      )}
      {duplicate && (
        <p role="alert" className={styles.error}>
          Такое имя уже есть.
        </p>
      )}
    </section>
  );
}
