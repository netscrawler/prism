import { useViewportSize } from '@mantine/hooks';
import { ChevronDown, ChevronUp, Play } from 'lucide-react';
import { useMemo, useRef, useState } from 'react';
import { parameters } from '../model/parameters';
import { useSession } from '../../../entities/session';
import { Parameters } from '../../../features/report-parameters';
import type { PreviewArtifact } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import type { usePreview } from '../model/usePreview';
import { PreviewFrame } from './PreviewFrame';
import styles from './Graph.module.css';

type Props = {
  preview: ReturnType<typeof usePreview>;
  node: string;
  text: string;
  edit: number;
  disabled: boolean;
  tables: string[];
  inputs: string[];
  issues: string[];
};

export function Preview({ preview, node, text, edit, disabled, tables, inputs, issues }: Props) {
  const { attempt, run, values, remember } = preview;
  const me = useSession();
  const form = useMemo(() => {
    if (disabled) return;
    const inputs = parameters(text).previewInputs();
    if (inputs) return { ...inputs, key: JSON.stringify(inputs) };
  }, [text, disabled]);
  const [input, setInput] = useState<string | null>(null);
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
  const stale =
    attempt && (attempt.edit !== edit || attempt.node !== node || attempt.input !== input);
  const busy = attempt?.pending;
  const fields = bottom === 'Поля';
  const controls = form && (form.presets || form.fields.length > 0);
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
              {attempt.node} · {attempt.time} · {attempt.status}
              {stale && ' · Результат устарел'}
            </>
          )}
        </span>
        {node && !disabled && (
          <button
            className={styles.preview}
            disabled={!form || !input || busy}
            onClick={() => {
              if (!input) return;
              setBottom('Результат');
              void run({ node, text, edit, input, time: new Date().toLocaleTimeString('ru-RU') });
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
        {form && (
          <div data-local-key hidden={bottom !== 'Параметры'}>
            <Parameters
              key={form.key}
              zone={me.report_timezone}
              fields={form.fields}
              presets={form.presets}
              defaultPeriod={form.defaultPeriod}
              initial={values?.key === form.key ? values.draft : undefined}
              remember={(draft) => remember({ key: form.key, draft })}
              onSnapshot={setInput}
            />
          </div>
        )}
        {!disabled && node && (!form || !input) && bottom !== 'Параметры' && (
          <p>Проверьте параметры отчёта{form ? ' на вкладке «Параметры»' : ' в свойствах'}.</p>
        )}
        {error && (
          <div role="alert" className={styles.error}>
            {error.message} {error.requestId && <RequestId requestId={error.requestId} />}
            {error.fields?.map((e, i) => (
              <p key={i}>
                {e.path ?? e.field} · {e.message ?? e.code}
              </p>
            ))}
            {(error.canRetry || (attempt?.id && ![403, 404, 410].includes(error.status ?? 0))) && (
              <button disabled={disabled} onClick={() => void run()}>
                {attempt?.id ? 'Повторить чтение' : 'Повторить отправку'}
              </button>
            )}
          </div>
        )}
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

function Tables({ artifact, fields }: { artifact: PreviewArtifact; fields: boolean }) {
  if (!artifact.tables.length) return <p>Нет таблиц</p>;
  return artifact.tables.map(({ name, columns, rows, row_count }) => (
    <table key={name} className={styles.sample}>
      <caption>
        {name} ·{' '}
        {rows.length ? 'Первые ' + rows.length + ' из ' + row_count : 'Нет строк · ' + row_count}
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
