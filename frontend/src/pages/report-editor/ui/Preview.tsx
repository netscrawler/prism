import { useViewportSize } from '@mantine/hooks';
import {
  ChevronDown,
  ChevronUp,
  CircleAlert,
  CircleCheck,
  Play,
  TriangleAlert,
} from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import dialogStyles from '../../../shared/ui/ReportReview.module.css';
import { nodeOutcome } from '../../../entities/run';
import { useSession } from '../../../entities/session';
import { Parameters } from '../../../features/report-parameters';
import type { PreviewArtifact } from '../../../shared/api';
import { isInputError } from '../model/reportIssues';
import { RunIssues } from './RunIssues';
import type { NodePreview } from '../model/usePreview';
import { PreviewFrame } from './PreviewFrame';
import styles from './Graph.module.css';

type Props = {
  preview: NodePreview;
  tables: string[];
  inputs: string[];
  issues: string[];
};

export function Preview({ preview, tables, inputs, issues }: Props) {
  const { attempt, node, disabled, form, stale, start, hint } = preview;
  const [bottom, setBottom] = useState('Результат');
  const { result, error } = attempt ?? {};
  const { height: viewport } = useViewportSize();
  const [manualHeight, setManualHeight] = useState<number>();
  const dragOrigin = useRef(0);
  const min = 76;
  const max = Math.max(min, Math.floor(viewport * 0.45));
  const expanded = result || bottom === 'Параметры' || error;
  const clampHeight = (px: number) => Math.max(min, Math.min(max, Math.round(px)));
  const height = clampHeight(manualHeight ?? (expanded ? viewport * 0.32 : min));
  const fields = bottom === 'Поля';
  const controls = form && (form.presets || form.fields.length > 0);
  const [shownError, setShownError] = useState<typeof error>();
  if (shownError !== error) {
    setShownError(error);
    if (controls && preview.inputErrors?.some(isInputError)) setBottom('Параметры');
  }
  const tabs = ['Результат', 'Поля'];
  if (controls) tabs.push('Параметры');
  if (result?.artifact.html) tabs.push('HTML');
  return (
    <footer>
      {bottom && (
        <div
          className={styles.divider}
          role="separator"
          tabIndex={0}
          aria-label="Высота панели данных"
          aria-orientation="horizontal"
          aria-valuemin={min}
          aria-valuemax={max}
          aria-valuenow={height}
          aria-valuetext={height + ' пикс.'}
          onPointerDown={(event) => {
            if (!event.isPrimary || event.button !== 0) return;
            event.currentTarget.setPointerCapture(event.pointerId);
            dragOrigin.current = event.clientY + height;
          }}
          onPointerMove={(event) => {
            if (event.isPrimary && event.currentTarget.hasPointerCapture(event.pointerId))
              setManualHeight(clampHeight(dragOrigin.current - event.clientY));
          }}
          onKeyDown={(event) => {
            if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
            event.preventDefault();
            setManualHeight(clampHeight(height + (event.key === 'ArrowUp' ? 32 : -32)));
          }}
        />
      )}
      <header>
        {tabs.map((label) => (
          <button
            key={label}
            aria-expanded={bottom === label}
            onClick={() => setBottom(bottom === label ? '' : label)}
          >
            {label}
          </button>
        ))}
        <span role="status">
          {attempt && (
            <>
              Последнее выполнение · {attempt.node} · {attempt.time} · {attempt.status}
              {result &&
                attempt.origins.component === 'xf.approx.quantile' &&
                ' · Приближённый результат'}
              {result?.artifact.sampled && ' · На выборке'}
              {stale && ' · Результат устарел'}
            </>
          )}
        </span>
        {node && !disabled && (
          <button
            className={styles.preview}
            disabled={!start}
            onClick={() => {
              setBottom('Результат');
              void start?.();
            }}
          >
            <Play size={13} aria-hidden />
            Предпросмотр узла
          </button>
        )}
        <code>{node}</code>
        <button
          aria-label={bottom ? 'Свернуть данные' : 'Развернуть данные'}
          onClick={() => setBottom(bottom ? '' : 'Результат')}
        >
          {bottom ? <ChevronDown size={16} /> : <ChevronUp size={16} />}
        </button>
      </header>
      <div hidden={!bottom} className={styles.data} style={{ height }}>
        <PreviewParameters preview={preview} hidden={bottom !== 'Параметры'} />
        {hint && bottom !== 'Параметры' && <p>{hint}</p>}
        {error && <PreviewError preview={preview} />}
        {result?.checks.map((check) => {
          const warned = check.state === 'warned';
          const Icon = warned ? TriangleAlert : CircleCheck;
          return (
            <div
              key={check.node_id}
              role="status"
              style={{ color: warned ? 'var(--warn)' : 'var(--good)' }}
            >
              <Icon size={14} aria-hidden /> {check.node_id} · {nodeOutcome(check)}
            </div>
          );
        })}
        {bottom === 'HTML' && result?.artifact.html ? (
          <PreviewFrame html={result.artifact.html} hashes={result.artifact.script_hashes} />
        ) : (
          bottom !== 'Параметры' && (
            <>
              {result ? (
                <Tables artifact={result.artifact} fields={fields} />
              ) : (
                <>
                  {fields ? 'Входы и таблицы' : 'Выходные таблицы'} ·{' '}
                  <code>{(fields ? inputs : tables).join(', ') || 'Нет таблиц'}</code>
                </>
              )}
              {issues.map((issue, i) => (
                <p key={i} className={styles.error}>
                  {issue}
                </p>
              ))}
            </>
          )
        )}
      </div>
    </footer>
  );
}

