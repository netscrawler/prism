import type { UseQueryResult } from '@tanstack/react-query';
import { applyEdits, modify } from 'jsonc-parser';
import { useLayoutEffect, useEffect, useMemo, useRef, useState } from 'react';
import { useSession, useSessionState } from '../../../entities/session';
import type { FieldError } from '../../../shared/api';
import { limitHint } from '../model/schema';
import type { reportSchema } from '../api/reportSchema';
import { graph } from '../model/graph';
import { incompatible, type ReportValues } from '../model/components';
import { Code } from '../../../shared/ui/code-editor/Code';
import { DeliverySettings } from './DeliverySettings';
import { useOptionColumns, type usePreview } from '../model/usePreview';
import { ParameterEditor } from './ParameterEditor';
import styles from './Editor.module.css';
import { codePosition } from './reveal';
import { positionCursor } from '../../../shared/ui/code-editor/positionCursor';

type SettingsValues = Omit<ReportValues, 'parameters'> & {
  active?: boolean;
  default_period?: string;
  evaluation?: string;
  dedup?: boolean;
  history?: { days?: number; max_versions?: number };
  live?: { enabled?: boolean; cache_ttl_minutes?: number };
  parameters?: { name?: string; required?: boolean; default?: unknown }[];
  recipients?: string[];
  crons?: string[];
};
type Props = {
  preview: ReturnType<typeof usePreview>;
  past: string[];
  contracts: UseQueryResult<Awaited<ReturnType<typeof reportSchema>>>;
  creating: boolean;
  issues?: FieldError[];
  edit: number;
  text: string;
  readOnly: boolean;
  target?: { field: string; message: string };
  onMissing: (path: string) => void;
  onCommit: (text: string, group?: string) => void;
};
const periods: Record<string, string> = {
  today: 'Сегодня',
  yesterday: 'Вчера',
  week: 'Предыдущие 7 полных суток',
  month: 'Предыдущий календарный месяц',
};

