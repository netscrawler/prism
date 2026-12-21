import { escapeSegment } from '../reveal';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { readCatalog, readReport } from '../../../../entities/report';
import { useSessionState } from '../../../../entities/session';
import { Confirm } from '../../../../shared/ui/Confirm';
import { pages } from '../../../../shared/api';
import { fieldIssue, validAddress } from '../../model/layout/click';
import { Code } from '../../../../shared/ui/code-editor/Code';
import type { BlockProps } from './fields';
import styles from './Layout.module.css';

const labels: Record<string, string> = {
  filter: 'Фильтр',
  open_report: 'Открыть отчёт',
  url: 'Открыть ссылку',
};

type Action = {
  action?: string;
  param?: string;
  field?: string;
  report?: string;
  params?: Record<string, string>;
  url?: string;
};

function useDestination(name: string | undefined, current?: string) {
  const { version } = useSessionState();
  const options = { retry: false, gcTime: 0 };
  const catalog = useQuery({
    ...options,
    queryKey: ['click-reports', version],
    enabled: name !== undefined,
    queryFn: ({ signal }) =>
      pages(async (query) => ({
        data: await readCatalog({ ...query, archived: false }, true, signal),
      })),
  });
  const choices = (catalog.error ? [] : (catalog.data ?? [])).filter(
    (r) => r.name !== current && !('archived' in r && r.archived),
  );
  const target = choices.find((r) => r.name === name);
  const detail = useQuery({
    ...options,
    queryKey: ['click-parameters', version, target?.id, name],
    enabled: !!target,
    queryFn: async ({ signal }) => {
      const result = await readReport(target!.id, true, signal);
      if (result.archived || result.name !== name) throw new Error('Отчёт недоступен.');
      return result.parameters;
    },
  });
  return {
    choices,
    loading: catalog.isFetching || detail.isFetching,
    failed: catalog.error || detail.error,
    missing: !!name && !!catalog.data && !catalog.error && !target,
    parameters: detail.error ? undefined : detail.data,
  };
}

export function Click({
  block,
  set,
  fieldTypes,
  report,
  readOnly,
  fieldsByTable,
  defs,
}: BlockProps) {
  const {
    action = '',
    param = '',
    field = '',
    report: name = '',
    params = {},
    url = '',
  } = (block.on_click ?? {}) as Action;
  const [pending, change] = useState<string>();
  const target = useDestination(action === 'open_report' ? name : undefined, report.name);
  const table = String(block.table ?? '');
  const types = fieldTypes.get(table);
  const parameters = action === 'filter' ? (report.parameters ?? []) : target.parameters;
  const available = new Map(
    parameters?.flatMap((p) => (p.name ? [[p.name, p.type] as const] : [])),
  );
  const actions = defs.onClick?.oneOf?.map((v) => v.then?.properties?.action?.const);
  if (
    !actions ||
    (block.on_click !== undefined &&
      (!action || !Object.hasOwn(labels, action) || !actions.includes(action)))
  )
    return <p role="alert">Проверьте действие блока в JSON.</p>;
  function replace(next: string) {
    change(undefined);
    set(
      ['on_click'],
      next === 'open_report'
        ? { action: next, report: '', params: {} }
        : next
          ? { action: next }
          : undefined,
    );
  }
  function binding(key: string, value: string) {
    const filter = action === 'filter';
    const issue =
      parameters && key && !available.has(key)
        ? 'Параметр «' + key + '» не объявлен.'
        : fieldIssue(types, value, available.get(key));
    return (
      <div key={key}>
        <label>
          {filter ? 'Поле фильтра' : 'Поле для ' + key}
          <input
            list="block-fields"
            name={filter ? 'on_click/field' : 'on_click/params/' + escapeSegment(key)}
            required={filter}
            value={value}
            aria-invalid={!!issue}
            placeholder={filter ? 'Имя поля' : 'Не передавать'}
            onChange={(e) =>
              set(
                filter ? ['on_click', 'field'] : ['on_click', 'params', key],
                e.target.value || undefined,
                true,
              )
            }
          />
        </label>
        {issue && (
          <span className={styles.error} role="alert">
            Блок «{String(block.id)}». {issue}
          </span>
        )}
      </div>
    );
  }
  return (
    <fieldset>
      <legend>Действие по клику</legend>
      <label>
        Действие
        <select
          name="on_click/action"
          data-field="on_click"
          value={action}
          onChange={(e) => (action ? change(e.target.value) : replace(e.target.value))}
        >
          <option value="">Без действия</option>
          {actions.map(
            (id) =>
              typeof id === 'string' &&
              Object.hasOwn(labels, id) && (
                <option key={id} value={id}>
                  {labels[id]}
                </option>
              ),
          )}
        </select>
      </label>
      {action === 'filter' && (
        <>
          <label>
            Параметр фильтра
            <select
              required
              name="on_click/param"
              value={param}
              onChange={(e) => set(['on_click', 'param'], e.target.value)}
            >
              <option disabled value="">
                Выберите параметр
              </option>
              {param && !available.has(param) && (
                <option disabled value={param}>
                  {param}
                </option>
              )}
              {Array.from(available, ([key, type]) => (
                <option key={key} value={key}>
                  {key} · {type}
                </option>
              ))}
            </select>
          </label>
          {!available.size && <p>Добавьте параметр в настройках отчёта.</p>}
          {binding(param, field)}
        </>
      )}
      {action === 'open_report' && (
        <>
          <label>
            Целевой отчёт
            <select
              required
              name="on_click/report"
              value={name}
              onChange={(e) => set(['on_click', 'report'], e.target.value)}
            >
              <option disabled value="">
                Выберите отчёт
              </option>
              {name && !target.choices.some((item) => item.name === name) && (
                <option disabled value={name}>
                  {name}
                </option>
              )}
              {target.choices.map((item) => (
                <option key={item.id} value={item.name}>
                  {item.title} · {item.name}
                </option>
              ))}
            </select>
          </label>
          {target.loading ? (
            <p role="status">Загрузка…</p>
          ) : target.failed || target.missing ? (
            <p role="alert">Не удалось получить отчёт или его параметры. Проверьте доступ.</p>
          ) : !target.choices.length ? (
            <p>Нет других доступных отчётов.</p>
          ) : (
            parameters?.length === 0 && <p>У отчёта нет параметров.</p>
          )}
          {Array.from(new Set([...available.keys(), ...Object.keys(params)]), (key) =>
            binding(key, Object.hasOwn(params, key) ? params[key]! : ''),
          )}
        </>
      )}
      {action === 'url' && (
        <>
          <Code
            label="Адрес ссылки"
            language="cel"
            required
            readOnly={readOnly}
            name="on_click/url"
            value={url}
            hints={[
              'row',
              ...(fieldsByTable.get(table) ?? []).map((key) => 'row[' + JSON.stringify(key) + ']'),
            ]}
            onChange={(value) => set(['on_click', 'url'], value, true)}
          />
          <p>
            Подстановки CEL по строке, например <code>{'https://example.org/?id=${row.id}'}</code>
          </p>
          {url && !validAddress(url) && (
            <span role="alert" className={styles.error}>
              Укажите адрес HTTP или HTTPS.
            </span>
          )}
        </>
      )}
      {pending !== undefined && !readOnly && (
        <Confirm
          title={pending ? 'Сменить действие?' : 'Удалить действие?'}
          action={pending ? 'Сменить' : 'Удалить'}
          onConfirm={() => replace(pending)}
          onCancel={() => change(undefined)}
        >
          Настройки текущего действия блока «{String(block.id)}» будут удалены.
        </Confirm>
      )}
    </fieldset>
  );
}