function SampleStatus({ sample }: { sample: NonNullable<PreviewArtifact['sample']> }) {
  const [expired, setExpired] = useState(false);
  useLayoutEffect(() => {
    const remaining = Date.parse(sample.expires_at) - Date.now();
    setExpired(remaining <= 0);
    if (remaining <= 0) return;
    const timer = setTimeout(() => setExpired(true), remaining);
    return () => clearTimeout(timer);
  }, [sample.expires_at]);
  return expired ? (
    ' · Срок выборки истёк'
  ) : (
    <>
      {' '}
      · Выборка для обработки · строк — {sample.row_count}
      {sample.truncated && ' · усечена'}
    </>
  );
}

function Tables({ artifact, fields }: { artifact: PreviewArtifact; fields: boolean }) {
  if (!artifact.tables.length) return <p>Нет таблиц</p>;
  return artifact.tables.map(({ name, columns, rows, row_count, input_node_id }) => (
    <table key={JSON.stringify([input_node_id, name])} className={styles.sample}>
      <caption>
        {input_node_id && 'Вход от ' + input_node_id + ' · '}
        {name} ·{' '}
        {rows.length ? 'Первые ' + rows.length + ' из ' + row_count : 'Нет строк · ' + row_count}
        {artifact.sample && <SampleStatus sample={artifact.sample} />}
      </caption>
      <thead>
        <tr>
          {columns.map((c, i) => (
            <th key={i} scope="col" data-type={c.type}>
              <code>{c.name}</code> <small>{c.type}</small>
            </th>
          ))}
        </tr>
      </thead>
      {!fields && (
        <tbody>
          {rows.map((row, i) => (
            <tr key={i}>
              {row.map((v, j) => (
                <td key={j} data-type={columns[j]?.type}>
                  {v === null || v === '' ? <em>{v === null ? 'null' : '""'}</em> : String(v)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      )}
    </table>
  ));
}

export function PreviewParameters({ preview, hidden }: { preview: NodePreview; hidden?: boolean }) {
  const { values, remember, form, setInput } = preview;
  const me = useSession();
  return (
    form && (
      <div data-local-key hidden={hidden}>
        <Parameters
          key={form.key}
          zone={me.report_timezone}
          fields={form.fields}
          presets={form.presets}
          defaultPeriod={form.defaultPeriod}
          initial={values?.key === form.key ? values.draft : undefined}
          remember={(draft) => remember({ key: form.key, draft })}
          onSnapshot={setInput}
          errors={preview.inputErrors}
          errorsFor={preview.attempt?.input}
        />
      </div>
    )
  );
}

export function PreviewError({ preview }: { preview: NodePreview }) {
  const { attempt, disabled, run } = preview;
  const error = attempt?.error;
  const expired = preview.retryExpired;
  if (!error) return null;
  return (
    <div role="alert" className={styles.error}>
      <CircleAlert size={14} aria-hidden />{' '}
      {expired ? (
        'Срок проверки истёк.'
      ) : (
        <RunIssues form={preview.form} text={attempt.text} error={error} />
      )}{' '}
      {attempt.id && error.canRetry !== false && ![403, 404, 410].includes(error.status ?? 0) && (
        <button type="button" disabled={disabled} onClick={() => void run()}>
          Повторить чтение
        </button>
      )}
      {error.canRetry && !expired && (
        <button
          type="button"
          className={dialogStyles.primary}
          disabled={disabled}
          onClick={() => void run()}
        >
          Проверить исходный запрос
        </button>
      )}{' '}
      {!attempt.id && error.canRetry !== undefined && <Link to="/runs">Открыть журнал</Link>}
    </div>
  );
}

export function queryPreview(preview: NodePreview) {
  const { start, hint, attempt, stale } = preview;
  const current = stale ? undefined : attempt;
  const status = hint ?? (attempt?.pending ? attempt.status : current?.status);
  return {
    action: (
      <button
        type="button"
        className={dialogStyles.primary}
        disabled={!start}
        onClick={() => start?.()}
      >
        Выполнить запрос
      </button>
    ),
    result: status && (
      <div className={styles.queryResult}>
        <div role="status">{status}</div>
        {current?.error && <PreviewError preview={preview} />}
        {current?.result && <Tables artifact={current.result.artifact} fields={false} />}
      </div>
    ),
  };
}
