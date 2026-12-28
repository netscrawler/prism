import { paletteOptions, lowContrast } from './Palette';
import { VisualChoice } from './VisualChoice';
import { ChartSample } from './ChartSample';
import { ColumnField } from './ColumnField';
import { ItemActions } from './ItemActions';
import styles from './Layout.module.css';
import { useState, useId } from 'react';
import { Confirm } from '../../../../shared/ui/Confirm';
import {
  axisDefaults,
  chartNames,
  chartFields,
  changeChart,
  type ChartBlock,
} from '../../model/layout/chart';
import type { BlockProps } from './fields';
import { Format } from './Format';

const names: Record<string, string> = {
  x: 'Поле X',
  y: 'Поле Y',
  size: 'Размер пузырька',
  label: 'Подпись категории',
  value: 'Значение',
  parent: 'Родительская категория',
  source: 'Источник',
  target: 'Цель',
  split_by: 'Группировать по',
  stacked: 'Накопление',
  horizontal: 'Горизонтальная ориентация',
  series: 'Серии',
  min: 'Минимум',
  max: 'Максимум',
  thresholds: 'Пороги',
  as: 'Вид серии',
  axis: 'Ось серии',
};
const common = [
  'id',
  'type',
  'w',
  'table',
  'kind',
  'title',
  'legend',
  'height',
  'height_px',
  'on_click',
  'formats',
];

