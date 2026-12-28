import { Plus } from 'lucide-react';
import { Fragment, useId } from 'react';
import { flushSync } from 'react-dom';
import { identifierKey } from '../model/components';
import type { FieldListProps } from './FieldList';
import { JoinKeys, type Pair } from './Join';
import { RowActions } from './RowActions';
import styles from './NodeForm.module.css';

type Lookup = { table: string; join_type?: string; keys: Pair[] };
type Field = { table: string; field: string; name: string };
const lookupPath = '/properties/lookups';
const fieldPath = '/properties/fields';

export function FieldMap({ inputs, properties, onChange }: FieldListProps) {
  const tables = useId();
  const sources = useId();
  const main = String(properties.main_table ?? '');
  const lookups = (properties.lookups ?? []) as Lookup[];
  const fields = (properties.fields ?? []) as Field[];
  const full = lookups.length >= 3;
  const selected = [main, ...lookups.map((item) => item.table)].filter(Boolean);
  const names = fields
    .map((item) => item.name)
    .filter(Boolean)
    .map(identifierKey);
  function addLookup() {
    flushSync(() =>
      onChange('lookups', [...lookups, { table: '', keys: [{ left: '', right: '' }] }]),
    );
    document.getElementById(lookupPath + '/' + lookups.length)?.focus();
  }
  function addField() {
    flushSync(() => onChange('fields', [...fields, { table: main, field: '', name: '' }]));
    document.getElementById(fieldPath + '/' + fields.length)?.focus();
  }
  return (
    <>
      <label>
        Основная таблица
        <input
          required
          name="/properties/main_table"
          list={tables}
          value={main}
          onChange={(e) => onChange('main_table', e.target.value)}
        />
      </label>
      <datalist id={tables}>
        {inputs.tables.map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      <h3>Справочники</h3>
      <p className={styles.help}>
        Выберите по одной таблице от каждого входа. Можно добавить до трёх справочников.
      </p>
      {!!lookups.length && (
        <p className={styles.help}>
          Типы ключей в паре должны совпадать. NULL не совпадает даже с NULL. При повторах в
          результат попадут все комбинации совпадений.
        </p>
      )}
      {lookups.map((item, index) => {
        const base = lookupPath + '/' + index;
        const number = index + 1;
        const type = item.join_type ?? 'left';
        function update(change: Partial<Lookup>) {
          onChange(
            'lookups',
            lookups.map((lookup, i) => (i === index ? { ...lookup, ...change } : lookup)),
          );
        }
        return (
          <Fragment key={index}>
            <div className={styles.cast} data-error-anchor>
              <label>
                Справочник {number}
                <input
                  id={base}
                  data-field={base}
                  name={base + '/table'}
                  required
                  list={tables}
                  value={item.table ?? ''}
                  onChange={(e) => update({ table: e.target.value })}
                />
              </label>
              <RowActions
                path={lookupPath}
                label={'справочник ' + number}
                items={lookups}
                index={index}
                errorTarget={full && number === lookups.length}
                onChange={(next) => onChange('lookups', next)}
              />
              <label>
                Вид соединения {number}
                <select
                  name={base + '/join_type'}
                  value={type}
                  onChange={(e) => update({ join_type: e.target.value })}
                >
                  {type !== 'left' && type !== 'inner' && (
                    <option value={type} disabled>
                      {type} · недоступно
                    </option>
                  )}
                  <option value="left">Все строки основной таблицы</option>
                  <option value="inner">Только совпадения</option>
                </select>
              </label>
            </div>
            <JoinKeys
              path={base + '/keys'}
              lookup={number}
              left={inputs.fieldsByTable.get(main)}
              right={inputs.fieldsByTable.get(item.table)}
              pairs={item.keys ?? []}
              onChange={(keys) => update({ keys })}
            />
          </Fragment>
        );
      })}
      <button
        id={'add-' + lookupPath}
        data-field={full ? undefined : lookupPath}
        disabled={full}
        onClick={addLookup}
      >
        <Plus size={14} /> Добавить справочник
      </button>
      <h3>Поля результата</h3>
      <datalist id={sources}>
        {Array.from(new Set(selected)).map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      {!fields.length && <p className={styles.help}>Добавьте хотя бы одно поле.</p>}
      {fields.map((item, index) => {
        const base = fieldPath + '/' + index;
        const number = index + 1;
        const columns = sources + index;
        function update(change: Partial<Field>) {
          onChange(
            'fields',
            fields.map((field, i) => (i === index ? { ...field, ...change } : field)),
          );
        }
        return (
          <div key={index} className={styles.cast}>
            <span>Поле {number}</span>
            <RowActions
              path={fieldPath}
              label={'поле ' + number}
              items={fields}
              index={index}
              onChange={(next) => onChange('fields', next)}
            />
            <label>
              Таблица поля {number}
              <input
                required
                name={base + '/table'}
                id={base}
                data-field={base}
                list={sources}
                value={item.table ?? ''}
                onChange={(e) => update({ table: e.target.value })}
              />
            </label>
            <label>
              Исходное поле {number}
              <input
                required
                name={base + '/field'}
                list={columns}
                value={item.field ?? ''}
                onChange={(e) => update({ field: e.target.value })}
              />
              <datalist id={columns}>
                {Array.from(new Set(inputs.fieldsByTable.get(item.table))).map((name) => (
                  <option key={name} value={name} />
                ))}
              </datalist>
            </label>
            <label>
              Имя результата {number}
              <input
                required
                name={base + '/name'}
                value={item.name ?? ''}
                onChange={(e) => update({ name: e.target.value })}
              />
            </label>
          </div>
        );
      })}
      {new Set(names).size !== names.length && (
        <p role="alert" className={styles.error}>
          Задайте разные имена полей результата.
        </p>
      )}
      <button id={'add-' + fieldPath} data-field={fieldPath} onClick={addField}>
        <Plus size={14} /> Добавить поле
      </button>
    </>
  );
}
