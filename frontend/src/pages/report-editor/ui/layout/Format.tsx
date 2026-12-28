import { escapeSegment } from '../reveal';
import { useState } from 'react';
import { Confirm } from '../../../../shared/ui/Confirm';
import type { BlockProps } from './fields';

const formats: Record<string, string> = {
  number: 'Число',
  integer: 'Целое число',
  percent: 'Проценты',
  money: 'Деньги',
  date: 'Дата',
  datetime: 'Дата и время',
  duration: 'Длительность',
  text: 'Текст',
};
export function formatName(value: string) {
  return Object.hasOwn(formats, value) ? formats[value] : value;
}

const dates: Record<string, string> = {
  short: 'Короткая дата',
  long: 'Полная дата',
  month: 'Месяц',
  time: 'Время',
  datetime: 'Дата и время',
};
const scales: Record<string, string> = {
  1: 'Без изменения',
  0.001: 'В тысячах',
  0.000001: 'В миллионах',
  100: 'Доля в процентах (×100)',
};

function options(kind: string) {
  const numeric = ['number', 'integer', 'money', 'percent', ''].includes(kind);
  return {
    decimals: numeric,
    scale: numeric,
    currency: kind === 'money',
    date_style: !kind || kind === 'date' || kind === 'datetime',
  };
}

type Props = BlockProps & { value: Record<string, unknown>; path: (string | number)[] };

export function Format({ defs, value, path, set, patch }: Props) {
  const [pending, setPending] = useState<string>();
  const prefix = path.map((key) => escapeSegment(String(key)) + '/').join('');
  const schema = defs.column?.properties;
  if (!schema?.format?.enum) return <p role="alert">Схема формата недоступна.</p>;
  const kind = String(value.format ?? '');
  const show = options(kind);
  function change(next: string, confirmed = false) {
    const changes: Record<string, unknown> = { format: next || undefined };
    for (const [key, allowed] of Object.entries(options(next))) {
      if (
        value[key] !== undefined &&
        (!allowed || (key === 'scale' && value.scale === 100 && next !== 'percent'))
      )
        changes[key] = undefined;
    }
    if (!confirmed && Object.keys(changes).length > 1) return setPending(next);
    setPending(undefined);
    patch(path, changes);
  }
  function select(key: string, label: string, empty: string, names: Record<string, string>) {
    return (
      <label>
        {label}
        <select
          name={prefix + key}
          value={String(value[key] ?? '')}
          onChange={(event) => {
            const next = event.target.value;
            if (key === 'format') return change(next);
            const selected = key === 'scale' ? Number(next) : next;
            set([...path, key], next === '' ? undefined : selected);
          }}
        >
          <option value="">{empty}</option>
          {schema?.[key]?.enum
            ?.map(String)
            .filter((v) => key !== 'scale' || v !== '100' || kind === 'percent')
            .map((v) => (
              <option key={v} value={v}>
                {names[v] ?? v}
              </option>
            ))}
        </select>
      </label>
    );
  }
  return (
    <>
      {select('format', 'Формат значения', 'По типу поля', formats)}
      {pending !== undefined && (
        <Confirm
          title="Сменить формат?"
          action="Сменить"
          onCancel={() => setPending(undefined)}
          onConfirm={() => change(pending, true)}
        >
          Несовместимые настройки значения будут удалены. Подписи и замена пустого значения
          сохранятся.
        </Confirm>
      )}
      {kind === 'percent' && (
        <p>
          Без дополнительного масштаба 0.12 отображается как 12 %. Вводите долю, умножать её на 100
          не нужно.
        </p>
      )}
      {show.currency && select('currency', 'Валюта', 'По умолчанию (RUB)', {})}
      {show.date_style && select('date_style', 'Стиль даты', 'По умолчанию', dates)}
      {show.decimals && (
        <label>
          Знаков после запятой
          <input
            name={prefix + 'decimals'}
            type="number"
            min={schema.decimals?.minimum}
            max={schema.decimals?.maximum}
            placeholder="По умолчанию"
            value={String(value.decimals ?? '')}
            onChange={(e) =>
              set(
                [...path, 'decimals'],
                e.target.value === '' ? undefined : e.target.valueAsNumber,
                true,
              )
            }
          />
        </label>
      )}
      {show.scale && select('scale', 'Масштаб', 'По умолчанию', scales)}
      {Object.entries({
        prefix: 'Префикс',
        suffix: 'Суффикс',
        null_text: 'Вместо пустого значения',
      }).map(([key, label]) => (
        <label key={key}>
          {label}
          <input
            name={prefix + key}
            value={String(value[key] ?? '')}
            onChange={(e) => set([...path, key], e.target.value || undefined, true)}
          />
        </label>
      ))}
    </>
  );
}