export default function Settings({
  preview,
  past,
  contracts: { data, error, refetch },
  creating,
  issues,
  edit,
  text,
  readOnly,
  target,
  onMissing,
  onCommit,
}: Props) {
  const { clearFailure } = useSessionState();
  const { report_timezone } = useSession();
  const model = useMemo(() => {
    if (!data) return;
    try {
      const report: SettingsValues = JSON.parse(text);
      const { nodes, optionNodes } = graph(text, data.catalog);
      const warning = incompatible(report, data.schema, data.catalog);
      if (warning) return warning;
      return { nodes, report, optionNodes };
    } catch (e) {
      return e instanceof Error ? e.message : 'Исправьте структуру документа в JSON.';
    }
  }, [data, text]);
  const columns = useOptionColumns(preview, text, typeof model === 'object' ? model : undefined);
  const form = useRef<HTMLFieldSetElement>(null);
  const group = useRef('');
  const [cleared, setCleared] = useState('');
  const handled = useRef<Props['target']>(undefined);
  useLayoutEffect(() => {
    if (!issues?.length || !form.current) return;
    const cleanup: (() => void)[] = [];
    for (const [index, issue] of issues.entries()) {
      const path = (issue.path ?? issue.field ?? '').replace(/^(?:\/dsl)?\/?/, '/');
      const control = form.current.querySelector<HTMLElement>('[name="' + CSS.escape(path) + '"]');
      const container = control?.closest<HTMLElement>('label,section,fieldset');
      if (!control || !container || container.hasAttribute('data-error')) continue;
      if (control.matches('input[type=number][aria-describedby]')) continue;
      const localValidation = control.hasAttribute('aria-invalid');
      container.dataset.error = issue.message ?? 'Проверьте значение.';
      if (!localValidation) control.setAttribute('aria-invalid', 'true');
      control.setAttribute('aria-describedby', 'issue-' + index);
      cleanup.push(() => {
        delete container.dataset.error;
        control.removeAttribute('aria-describedby');
        if (!localValidation) control.removeAttribute('aria-invalid');
      });
    }
    return () => cleanup.forEach((clear) => clear());
  }, [issues, model]);
  useEffect(() => {
    if (!target || target === handled.current || (!data && !error)) return;
    handled.current = target;
    const element = form.current?.querySelector<HTMLElement>(
      '[name="' + CSS.escape(target.field) + '"]',
    );
    if (!element || element.matches(':disabled')) return onMissing(target.field);
    element.focus();
    if (element instanceof HTMLTextAreaElement)
      positionCursor(element, codePosition(target.message));
    element.scrollIntoView({ block: 'center' });
  }, [target, data, error, onMissing]);
  if (error)
    return (
      <div role="alert">
        {error.message}{' '}
        <button
          onClick={() => {
            clearFailure('/api/v1/schema/report');
            clearFailure('/api/v1/components');
            void refetch();
          }}
        >
          Повторить
        </button>
      </div>
    );
  if (!data || !model) return <p role="status">Загружаем схему отчёта…</p>;
  if (typeof model === 'string')
    return <p role="alert">{model} Проверьте документ на вкладке «JSON».</p>;
  const { nodes, report } = model;
  const schema = data.schema.properties!;
  const { uses_period = true, default_period = 'today', parameters = [], evaluation = '' } = report;
  const htmlOutputs = report.nodes?.filter(({ component, properties }) => {
    const formats = properties?.formats;
    return component === 'snk.report' && Array.isArray(formats) && formats.includes('html');
  });
  const inputs = new Set(
    nodes.filter((n) => n.component === 'snk.report').flatMap((n) => n.inputs),
  );
  const tables = nodes.filter((n) => inputs.has(n.id)).flatMap((n) => n.tables);
  const hints = [
    'report',
    'params',
    ...tables.map((t) => 'report[' + JSON.stringify(t) + ']'),
    ...parameters.flatMap((p) => (p.name ? ['params.' + p.name] : [])),
  ];

  function commit(next: string, path?: string) {
    if (path) group.current ||= path + ':' + edit;
    onCommit(next, path ? group.current : undefined);
  }
  function change(key: string, value: unknown, typing = false) {
    const next = applyEdits(text, modify(text, key.split('/'), value, {}));
    commit(next, typing ? key : undefined);
  }
  function toggle(key: string, label: string, checked = false) {
    return (
      <label>
        <input
          type="checkbox"
          name={'/' + key}
          disabled={key === 'active' && creating && !checked}
          checked={checked}
          onChange={(e) => change(key, e.target.checked)}
        />
        {label}
      </label>
    );
  }
  function limit(section: 'live' | 'history', key: string, label: string, current?: number) {
    const rule = schema[section]?.properties?.[key];
    const value = current ?? Number(rule?.default);
    const path = section + '/' + key;
    const invalid =
      issues?.some(
        (issue) => (issue.path ?? issue.field)?.replace(/^(?:\/dsl)?\/?/, '') === path,
      ) ||
      !Number.isInteger(value) ||
      value < Number(rule?.minimum) ||
      value > Number(rule?.maximum);
    return (
      <div>
        <label>
          {label}
          <input
            type="number"
            name={'/' + path}
            required
            min={rule?.minimum}
            max={rule?.maximum}
            value={cleared === path && current === undefined ? '' : value}
            aria-invalid={invalid}
            aria-describedby={key + '-range'}
            onChange={(e) => {
              const empty = e.target.value === '';
              setCleared(empty ? path : '');
              if (empty && current === undefined) return;
              change(path, empty ? undefined : e.target.valueAsNumber, true);
            }}
          />
        </label>
        <p id={key + '-range'} className={invalid ? styles.error : undefined}>
          {limitHint(schema, '/' + path)}
        </p>
      </div>
    );
  }
  return (
    <fieldset
      className={styles.settings}
      ref={form}
      disabled={readOnly}
      onBlur={() => {
        group.current = '';
        setCleared('');
      }}
    >
      <div className={styles.row}>
        {creating ? (
          <div>
            {toggle('active', 'Активен', report.active)}
            <p>Включить можно после первой записи.</p>
          </div>
        ) : (
          toggle('active', 'Активен', report.active)
        )}
        {toggle('uses_period', 'Использовать период', uses_period)}
        <label>
          Период по умолчанию
          <select
            name="/default_period"
            value={default_period}
            disabled={!uses_period}
            onChange={(e) => change('default_period', e.target.value)}
          >
            {!schema.default_period?.enum?.includes(default_period) && (
              <option value={default_period}>{default_period} (неизвестный период)</option>
            )}
            {schema.default_period?.enum?.map((value) => (
              <option key={value} value={value}>
                {periods[value] ?? value}
              </option>
            ))}
          </select>
        </label>
      </div>
      <p>
        {uses_period
          ? 'Расписание использует этот период. Сутки отсчитываются от полуночи в зоне ' +
            report_timezone +
            '. В параметрах доступны period_from и period_to.'
          : 'При запуске период не запрашивается. Расписание работает без периода. Остальные параметры сохраняются.'}
      </p>
      <section>
        <h3>Параметры</h3>
        <ParameterEditor
          columns={columns}
          past={past}
          zone={report_timezone}
          text={text}
          nodes={nodes}
          onCommit={commit}
        />
      </section>
      <section>
        <h3>Доставка</h3>
        <Code
          language="cel"
          required
          name="/evaluation"
          label="Условие доставки (CEL)"
          readOnly={readOnly}
          value={evaluation}
          hints={hints}
          onChange={(value) => change('evaluation', value, true)}
        />
        <p>
          Для отчёта без рассылки оставьте получателей пустыми. Значение true разрешает доставку без
          дополнительного условия, false пропускает её. В report доступны итоговые таблицы, в params
          — параметры.
        </p>
        {toggle('dedup', 'Пропускать повторную доставку', report.dedup)}
        <p>
          Если данные совпадают с последней полностью успешной боевой доставкой, отчёт повторно не
          отправляется.
        </p>
        <DeliverySettings
          recipients={report.recipients ?? []}
          crons={report.crons ?? []}
          blocked={parameters.some((p) => p.required && p.default === undefined)}
          onChange={change}
        />
      </section>
      <section>
        <h3>Живой режим и история</h3>
        <p>
          {htmlOutputs?.length ? (
            <span>
              Выходы с HTML — <code>{htmlOutputs.map((node) => node.id).join(', ')}</code>.{' '}
            </span>
          ) : (
            'Без HTML вкладка «Сейчас» не появится. На вкладке «Макет» добавьте HTML в форматы выхода. '
          )}
          {!report.live?.enabled && 'Для «Сейчас» включите живой режим. '}
          Для просмотра «Сейчас» нужны активный отчёт и право запуска. Однократный просмотр по
          макету работает и без HTML.
        </p>
        <div className={styles.row}>
          {toggle('live/enabled', 'Живой режим', report.live?.enabled)}
          {limit('live', 'cache_ttl_minutes', 'Срок кэша, мин', report.live?.cache_ttl_minutes)}
          {limit('history', 'days', 'Хранить дней', report.history?.days)}
          {limit('history', 'max_versions', 'Максимум версий', report.history?.max_versions)}
        </div>
        <p>
          Пока срок кэша не истёк, «Сейчас» может повторно показать результат для тех же параметров
          и периода.
        </p>
        <p>
          История хранит HTML-версии каждого выхода после рассылок. Просмотр не добавляет версий.
          При превышении любого из двух ограничений старые версии удаляются, ссылки на них перестают
          работать.
        </p>
      </section>
    </fieldset>
  );
}
