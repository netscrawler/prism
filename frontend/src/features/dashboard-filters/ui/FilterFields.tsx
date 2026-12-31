import type { DashboardFilterField } from '../../../shared/api';
import { validNumber, type Values } from '../model/filters';
import css from './FilterFields.module.css';

type Props = {
  panelName?: (id: string) => string;
  fields: DashboardFilterField[];
  values: Values;
  options: Record<string, string[]>;
  warnings: Record<string, string>;
  loading: boolean;
  onChange: (id: string, value: unknown) => void;
};

const scopes = { dashboard: 'Дашборд', tab: 'Вкладка', group: 'Группа', panel: 'Панель' };

function revealSelection(list: HTMLSelectElement | null) {
  if (!list) return;
  const observer = new ResizeObserver(() => {
    const active = list.selectedOptions[list.selectedOptions.length - 1];
    if (!active || !list.clientHeight) return;
    // scrollIntoView сдвинул бы и страницу при восстановлении фильтров.
    list.scrollTop +=
      active.getBoundingClientRect().top - list.getBoundingClientRect().top - list.clientTop;
  });
  observer.observe(list);
  return () => observer.disconnect();
}

export function FilterFields({
  panelName = (id) => id,
  fields,
  values,
  options,
  warnings,
  loading,
  onChange,
}: Props) {
  function control({ id, type }: DashboardFilterField, description?: string) {
    const value = Object.hasOwn(values, id) ? values[id] : undefined;
    if (type === 'toggle') {
      return (
        <select
          aria-label={id}
          value={String(value ?? '')}
          onChange={({ target }) =>
            onChange(id, target.value === '' ? undefined : target.value === 'true')
          }
        >
          <option value="">Все</option>
          <option value="true">Да</option>
          <option value="false">Нет</option>
        </select>
      );
    }
    if (type === 'single' || type === 'multi') {
      const list = Object.hasOwn(options, id) ? options[id] : undefined;
      const multi = type === 'multi';
      const placeholder = loading ? 'Загрузка…' : !list ? 'Список недоступен' : 'Нет вариантов';
      if (!list?.length)
        return (
          <select aria-label={id} aria-description={description} disabled>
            <option>{placeholder}</option>
          </select>
        );
      // Вариант из запроса может быть пустой строкой.
      const prefix = list.includes('') ? ':' : '';
      const selected = Array.isArray(value) ? value.map((item) => prefix + item) : [];
      return (
        <select
          ref={multi ? revealSelection : undefined}
          aria-label={id}
          aria-description={description}
          multiple={multi}
          size={multi ? 2 : undefined}
          value={multi ? selected : value === undefined ? '' : prefix + String(value)}
          onChange={({ target }) => {
            if (!multi)
              return onChange(id, target.value ? target.value.slice(prefix.length) : undefined);
            const items = Array.from(target.selectedOptions, (item) =>
              item.value.slice(prefix.length),
            );
            onChange(id, items.length ? items : undefined);
          }}
        >
          {!multi && <option value="">Все</option>}
          {list.map((item, index) => (
            <option key={index} value={prefix + item}>
              {item || '(пусто)'}
            </option>
          ))}
        </select>
      );
    }

    const pair = type === 'period' || type === 'range';
    const number = type === 'number' || type === 'range';
    const inputType = number ? 'number' : type === 'text' ? 'text' : 'date';
    const parts = Array.isArray(value) ? value : [value];
    return (pair ? [' от', ' до'] : ['']).map((suffix, index) => (
      <input
        key={suffix}
        aria-label={id + suffix}
        type={inputType}
        aria-invalid={(number && typeof parts[index] === 'string') || undefined}
        placeholder={type === 'range' ? suffix.trim() : undefined}
        step={number ? 'any' : undefined}
        value={parts[index] ?? ''}
        onChange={({ target }) => {
          const next =
            number && validNumber(target.valueAsNumber) ? target.valueAsNumber : target.value;
          const part = target.value === '' ? undefined : next;
          if (!pair) return onChange(id, part);
          const bounds = [parts[0], parts[1]];
          bounds[index] = part;
          onChange(id, bounds.every((item) => item === undefined) ? undefined : bounds);
        }}
      />
    ));
  }
  return (
    <div className={css.fields}>
      {fields.map((field) => {
        const { id, scope, target, exclude } = field;
        const value = values[id];
        const selection =
          field.type === 'multi' && Array.isArray(value)
            ? value.map((item) => item || '(пусто)')
            : [];
        const description = selection.length ? selection.join(', ') : undefined;
        return (
          <div
            key={id}
            className={css.field}
            data-exclusions={exclude?.length || undefined}
            role="group"
            aria-label={'Фильтр ' + id}
          >
            <div>
              {id}
              {description &&
                (selection.length > 2
                  ? ' · Выбрано ' + selection.length
                  : ' — ' + description)}{' '}
              <span>
                · {scopes[scope]}
                {target && ' ' + target}
                {exclude?.length ? ', кроме ' + exclude.map(panelName).join(', ') : ''}
              </span>
            </div>
            <div className={css.controls}>{control(field, description)}</div>
            {(field.type === 'range' || field.type === 'number') &&
              [values[id]].flat().some((part) => typeof part === 'string') && (
                <span role="alert">Число слишком велико для точного ввода.</span>
              )}
            {Object.hasOwn(warnings, id) && <span role="status">{warnings[id]}</span>}
          </div>
        );
      })}
    </div>
  );
}
