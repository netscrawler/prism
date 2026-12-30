import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useId, useState, type ComponentType } from 'react';
import { flushSync } from 'react-dom';
import { Aggregations } from './Aggregations';
import { RowOrder } from './RowOrder';
import { FilterConditions } from './FilterConditions';
import { FieldMap } from './FieldMap';
import { Join } from './Join';
import {
  comparisons,
  joins,
  numericArgument,
  orderedFills,
  setOperations,
  stringOperations,
  subtotals,
  windowAggregates,
  windowOperations,
  type context,
} from '../model/components';
import { NewColumn } from './NewColumn';
import { CastRules } from './CastRules';
import { RenamePairs } from './RenamePairs';
import { orderActions, removeAction } from './listActions';
import styles from './NodeForm.module.css';

const lists = {
  tables: { title: 'Входные таблицы', item: 'Таблица' },
  fields: { title: 'Поля', item: 'Поле' },
  group_by: { title: 'Ключи группировки', item: 'Ключ' },
  columns: { title: 'Ключевые поля', item: 'Ключевое поле' },
  order_by: { title: 'Порядок выбора', item: 'Поле порядка' },
};

export type FieldListProps = {
  component: string;
  inputs: ReturnType<typeof context>;
  properties: Record<string, unknown>;
  onChange: (key: string, value: unknown) => void;
};