export function Chart(props: BlockProps) {
  const { block, set, patch, dictionaries, readOnly, defs } = props;
  const { kind = '', series = [], thresholds = [], formats = {} } = block as ChartBlock;
  const fields = chartFields(block);
  const grouped = fields.includes('split_by');
  const category = fields.includes('stacked');
  const combo = kind === 'combo';
  const [pending, setPending] = useState<ReturnType<typeof changeChart>>();
  const [field, setField] = useState('');
  const bound = new Set(
    [...fields.map((key) => block[key]), ...series.map((s) => s.field)].filter(
      (v): v is string => typeof v === 'string' && !!v,
    ),
  );
  const { colors } = paletteOptions(dictionaries);
  const hintId = useId();
  const kinds =
    defs.block?.oneOf?.find((item) => item.then?.properties?.kind)?.then?.properties?.kind?.enum ??
    [];
  if (
    kind &&
    (!Object.hasOwn(chartNames, kind) ||
      Object.keys(block).some((key) => !common.includes(key) && !fields.includes(key)) ||
      (!combo && series.some((s) => s.as !== undefined || s.axis !== undefined)))
  )
    return <p role="alert">Проверьте поля графика «{String(block.id)}» в JSON.</p>;

  function seriesColor(index: number) {
    const item = series[index]!;
    const automatic = colors[index % colors.length];
    const color = item.color ? colors.find((c) => c.value === item.color) : automatic;
    const low = color && lowContrast(color.hex);
    const mark = (item.as ?? kind) === 'line' ? 'Линия' : 'Серия';
    const title = item.title || item.field || String(index + 1);
    const id = hintId + '-' + index;
    return (
      <>
        <VisualChoice
          label="Цвет серии"
          name={'series/' + index + '/color'}
          value={item.color ?? ''}
          options={[
            { value: '', label: 'Из палитры по порядку', sample: automatic?.sample },
            ...colors,
          ]}
          onChange={(value) => set(['series', index, 'color'], value || undefined)}
          hint={low ? id : undefined}
        />
        {low && (
          <span id={id} role="status" className={styles.contrast}>
            {mark} «{title}»{' '}
            {block.legend && block.legend !== 'none'
              ? 'и её знак в легенде плохо видны'
              : 'плохо видна'}{' '}
            на белом фоне. Выберите более тёмный цвет.
          </span>
        )}
      </>
    );
  }
  function change(next: string, split?: boolean) {
    const update = changeChart(block, next, split);
    Object.assign(
      update.changes,
      axisDefaults({ ...block, ...update.changes }, props.fieldTypes.get(String(block.table))),
    );
    if (update.losses.length) setPending(update);
    else patch([], update.changes);
  }
  function select(
    label: string,
    path: (number | string)[],
    value: unknown,
    options: Record<string, string>,
    empty?: string,
  ) {
    const selected = String(value ?? '');
    return (
      <label>
        {label}
        <select
          name={path.join('/')}
          value={selected}
          required={!empty}
          onChange={(e) => set(path, e.target.value || undefined)}
        >
          <option value="" disabled={!empty}>
            {empty ?? 'Выберите значение'}
          </option>
          {selected && !Object.hasOwn(options, selected) && (
            <option disabled value={selected}>
              {selected} · недоступно
            </option>
          )}
          {Object.entries(options).map(([v, name]) => (
            <option key={v} value={v}>
              {name}
            </option>
          ))}
        </select>
      </label>
    );
  }
  function binding(label: string, path: (number | string)[], value: unknown, optional = false) {
    return (
      <ColumnField
        key={label}
        editor={props}
        label={label}
        path={path}
        value={value}
        optional={optional}
        placeholder={optional ? 'Необязательно' : undefined}
      />
    );
  }
  function number(label: string, path: (number | string)[], value: unknown) {
    return (
      <label>
        {label}
        <input
          name={path.join('/')}
          type="number"
          step="any"
          required
          value={String(value ?? '')}
          onChange={(e) =>
            set(path, e.target.value === '' ? undefined : e.target.valueAsNumber, true)
          }
        />
      </label>
    );
  }
  return (
    <>
      <VisualChoice
        label="Вид графика"
        name="kind"
        value={kind}
        placeholder="Выберите вид"
        onChange={change}
        options={Object.entries(chartNames)
          .filter(([id]) => kinds.includes(id))
          .map(([value, label]) => ({ value, label, sample: <ChartSample kind={value} /> }))}
      />
      <label>
        Заголовок графика
        <input
          name="title"
          value={String(block.title ?? '')}
          onChange={(e) => set(['title'], e.target.value || undefined, true)}
        />
      </label>
      {category && (
        <label>
          Способ задания серий
          <select
            value={grouped ? 'split_by' : 'series'}
            onChange={(e) => change(kind, e.target.value === 'split_by')}
          >
            <option value="series">Отдельные поля</option>
            <option value="split_by">Группировка по полю</option>
          </select>
        </label>
      )}
      {fields
        .filter(
          (key) => !['stacked', 'horizontal', 'series', 'min', 'max', 'thresholds'].includes(key),
        )
        .map((key) =>
          binding(
            names[key]!,
            [key],
            block[key],
            key === 'parent' || (key === 'split_by' && !category),
          ),
        )}
      {fields.includes('series') && (
        <>
          {series.map((item, i) => (
            <fieldset key={i}>
              <legend>Серия {i + 1}</legend>
              {binding('Поле серии', ['series', i, 'field'], item.field)}
              <label>
                Подпись серии
                <input
                  name={'series/' + i + '/title'}
                  value={item.title ?? ''}
                  onChange={(e) => set(['series', i, 'title'], e.target.value || undefined, true)}
                />
              </label>
              {combo && (
                <>
                  {select('Вид серии', ['series', i, 'as'], item.as, {
                    bar: 'Столбцы',
                    line: 'Линия',
                  })}
                  {select('Ось серии', ['series', i, 'axis'], item.axis, {
                    left: 'Слева',
                    right: 'Справа',
                  })}
                </>
              )}
              {seriesColor(i)}
              <ItemActions editor={props} list="series" index={i} />
            </fieldset>
          ))}
          <button
            id="add-series"
            name="series"
            onClick={() =>
              set(
                ['series', series.length],
                combo ? { field: '', as: 'bar', axis: 'left' } : { field: '' },
              )
            }
          >
            Добавить серию
          </button>
        </>
      )}
      {kind === 'gauge' && (
        <>
          <p>Для индикатора нужна ровно одна строка с числовым значением.</p>
          {number('Минимум', ['min'], block.min)}
          {number('Максимум', ['max'], block.max)}
          {typeof block.min === 'number' &&
            typeof block.max === 'number' &&
            block.min >= block.max && <p role="alert">Максимум должен быть больше минимума.</p>}
          {thresholds.map((item, i) => (
            <fieldset key={i}>
              <legend>Порог {i + 1}</legend>
              {number('До значения', ['thresholds', i, 'to'], item.to)}
              <VisualChoice
                label="Цвет порога"
                name={'thresholds/' + i + '/color'}
                value={item.color ?? ''}
                options={colors}
                placeholder="Выберите цвет"
                onChange={(color) => set(['thresholds', i, 'color'], color)}
              />
              <ItemActions editor={props} list="thresholds" index={i} />
            </fieldset>
          ))}
          <button
            id="add-thresholds"
            name="thresholds"
            onClick={() => set(['thresholds', thresholds.length], {})}
          >
            Добавить порог
          </button>
        </>
      )}
      <fieldset>
        <legend>Оформление</legend>
        {select(
          'Легенда',
          ['legend'],
          block.legend,
          { none: 'Скрыть', top: 'Сверху', bottom: 'Снизу', right: 'Справа' },
          'По умолчанию',
        )}
        <label>
          Высота
          <select
            name="height"
            value={block.height_px === undefined ? String(block.height ?? '') : 'custom'}
            onChange={(e) =>
              patch([], { height: e.target.value || undefined, height_px: undefined })
            }
          >
            {block.height_px !== undefined && (
              <option value="custom" disabled>
                {String(block.height_px)} пикс.
              </option>
            )}
            <option value="">По умолчанию</option>
            <option value="s">Малая · S</option>
            <option value="m">Средняя · M</option>
            <option value="l">Большая · L</option>
          </select>
        </label>
        {category &&
          ['stacked', 'horizontal'].map((key) => (
            <label key={key}>
              {names[key]}
              <select
                name={key}
                value={block[key] ? 'yes' : 'no'}
                onChange={(e) => set([key], e.target.value === 'yes' || undefined)}
              >
                <option value="no">Нет</option>
                <option value="yes">Да</option>
              </select>
            </label>
          ))}
        <p>Цвета отчёта не зависят от темы кабинета.</p>
      </fieldset>
      <fieldset>
        <legend>Форматы полей</legend>
        {Object.entries(formats).map(([name, value]) => (
          <fieldset key={name}>
            <legend>{name}</legend>
            {!bound.has(name) && (
              <p role="alert">
                Блок «{String(block.id)}». Поле «{name}» больше не используется. Верните привязку
                или удалите формат.
              </p>
            )}
            <Format {...props} path={['formats', name]} value={value} />
            <button onClick={() => set(['formats', name], undefined)}>
              Удалить формат «{name}»
            </button>
          </fieldset>
        ))}
        <label>
          Поле формата
          <select value={bound.has(field) ? field : ''} onChange={(e) => setField(e.target.value)}>
            <option disabled value="">
              Выберите поле графика
            </option>
            {[...bound].map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </label>
        {Object.hasOwn(formats, field) && <p>Для этого поля уже задан формат.</p>}
        <button
          disabled={!bound.has(field) || Object.hasOwn(formats, field)}
          onClick={() => {
            set(['formats', field], {});
            setField('');
          }}
        >
          Добавить формат
        </button>
      </fieldset>
      {pending && !readOnly && (
        <Confirm
          title="Сменить настройки графика?"
          action="Сменить"
          onCancel={() => setPending(undefined)}
          onConfirm={() => {
            patch([], pending.changes);
            setPending(undefined);
          }}
        >
          В блоке «{String(block.id)}» будут удалены настройки{' '}
          {pending.losses.map((key) => '«' + names[key] + '»').join(', ')}.
        </Confirm>
      )}
    </>
  );
}