export function FieldList(props: FieldListProps) {
  const { component, inputs, properties, onChange } = props;
  const tables = useId();
  const columns = useId();
  if (joins.has(component)) return <Join {...props} />;
  const tableOptions = (
    <datalist id={tables}>
      {inputs.tables.map((name) => (
        <option key={name} value={name} />
      ))}
    </datalist>
  );
  if (component === 'xf.map') return <FieldMap {...props} />;
  if (Object.hasOwn(setOperations, component)) {
    const match = String(properties.match_by ?? 'name');
    const union = component === 'xf.union' || component === 'xf.unionall';
    return (
      <>
        <p className={styles.help}>
          {setOperations[component]} Укажите по одной таблице от каждого из двух или трёх входов.
        </p>
        {tableOptions}
        <Names property="tables" columns={tables} properties={properties} onChange={onChange} />
        <label>
          Сопоставление столбцов
          <select
            name="/properties/match_by"
            value={match}
            onChange={(e) => onChange('match_by', e.target.value)}
          >
            {match !== 'name' && match !== 'position' && (
              <option disabled value={match}>
                {match} · недоступно
              </option>
            )}
            <option value="name">По имени</option>
            <option value="position">По позиции</option>
          </select>
        </label>
        <p className={styles.help}>
          Нужны одинаковые скалярные типы DuckDB. Списки не поддерживаются.{' '}
          {match === 'position' &&
            'Число столбцов должно совпадать. Имена берутся из первой таблицы.'}
          {match === 'name' &&
            (union
              ? 'В результат войдут все столбцы. Пропуски заполнятся NULL.'
              : 'Используются столбцы первой таблицы. Пропуски заполнятся NULL, лишние столбцы недопустимы.')}
        </p>
      </>
    );
  }
  const table = String(properties.table ?? '');
  const known = inputs.fieldsByTable.get(table) ?? [];

  let Fields: ComponentType<ListProps & { component: string }> = Names;
  if (['xf.sort', 'xf.topn', 'xf.skip', 'xf.sample'].includes(component)) Fields = RowOrder;
  if (orderedFills.has(component) || component === 'xf.fill_constant') Fields = Fill;
  if (component === 'xf.uuid' || component === 'xf.dt.now') Fields = GeneratedColumn;
  if (component === 'xf.surrogatekey') Fields = SurrogateKey;
  if (component === 'xf.count') Fields = Count;
  if (component === 'xf.groupby' || subtotals.has(component)) Fields = Group;
  if (windowAggregates.has(component)) Fields = WindowAggregate;
  if (Object.hasOwn(windowOperations, component)) Fields = WindowOperation;
  if (stringOperations.has(component)) Fields = StringOperation;
  if (component === 'xf.sessionize') Fields = Sessionize;
  if (component === 'xf.approx.quantile') Fields = ApproxQuantile;
  if (component === 'xf.rank.filter') Fields = RankFilter;
  if (component === 'xf.distinct') Fields = Distinct;
  if (component === 'xf.filter') Fields = FilterConditions;
  if (component === 'xf.compare') Fields = Compare;
  if (component === 'xf.cast') Fields = CastRules;
  if (component === 'xf.rename') Fields = RenamePairs;

  return (
    <>
      <label>
        Входная таблица
        <input
          required
          name="/properties/table"
          list={tables}
          value={table}
          onChange={(e) => onChange('table', e.target.value)}
        />
      </label>
      {tableOptions}
      <datalist id={columns}>
        {Array.from(new Set(known)).map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      {component === 'xf.addcol' || component === 'xf.coalesce' ? (
        <NewColumn
          coalesce={component === 'xf.coalesce'}
          columns={columns}
          properties={properties}
          onChange={onChange}
        />
      ) : (
        <Fields
          component={component}
          columns={columns}
          properties={properties}
          onChange={onChange}
        />
      )}
    </>
  );
}

function Compare({
  columns,
  properties,
  onChange,
}: Pick<FieldListProps, 'properties' | 'onChange'> & { columns: string }) {
  const op = String(properties.op ?? 'eq');
  function field(key: 'left' | 'right' | 'column', label: string) {
    return (
      <label>
        {label}
        <input
          required
          name={'/properties/' + key}
          list={key === 'column' ? undefined : columns}
          value={String(properties[key] ?? '')}
          onChange={(e) => onChange(key, e.target.value)}
        />
      </label>
    );
  }
  return (
    <>
      {field('left', 'Левое поле')}
      <label>
        Сравнение
        <select name="/properties/op" value={op} onChange={(e) => onChange('op', e.target.value)}>
          {!Object.hasOwn(comparisons, op) && (
            <option disabled value={op}>
              {op} · недоступно
            </option>
          )}
          {Object.entries(comparisons).map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
      </label>
      {field('right', 'Правое поле')}
      {field('column', 'Новое поле')}
    </>
  );
}

type ListProps = Pick<FieldListProps, 'properties' | 'onChange'> & { columns: string };

function GeneratedColumn({ component, ...props }: ListProps & { component: string }) {
  const help =
    component === 'xf.dt.now'
      ? 'У всех строк одно время расчёта в UTC.'
      : 'Строки получают новые UUID при каждой пробе и запуске.';
  return <ColumnName {...props} help={help} />;
}

function SurrogateKey(props: ListProps) {
  const { properties, onChange } = props;
  const mode = String(properties.mode ?? 'hash');
  const fields = properties.fields as string[] | undefined;
  const hint = useId();
  return (
    <>
      <ColumnName {...props} />
      <label>
        Тип ключа
        <select
          name="/properties/mode"
          value={mode}
          aria-describedby={hint}
          onChange={(e) => onChange('mode', e.target.value)}
        >
          {mode !== 'hash' && mode !== 'sequence' && (
            <option disabled value={mode}>
              {mode} · недоступно
            </option>
          )}
          <option value="hash">Стабильный хеш</option>
          <option value="sequence">Нумерация</option>
        </select>
      </label>
      <p className={styles.help} id={hint}>
        {mode === 'hash' &&
          'Одинаковые значения выбранных полей дают одинаковый хеш при каждом запуске.'}
        {mode === 'sequence' &&
          'Номера от 1 по возрастанию полей, NULL в конце. При совпадении ключей учитывается входной порядок строк.'}
      </p>
      <Names {...props} />
      {(!fields?.length || fields.some((name) => !name.trim())) && (
        <p className={styles.error} role="alert">
          Укажите поля ключа.
        </p>
      )}
    </>
  );
}

function ColumnName({ properties, onChange, help }: ListProps & { help?: string }) {
  const hint = useId();
  const column = String(properties.column ?? '');
  const empty = !column.trim();
  return (
    <>
      <label>
        Новое поле
        <input
          required
          name="/properties/column"
          value={column}
          aria-invalid={empty}
          aria-describedby={hint}
          onChange={(e) => onChange('column', e.target.value)}
        />
      </label>
      <div id={hint}>
        {empty && (
          <p className={styles.error} role="alert">
            Укажите имя нового поля.
          </p>
        )}
        {help && <p className={styles.help}>{help}</p>}
      </div>
    </>
  );
}

function Count() {
  return (
    <p className={styles.help}>Поле row_count покажет количество всех строк входной таблицы.</p>
  );
}

function Fill(props: ListProps & { component: string }) {
  const { columns, component, properties, onChange } = props;
  const direction = component === 'xf.fill_forward' ? 'предыдущее' : 'следующее';
  return (
    <>
      <label>
        Заполняемое поле
        <input
          required
          list={columns}
          name="/properties/column"
          value={String(properties.column ?? '')}
          onChange={(e) => onChange('column', e.target.value)}
        />
      </label>
      {component === 'xf.fill_constant' ? (
        <>
          <label>
            Константа
            <textarea
              name="/properties/value"
              rows={1}
              value={String(properties.value ?? '')}
              onChange={(e) => onChange('value', e.target.value)}
            />
          </label>
          {properties.value === undefined && (
            <button onClick={() => onChange('value', '')}>Использовать пустую строку</button>
          )}
          <p className={styles.help}>
            Константа заменяет NULL и должна соответствовать типу поля. В тексте сохраняются пробелы
            и пустая строка.
          </p>
        </>
      ) : (
        <>
          <p className={styles.help}>
            Вместо NULL берётся ближайшее {direction} значение в группе по ключам сортировки. Если
            его нет, NULL остаётся. Результат сохраняет порядок входа.
          </p>
          <Names {...props} property="group_by" />
          <RowOrder {...props} />
        </>
      )}
    </>
  );
}

const windowFunctions = {
  sum: 'Сумма',
  avg: 'Среднее',
  count: 'Количество значений',
  min: 'Минимум',
  max: 'Максимум',
};

function SourceColumn({
  columns,
  properties,
  onChange,
  field = 'column',
  label = 'Поле',
}: ListProps & { field?: string; label?: string }) {
  return (
    <label>
      {label}
      <input
        required
        list={columns}
        name={'/properties/' + field}
        value={String(properties[field] ?? '')}
        onChange={(e) => onChange(field, e.target.value)}
      />
    </label>
  );
}

const intervalUnits = {
  day: 'Дни',
  year: 'Годы',
  quarter: 'Кварталы',
  month: 'Месяцы',
  week: 'Недели',
  hour: 'Часы',
  minute: 'Минуты',
  second: 'Секунды',
};

function NumberField({
  name,
  label,
  properties,
  onChange,
  invalid,
  hint,
  placeholder,
}: ListProps & {
  name: string;
  label: string;
  invalid: boolean;
  hint: string;
  placeholder?: string;
}) {
  const value = properties[name];
  const [draft, setDraft] = useState<string>();
  return (
    <label>
      {label}
      <input
        name={'/properties/' + name}
        placeholder={placeholder}
        aria-invalid={invalid}
        aria-describedby={hint}
        value={
          draft !== undefined && numericArgument(draft) === value
            ? draft
            : String(value === undefined ? '' : value)
        }
        onChange={(e) => {
          setDraft(e.target.value);
          onChange(name, numericArgument(e.target.value));
        }}
        onBlur={() => {
          if (!invalid) setDraft(undefined);
        }}
      />
    </label>
  );
}

function NumericArgument({ component, ...props }: ListProps & { component: string }) {
  const power = component === 'xf.num.power';
  const name = power ? 'exponent' : 'base';
  const value = props.properties[name];
  const hint = useId();
  const invalid =
    value !== undefined &&
    (typeof value !== 'number' ||
      !Number.isFinite(value) ||
      (!power && (value <= 0 || value === 1)));
  return (
    <>
      <NumberField
        {...props}
        name={name}
        label={power ? 'Показатель степени' : 'Основание'}
        invalid={invalid}
        hint={hint}
      />
      <p className={invalid ? styles.error : styles.help} id={hint}>
        {power ? (
          <>
            {invalid && 'Недопустимый показатель степени. '}Введите конечное число, например -1 или
            0.5. Пустое поле означает возведение в квадрат.
          </>
        ) : (
          <>
            {invalid && 'Недопустимое основание. '}Введите число больше нуля, кроме 1, например 0.5.
            Пустое поле означает натуральный логарифм.
          </>
        )}
      </p>
    </>
  );
}

function Divisor({ properties, onChange }: ListProps) {
  const hint = useId();
  const value = String(properties.divisor ?? '');
  const invalid =
    !/^[+-]?\d+(\.\d+)?$/.test(value) ||
    !/[1-9]/.test(value) ||
    value.replace(/\D/g, '').length > 38;
  return (
    <>
      <label>
        Делитель
        <input
          required
          name="/properties/divisor"
          aria-invalid={invalid}
          aria-describedby={hint}
          value={value}
          onChange={(e) => onChange('divisor', e.target.value)}
        />
      </label>
      <p className={invalid ? styles.error : styles.help} id={hint}>
        Введите число до 38 цифр, кроме нуля. Дробь пишите через точку, например -2.5.
      </p>
    </>
  );
}

function StringOperation(props: ListProps & { component: string }) {
  const { component, properties, onChange } = props;
  const hint = useId();
  const outputHint = useId();
  const split = component === 'xf.split';
  const extract = component === 'xf.regex.extract';
  const dateTrunc = component === 'xf.dt.trunc';
  const epoch = component === 'xf.dt.epoch';
  const dateBin = component === 'xf.dt.bin';
  const dateAdd = component === 'xf.dt.add';
  const dateDiff = component === 'xf.dt.diff';
  const datePart = component === 'xf.dt.extract';
  const formatDate = component === 'xf.dt.format';
  const dateTime = formatDate || component === 'xf.dt.parse';
  const offset = formatDate ? '+00:00' : '+03:00';
  const hash = component === 'xf.hash';
  const match = component === 'xf.text.match';
  const url = component === 'xf.url.parse';
  const similarity = component === 'xf.text.similarity';
  const base64 = component === 'xf.text.base64';
  let suffix: string | undefined;
  if (base64) suffix = String(properties.mode ?? 'encode');
  if (hash) suffix = 'hash';
  if (match) suffix = String(properties.mode ?? 'contains');
  if (url) suffix = String(properties.kind ?? 'host');
  let placeholder =
    suffix && properties.column ? String(properties.column) + '_' + suffix : undefined;
  if (dateDiff) placeholder = 'date_diff';
  if (similarity && properties.left_column && properties.right_column)
    placeholder = [
      properties.left_column,
      properties.right_column,
      properties.algorithm ?? 'levenshtein',
      'score',
    ].join('_');
  function text(key: string, label: string, help: string) {
    const value = String(properties[key] ?? '');
    const description = hint + key;
    const required =
      key === 'delimiter' ||
      key === 'output_columns' ||
      key === 'needle' ||
      key === 'search' ||
      (key === 'pattern' && component.startsWith('xf.regex'));
    const invalid =
      (required && !value) ||
      ((required || key === 'replacement' || key === 'group_names' || key === 'fill') &&
        (value.includes('\0') || [...value].length > 1024));
    return (
      <>
        <label>
          {label}
          <textarea
            name={'/properties/' + key}
            rows={1}
            required={required}
            aria-invalid={invalid}
            aria-describedby={description}
            value={value}
            onChange={(e) =>
              onChange(key, key === 'group_names' && !e.target.value ? undefined : e.target.value)
            }
          />
        </label>
        <p
          className={invalid ? styles.error : styles.help}
          role={invalid ? 'alert' : undefined}
          id={description}
        >
          {invalid &&
            (required
              ? 'Введите от 1 до 1024 символов без нулевого символа. '
              : 'Допустимо до 1024 символов без нулевого символа. ')}
          {help}
        </p>
      </>
    );
  }
  function integer(key: string, label: string, min: number, max: number, placeholder: string) {
    return (
      <label>
        {label}
        <input
          name={'/properties/' + key}
          type="number"
          min={min}
          max={max}
          placeholder={placeholder}
          aria-describedby={hint}
          value={String(properties[key] ?? '')}
          onChange={(e) =>
            onChange(key, e.target.value === '' ? undefined : e.target.valueAsNumber)
          }
        />
      </label>
    );
  }
  function choice(key: string, label: string, options: Record<string, string>) {
    const current = String(properties[key] ?? Object.keys(options)[0]);
    return (
      <label>
        {label}
        <select
          name={'/properties/' + key}
          value={current}
          aria-describedby={
            key === 'on_precision_loss' ||
            epoch ||
            dateBin ||
            dateTrunc ||
            dateAdd ||
            dateDiff ||
            datePart ||
            dateTime ||
            hash ||
            url ||
            similarity ||
            base64
              ? hint
              : undefined
          }
          onChange={(e) => onChange(key, e.target.value)}
        >
          {!Object.hasOwn(options, current) && (
            <option disabled value={current}>
              {current} · недоступно
            </option>
          )}
          {Object.entries(options).map(([value, title]) => (
            <option key={value} value={value}>
              {title}
            </option>
          ))}
        </select>
      </label>
    );
  }
  if (component === 'xf.text.tocolumns')
    return (
      <>
        <SourceColumn {...props} />
        {text('delimiter', 'Разделитель', 'Пробелы и переносы строк учитываются.')}
        {text(
          'output_columns',
          'Имена полей',
          'Введите имена через запятую в порядке частей. Поля добавятся справа. Пустые и недостающие части дадут NULL, лишние части пропустим.',
        )}
        <label>
          <input
            type="checkbox"
            name="/properties/drop_source"
            checked={properties.drop_source === true}
            onChange={(e) => onChange('drop_source', e.target.checked)}
          />
          Удалить исходное поле
        </label>
      </>
    );
  return (
    <>
      {!similarity && !dateDiff && <SourceColumn {...props} />}
      {similarity && (
        <>
          <SourceColumn {...props} field="left_column" label="Левое поле" />
          <SourceColumn {...props} field="right_column" label="Правое поле" />
          {choice('algorithm', 'Алгоритм', {
            levenshtein: 'Левенштейн',
            damerau_levenshtein: 'Дамерау — Левенштейн',
            jaccard: 'Жаккар',
            jaro_winkler: 'Джаро — Винклер',
          })}
          <p className={styles.help} id={hint}>
            {properties.algorithm === 'jaccard' || properties.algorithm === 'jaro_winkler'
              ? 'Сходство от 0 до 1. Чем выше значение, тем ближе строки.'
              : 'Чем меньше расстояние, тем ближе строки. 0 означает совпадение.'}{' '}
            Оба поля должны быть текстовыми, до 1024 символов в каждом значении.
          </p>
        </>
      )}
      {component === 'xf.dt.tz' && (
        <>
          <label>
            Часовой пояс
            <input
              name="/properties/timezone"
              required
              placeholder="America/New_York"
              aria-describedby={hint}
              value={String(properties.timezone ?? '')}
              onChange={(e) => onChange('timezone', e.target.value)}
            />
          </label>
          <p className={styles.help} id={hint}>
            Дата означает полночь. Узел переводит местное время в момент, а момент — в местное время
            выбранного пояса. Часовой пояс отчёта не меняется.
          </p>
        </>
      )}
      {dateTrunc && (
        <>
          {choice('unit', 'Период', {
            day: 'День',
            year: 'Год',
            quarter: 'Квартал',
            month: 'Месяц',
            week: 'Неделя',
            hour: 'Час',
            minute: 'Минута',
            second: 'Секунда',
            dayofweek: 'День (dayofweek)',
            isodow: 'День (isodow)',
            dayofyear: 'День (dayofyear)',
            epoch: 'Секунда (epoch)',
          })}
          <p className={styles.help} id={hint}>
            Неделя начинается с понедельника. Для моментов используется UTC.
          </p>
        </>
      )}
      {(component === 'xf.num.log' || component === 'xf.num.power') && (
        <NumericArgument {...props} />
      )}
      {component === 'xf.num.bucketize' && <Bucketize {...props} />}
      {component === 'xf.num.mod' && (
        <>
          <Divisor {...props} />
          {choice('on_precision_loss', 'При нехватке точности', {
            stop: 'Остановить',
            round: 'Округлить',
          })}
          <p className={styles.help} id={hint}>
            Если 38 цифр недостаточно, можно округлить оба числа до деления. Половины округляются от
            нуля. Если делитель станет нулём, расчёт остановится.
          </p>
        </>
      )}
      {component === 'xf.num.round' && (
        <>
          {integer('decimals', 'Точность', -18, 18, '0')}
          <p className={styles.help} id={hint}>
            Введите целое число от −18 до 18. При 0 округляем до целых, при −1 — до десятков, при 2
            — до сотых. Половины округляются от нуля.
          </p>
        </>
      )}
      {epoch && (
        <>
          {choice('mode', 'Направление', {
            to: 'В секунды Unix',
            from: 'Из секунд Unix',
          })}
          <p className={styles.help} id={hint}>
            Секунды отсчитываются от полуночи 1 января 1970 года по UTC.{' '}
            {properties.mode === 'from'
              ? 'Выберите числовое поле. Время округляется до микросекунды.'
              : 'Выберите поле с датой или датой и временем.'}
          </p>
        </>
      )}
      {dateBin && (
        <>
          {integer('count', 'Размер интервала', 1, 100000000, '5')}
          {choice('unit', 'Единица времени', {
            minute: 'Минуты',
            second: 'Секунды',
            hour: 'Часы',
            day: 'Дни',
          })}
          <p className={styles.help} id={hint}>
            По умолчанию 5 минут. Интервалы отсчитываются от полуночи 1 января 1970 года. Для
            моментов используется UTC.
          </p>
        </>
      )}
      {dateAdd && (
        <>
          {integer('amount', 'Количество', -2147483647, 2147483647, '1')}
          {choice('unit', 'Единица времени', intervalUnits)}
          <p className={styles.help} id={hint}>
            Введите целое число. По умолчанию прибавляется 1, отрицательное число сдвигает дату
            назад. Для моментов используется UTC.
          </p>
        </>
      )}
      {dateDiff && (
        <>
          <SourceColumn {...props} field="start_column" label="Начальное поле" />
          <SourceColumn {...props} field="end_column" label="Конечное поле" />
          {choice('unit', 'Единица времени', {
            ...intervalUnits,
            dayofweek: 'Дни (dayofweek)',
            isodow: 'Дни (isodow)',
            dayofyear: 'Дни (dayofyear)',
            epoch: 'Секунды (epoch)',
          })}
          <p className={styles.help} id={hint}>
            Из конечной даты вычитается начальная. Переход через полночь считается за день. Для
            моментов используется UTC.
          </p>
        </>
      )}
      {split &&
        text(
          'separator',
          'Разделитель',
          'Пробелы и переносы строк учитываются. Оставьте пустым, чтобы разбить по символам.',
        )}
      {datePart && (
        <>
          {choice('unit', 'Часть даты', {
            day: 'День месяца',
            month: 'Месяц',
            quarter: 'Квартал',
            year: 'Год',
            week: 'Неделя ISO',
            dayofweek: 'День недели (вс = 0)',
            isodow: 'День недели ISO (вс = 7)',
            dayofyear: 'День года',
            hour: 'Час',
            minute: 'Минута',
            second: 'Секунда',
            epoch: 'Секунды Unix',
          })}
          <p className={styles.help} id={hint}>
            Для моментов используется UTC. Дата без времени означает полночь.
          </p>
        </>
      )}
      {dateTime && (
        <>
          {choice('format', 'Формат', {
            '%Y-%m-%d': '2026-12-28',
            '%d.%m.%Y': '28.12.2026',
            '%d/%m/%Y': '28/12/2026',
            '%Y-%m-%d %H:%M:%S': '2026-12-28 00:15:00',
            '%Y-%m-%dT%H:%M:%S%z': '2026-12-28T00:15:00' + offset,
            '%Y-%m-%d %H:%M:%S%z': '2026-12-28 00:15:00' + offset,
          })}
          <p className={styles.help} id={hint}>
            {formatDate
              ? 'Местное время сохраняется. Моменты выводятся в UTC. Форматы со смещением доступны только для моментов.'
              : 'Без смещения время остаётся местным. Для точного момента укажите смещение ±ЧЧ:ММ. Если значение не подходит, получится NULL.'}
          </p>
        </>
      )}
      {component === 'xf.concat' &&
        text(
          'suffix',
          'Суффикс',
          'Пробелы и переносы строк учитываются. Для NULL получится только суффикс.',
        )}
      {match && (
        <>
          {choice('mode', 'Где искать', {
            contains: 'Содержит',
            starts_with: 'Начинается с',
            ends_with: 'Заканчивается на',
          })}
          {text(
            'needle',
            'Что искать',
            'Буквальный поиск с учётом регистра, пробелов и переносов строк.',
          )}
        </>
      )}
      {component === 'xf.regex.match' &&
        text(
          'pattern',
          'Регулярное выражение',
          'Поиск в любой части строки с учётом регистра. Для всей строки используйте ^ и $, для поиска без учёта регистра добавьте (?i) в начале. Результат логический, NULL сохраняется.',
        )}
      {extract && (
        <>
          {text(
            'pattern',
            'Регулярное выражение',
            'Поиск учитывает регистр. Без совпадения получится пустая строка, NULL сохранится.',
          )}
          <label>
            Номер группы
            <input
              name="/properties/group_index"
              type="number"
              min={0}
              max={9}
              placeholder="0"
              aria-describedby={hint}
              value={String(properties.group_index ?? '')}
              onChange={(e) =>
                onChange('group_index', e.target.value === '' ? undefined : e.target.valueAsNumber)
              }
            />
          </label>
          <p className={styles.help} id={hint}>
            0 — первое совпадение целиком, 1–9 — группа в скобках.
          </p>
          {text(
            'group_names',
            'Имена групп',
            'Введите имена через запятую в порядке групп. Тогда номер не учитывается, а группы попадут в одно поле с именованными частями.',
          )}
        </>
      )}
      {component === 'xf.regex' && (
        <>
          {text(
            'pattern',
            'Регулярное выражение',
            'Заменятся все совпадения с учётом регистра. Для поиска без учёта регистра добавьте (?i) в начале.',
          )}
          {text(
            'replacement',
            'Чем заменить',
            '\\0 — всё совпадение, \\1–\\9 — группы, \\\\ — обратная косая черта. Оставьте пустым, чтобы удалить совпадения. Предел результата — 1 МиБ на ячейку.',
          )}
        </>
      )}
      {component === 'xf.text.replace' && (
        <>
          {text(
            'search',
            'Что искать',
            'Буквальный поиск с учётом регистра, пробелов и переносов строк.',
          )}
          {text(
            'replacement',
            'Чем заменить',
            'Заменятся все совпадения. Оставьте пустым, чтобы удалить их. Предел результата — 1 МиБ на ячейку.',
          )}
        </>
      )}
      {base64 && (
        <>
          {choice('mode', 'Режим', {
            encode: 'Кодировать в Base64',
            decode: 'Декодировать из Base64',
          })}
          <p className={styles.help} id={hint}>
            {properties.mode === 'decode'
              ? 'Нужен стандартный Base64 без пробелов и переносов, со знаками «=» при необходимости. При ошибке Base64 или UTF-8 узел остановится.'
              : 'Текст UTF-8 преобразуется в стандартный Base64. Например, «я» станет «0Y8=».'}
          </p>
        </>
      )}
      {url && (
        <>
          {choice('kind', 'Часть URL', {
            host: 'Хост',
            scheme: 'Схема',
            port: 'Порт',
            path: 'Путь',
            query: 'Строка запроса',
            fragment: 'Фрагмент',
          })}
          <p className={styles.help} id={hint}>
            Подойдут и example.org/news, и /news без хоста. Схема необязательна. Если части нет или
            адрес содержит логин, IPv6 либо нечисловой порт, получится пустая строка.
          </p>
        </>
      )}
      {hash && (
        <>
          {choice('algorithm', 'Алгоритм', {
            md5: 'MD5',
            sha1: 'SHA-1',
            sha256: 'SHA-256',
            hash: 'DuckDB hash',
          })}
          <p className={styles.help} id={hint}>
            {properties.algorithm === 'hash'
              ? 'DuckDB возвращает десятичное число в виде текста даже для NULL. Результат может измениться при обновлении DuckDB.'
              : 'Хеш записывается шестнадцатеричным текстом. NULL остаётся NULL.'}
          </p>
        </>
      )}
      {component === 'xf.format' &&
        text(
          'pattern',
          'Шаблон',
          'Следующие узлы получат текст. «Заказ № %04d» превратит 42 в «Заказ № 0042». Для строки используйте %s, для дробного числа — %.2f. Пустой шаблон даёт пустую строку.',
        )}
      {component === 'xf.case' &&
        choice('mode', 'Регистр', {
          upper: 'Верхний',
          lower: 'Нижний',
          title: 'Каждое слово с заглавной буквы',
        })}
      {component === 'xf.length' &&
        choice('unit', 'Единица длины', {
          characters: 'Символы',
          bytes: 'Байты UTF-8',
        })}
      {component === 'xf.text.repeat' && (
        <>
          {integer('count', 'Число повторов', 0, 1048576, '2')}
          <p className={styles.help} id={hint}>
            По умолчанию 2 повтора. При нуле получится пустая строка. NULL останется NULL. Предел
            результата — 1 048 576 байт UTF-8 на ячейку.
          </p>
        </>
      )}
      {component === 'xf.text.padding' && (
        <>
          <label>
            Длина
            <input
              name="/properties/length"
              type="number"
              required
              min={1}
              max={1024}
              aria-describedby={hint}
              value={String(properties.length ?? '')}
              onChange={(e) =>
                onChange('length', e.target.value === '' ? undefined : e.target.valueAsNumber)
              }
            />
          </label>
          <p className={styles.help} id={hint}>
            От 1 до 1024 кодовых точек Unicode. Длинная строка обрезается с конца при любом выборе
            стороны. NULL останется NULL.
          </p>
          {choice('side', 'Сторона', { left: 'Слева', right: 'Справа' })}
          {text(
            'fill',
            'Заполнитель',
            'Заполнитель повторяется до нужной длины. Оставьте пустым для дополнения пробелами.',
          )}
        </>
      )}
      {component === 'xf.substring' && (
        <>
          <div className={styles.keyPair}>
            {['start', 'length'].map((key) => (
              <label key={key}>
                {key === 'start' ? 'Начальная позиция' : 'Длина'}
                <input
                  name={'/properties/' + key}
                  type="number"
                  min={key === 'start' ? 1 : -2147483647}
                  max={2147483647}
                  aria-describedby={hint}
                  placeholder={key === 'start' ? '1' : 'До конца'}
                  value={String(properties[key] ?? '')}
                  onChange={(e) =>
                    onChange(key, e.target.value === '' ? undefined : e.target.valueAsNumber)
                  }
                />
              </label>
            ))}
          </div>
          <p className={styles.help} id={hint}>
            Символы считаются с 1. Без длины берётся остаток строки, при нуле — пустая строка.
            Отрицательная длина выбирает символы перед начальной позицией.
          </p>
        </>
      )}
      <label>
        Имя результата
        <input
          name="/properties/output_column"
          aria-describedby={outputHint}
          placeholder={placeholder}
          value={String(properties.output_column ?? '')}
          onChange={(e) => onChange('output_column', e.target.value || undefined)}
        />
      </label>
      <p className={styles.help} id={outputHint}>
        {dateDiff ? (
          'Разность добавится справа в поле date_diff, если не указать другое имя. Если одна из дат равна NULL, результат тоже NULL.'
        ) : similarity ? (
          'Справа добавится число. По умолчанию имя состоит из имён полей, алгоритма и слова score через подчёркивания. NULL останется NULL.'
        ) : match || url || base64 ? (
          <>
            Справа добавится {match ? 'логическое' : 'текстовое'} поле. По умолчанию к имени поля
            добавится _{suffix}. NULL останется NULL.
          </>
        ) : hash ? (
          'Хеш добавится справа. По умолчанию к имени исходного поля добавляется _hash. Исходное поле сохранится.'
        ) : (
          <>
            {split ? 'Список' : 'Результат'} попадёт в новое поле справа. Без имени он заменит
            выбранное поле.
          </>
        )}
      </p>
    </>
  );
}

function AggregateColumns({ withColumn = true, ...props }: ListProps & { withColumn?: boolean }) {
  const { properties, onChange } = props;
  return (
    <>
      {withColumn && <SourceColumn {...props} />}
      <label>
        Имя результата
        <input
          required
          name="/properties/output_column"
          value={String(properties.output_column ?? '')}
          onChange={(e) => onChange('output_column', e.target.value)}
        />
      </label>
    </>
  );
}

function Sessionize(props: ListProps) {
  const { columns, properties, onChange } = props;
  const unit = String(properties.gap_unit ?? 'minutes');
  const units = { seconds: 'Секунды', minutes: 'Минуты', hours: 'Часы' };
  const emit = properties.emit_seq !== false;
  function field(key: string, label: string, fallback = '') {
    return (
      <label>
        {label}
        <input
          required
          name={'/properties/' + key}
          list={key === 'time_column' ? columns : undefined}
          value={String(properties[key] ?? fallback)}
          onChange={(e) => onChange(key, e.target.value)}
        />
      </label>
    );
  }
  return (
    <>
      {field('time_column', 'Время события')}
      <p className={styles.help}>
        Новая сессия начинается, если пауза между соседними событиями больше порога. Время без
        часового пояса считается по UTC.
      </p>
      <div className={styles.keyPair}>
        <label>
          Порог паузы
          <input
            required
            type="number"
            step="any"
            min={Number.MIN_VALUE}
            name="/properties/gap"
            value={typeof properties.gap === 'number' ? properties.gap : ''}
            onChange={(e) =>
              onChange('gap', e.target.value === '' ? undefined : e.target.valueAsNumber)
            }
          />
        </label>
        <label>
          Единица времени
          <select
            name="/properties/gap_unit"
            value={unit}
            onChange={(e) => onChange('gap_unit', e.target.value)}
          >
            {!Object.hasOwn(units, unit) && (
              <option disabled value={unit}>
                {unit} · недоступно
              </option>
            )}
            {Object.entries(units).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
      </div>
      {field('session_column', 'Поле номера сессии', 'session_id')}
      <label>
        <input
          type="checkbox"
          name="/properties/emit_seq"
          checked={emit}
          onChange={(e) => onChange('emit_seq', e.target.checked)}
        />
        Нумеровать события в сессии
      </label>
      {emit && field('seq_column', 'Поле номера события', 'session_seq')}
      <Names {...props} property="group_by" />
      <p className={styles.help}>
        До 100 000 строк в каждой группе. Без ключей вся таблица считается одной группой. При равном
        времени учитывается порядок входа. В результате строки остаются на своих местах.
      </p>
    </>
  );
}

function ApproxQuantile(props: ListProps) {
  const { properties, onChange } = props;
  return (
    <>
      <p className={styles.help}>
        Результат приближённый. Укажите уровень от 0 до 1. 0,5 — медиана, 0,95 — 95-й процентиль.
      </p>
      <label>
        Уровень квантиля
        <input
          type="number"
          required
          min={0}
          max={1}
          step="any"
          name="/properties/quantile"
          value={typeof properties.quantile === 'number' ? properties.quantile : ''}
          onChange={(e) =>
            onChange('quantile', e.target.value === '' ? undefined : e.target.valueAsNumber)
          }
        />
      </label>
      <AggregateColumns {...props} />
      <p className={styles.help}>
        Выберите числовое поле. NULL пропускаются. Без ключей вся таблица считается одной группой.
        До 10 000 групп, до 100 000 строк в каждой.
      </p>
      <Names {...props} property="group_by" />
    </>
  );
}

function WindowAggregate(props: ListProps & { component: string }) {
  const { component, properties, onChange } = props;
  const func = String(properties.func ?? '');
  return (
    <>
      <label>
        Функция
        <select
          required
          name="/properties/func"
          value={func}
          onChange={(e) => onChange('func', e.target.value)}
        >
          {!Object.hasOwn(windowFunctions, func) && (
            <option disabled value={func}>
              {func ? func + ' · недоступно' : 'Выберите функцию'}
            </option>
          )}
          {Object.entries(windowFunctions).map(([key, title]) => (
            <option key={key} value={key}>
              {title}
            </option>
          ))}
        </select>
      </label>
      <AggregateColumns {...props} />
      <p className={styles.help}>
        {component === 'xf.cumulative'
          ? 'Укажите порядок расчёта от начала группы до текущей строки включительно.'
          : 'Каждая строка получит итог по всей группе даже при сортировке.'}{' '}
        NULL пропускаются. Порядок строк на выходе сохраняется.
      </p>
      <WindowKeys {...props} />
    </>
  );
}

function WindowOperation(props: ListProps & { component: string }) {
  const { component, properties, onChange } = props;
  const neighbour = component === 'xf.lead' || component === 'xf.lag';
  const key = neighbour ? 'offset' : 'buckets';
  return (
    <>
      <AggregateColumns
        {...props}
        withColumn={neighbour || component === 'xf.first' || component === 'xf.last'}
      />
      {(neighbour || component === 'xf.ntile') && (
        <label>
          {neighbour ? 'Смещение' : 'Число частей'}
          <input
            type="number"
            required
            min={neighbour ? 0 : 1}
            max={100000}
            name={'/properties/' + key}
            value={String(properties[key] ?? '')}
            onChange={(e) =>
              onChange(key, e.target.value === '' ? undefined : e.target.valueAsNumber)
            }
          />
        </label>
      )}
      <p className={styles.help}>
        {windowOperations[component]} {neighbour && 'При смещении 0 берётся текущая строка.'}{' '}
        Порядок строк на выходе сохраняется.
      </p>
      <WindowKeys {...props} />
    </>
  );
}

function WindowKeys(props: ListProps & { component: string }) {
  return (
    <>
      <p className={styles.help}>
        Без ключей группировки вся таблица считается одной группой. В группе до 100 000 строк.
      </p>
      <Names {...props} property="group_by" />
      <RowOrder {...props} />
    </>
  );
}

function RankFilter(props: ListProps) {
  return (
    <>
      <p className={styles.help}>Без ключей группировки отбор идёт по всей таблице.</p>
      <Names {...props} property="group_by" />
      <RowOrder {...props} component="xf.rank.filter" />
    </>
  );
}

function Group({ component, ...props }: ListProps & { component: string }) {
  const subtotal = subtotals.has(component);
  const keys = props.properties.group_by;
  return (
    <>
      <p className={styles.help}>
        {subtotal ? (
          <>
            {component === 'xf.rollup'
              ? 'Подытоги по иерархии ключей от первого к последнему.'
              : 'Подытоги по всем сочетаниям ключей.'}{' '}
            От 1 до 6 ключей, до 100 000 строк с итогами. Имя grouping_id занято. Бит 1 означает
            итог, 0 — исходное значение, включая NULL. Младший бит соответствует последнему ключу.
          </>
        ) : (
          'Без ключей показатели рассчитываются по всей таблице.'
        )}
      </p>
      {subtotal && (!Array.isArray(keys) || !keys.length) && (
        <p className={styles.help}>Добавьте хотя бы один ключ группировки.</p>
      )}
      <Names {...props} property="group_by" max={subtotal ? 6 : undefined} />
      <Aggregations {...props} />
    </>
  );
}

function Distinct(props: ListProps) {
  const { columns, order_by } = props.properties;
  return (
    <>
      <p className={styles.help}>Без ключей удаляются только полные повторы строк.</p>
      <Names {...props} property="columns" />
      <p className={styles.help}>
        Для каждого ключа останется первая строка по возрастанию выбранных полей. NULL идёт в конце.
        Если порядок не задан или значения равны, сравниваются все поля по порядку в таблице.
      </p>
      <Names {...props} property="order_by" />
      {Array.isArray(order_by) &&
        order_by.length > 0 &&
        !(Array.isArray(columns) && columns.length) && (
          <p className={styles.error} role="alert">
            Для порядка выбора добавьте ключевое поле.
          </p>
        )}
    </>
  );
}

function Names({
  columns,
  properties,
  onChange,
  property = 'fields',
  max = property === 'tables' ? 3 : Infinity,
}: ListProps & { property?: keyof typeof lists; max?: number }) {
  const { title, item } = lists[property];
  const path = '/properties/' + property;
  const tables = property === 'tables';
  const action = tables ? 'таблицу' : item.toLowerCase();
  const fields = (properties[property] ?? (tables ? ['', ''] : [])) as string[];
  const names = tables ? fields.filter(Boolean) : fields;
  const id = useId();
  function add() {
    flushSync(() => onChange(property, [...fields, '']));
    document.getElementById(id + '-' + fields.length)?.focus();
  }

  return (
    <>
      <h3>{title}</h3>
      {fields.map((field, index) => {
        const label = action + ' ' + (index + 1);
        const order = orderActions(path, index, fields.length, (delta) => {
          const next = fields.slice();
          next.splice(index, 1);
          next.splice(index + delta, 0, field);
          onChange(property, next);
        });
        return (
          <div className={styles.field} key={index} data-error-anchor>
            <input
              id={id + '-' + index}
              name={path + '/' + index}
              required
              aria-label={item + ' ' + (index + 1)}
              list={columns}
              data-field={index === 0 && (tables || fields.length >= max) ? path : undefined}
              placeholder={tables ? 'Таблица ' + (index + 1) : undefined}
              value={field}
              onChange={(e) =>
                onChange(
                  property,
                  fields.map((item, i) => (i === index ? e.target.value : item)),
                )
              }
            />
            <button aria-label={'Переместить ' + label + ' вверх'} {...order.up}>
              <ArrowUp size={14} />
            </button>
            <button aria-label={'Переместить ' + label + ' вниз'} {...order.down}>
              <ArrowDown size={14} />
            </button>
            <button
              aria-label={'Удалить ' + label}
              {...removeAction(path, index, fields.length, () =>
                onChange(
                  property,
                  fields.filter((_, i) => i !== index),
                ),
              )}
            >
              <Trash2 size={14} />
            </button>
          </div>
        );
      })}
      {new Set(names).size !== names.length && (
        <p className={styles.error}>
          {tables ? 'Укажите каждую таблицу один раз.' : 'Укажите каждое поле один раз.'}
        </p>
      )}
      <button disabled={fields.length >= max} id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} />
        Добавить {action}
      </button>
    </>
  );
}

function Bucketize(props: ListProps) {
  const { properties, onChange } = props;
  const manual = properties.bounds !== undefined;
  const hint = useId();
  const low = properties.low ?? 0;
  const high = properties.high ?? 100;
  const count = properties.buckets ?? 10;
  const badLow = !Number.isFinite(low);
  const badHigh =
    !Number.isFinite(high) || (typeof low === 'number' && typeof high === 'number' && high <= low);
  const badCount =
    typeof count !== 'number' || !Number.isInteger(count) || count < 1 || count > 100;
  const bounds = String(properties.bounds ?? '')
    .split(',')
    .map((part) => numericArgument(part.trim()));
  const labels = String(properties.labels ?? '').split(',');
  const badBounds =
    bounds.length > 100 ||
    bounds.some((n, i) => typeof n !== 'number' || (i > 0 && n <= Number(bounds[i - 1])));
  const badLabels =
    properties.labels !== undefined &&
    (labels.length !== bounds.length + 1 ||
      labels.some((part) => !part.trim() || part.includes('\0')));
  return (
    <>
      <label>
        Разбиение
        <select
          value={manual ? 'manual' : 'equal'}
          onChange={(e) => onChange('mode', e.target.value)}
        >
          <option value="equal">Равные интервалы</option>
          <option value="manual">Ручные пороги</option>
        </select>
      </label>
      {manual ? (
        <>
          <label>
            Пороги
            <input
              required
              name="/properties/bounds"
              aria-describedby={hint}
              aria-invalid={badBounds}
              placeholder="18, 65"
              value={String(properties.bounds)}
              onChange={(e) => onChange('bounds', e.target.value)}
            />
          </label>
          <p id={hint} className={badBounds ? styles.error : styles.help}>
            От 1 до 100 чисел по возрастанию через запятую. Дроби пишите с точкой. Порог входит в
            группу справа.
          </p>
          <label>
            Подписи
            <input
              name="/properties/labels"
              aria-describedby={hint + 'labels'}
              aria-invalid={badLabels}
              placeholder="Дети, Взрослые, Старшие"
              value={String(properties.labels ?? '')}
              onChange={(e) => onChange('labels', e.target.value || undefined)}
            />
          </label>
          <p id={hint + 'labels'} className={badLabels ? styles.error : styles.help}>
            По одной на группу через запятую. Без подписей для порогов 18 и 65 получатся «&lt;18»,
            «18–65», «≥65».
          </p>
        </>
      ) : (
        <>
          <NumberField
            {...props}
            name="low"
            label="Нижняя граница"
            placeholder="0"
            hint={hint}
            invalid={badLow}
          />
          <NumberField
            {...props}
            name="high"
            label="Верхняя граница"
            placeholder="100"
            hint={hint}
            invalid={badHigh}
          />
          <NumberField
            {...props}
            name="buckets"
            label="Число интервалов"
            placeholder="10"
            hint={hint}
            invalid={badCount}
          />
          <p id={hint} className={badLow || badHigh || badCount ? styles.error : styles.help}>
            {(badLow || badHigh) && 'Введите числа. Верхняя граница должна быть больше нижней. '}
            {badCount && 'Введите целое число от 1 до 100. '}
            Интервалы нумеруются с 1. Левая граница входит в интервал. Ниже диапазона получится 0,
            на верхней границе и выше — следующий номер.
          </p>
        </>
      )}
    </>
  );
}
