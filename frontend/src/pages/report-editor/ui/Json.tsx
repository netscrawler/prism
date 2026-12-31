import { CircleAlert } from 'lucide-react';
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { formatJson, type Draft } from '../../../entities/report-draft';
import { positionCursor } from '../../../shared/ui/code-editor/positionCursor';
import styles from './Editor.module.css';

type History = NonNullable<Draft['bufferHistory']>;
type Snapshot = History['past'][number];

type Props = {
  value: string;
  applied: string;
  readOnly: boolean;
  hidden: boolean;
  problem?: { message: string; line?: number; column?: number };
  selection?: { offset: number; length: number };
  history?: History;
  onChange: (value: string, history: History) => void;
};

// Ограничиваем только локальную историю ввода. Последнюю правку можно отменить всегда.
function remember(history: Snapshot[], snapshot: Snapshot) {
  let remaining = 16 * 1024 * 1024 - snapshot.value.length;
  for (let i = history.length - 1; i >= 0; i--) {
    remaining -= history[i]!.value.length;
    if (remaining < 0) {
      return [...history.slice(i + 1), snapshot];
    }
  }
  return [...history, snapshot];
}

export default function Json({
  value,
  applied,
  readOnly,
  hidden,
  problem,
  selection,
  history,
  onChange,
}: Props) {
  const input = useRef<HTMLTextAreaElement>(null);
  const gutter = useRef<HTMLPreElement>(null);
  const base = useMemo(() => formatJson(applied), [applied]);
  const [local, setLocal] = useState<{ raw: string; text: string }>();
  const text = useMemo(() => {
    if (value === applied) return base.text;
    return value === local?.raw ? local.text : formatJson(value).text;
  }, [value, applied, base, local]);
  const numbers = useMemo(() => text.split('\n').map((_, i) => i + 1), [text]);
  const { line, column } = problem ?? {};
  // Программная замена текста при форматировании стирает историю textarea.
  const { past = [], future = [] } = history ?? {};
  const cursor = useRef<Omit<Snapshot, 'value'>>({ start: 0, end: 0, direction: 'none' });
  const restore = useRef<Snapshot>(null);
  useLayoutEffect(() => {
    const field = input.current!;
    if (selection) {
      const { offset, length } = selection;
      const start = base.position(offset);
      field.focus();
      field.setSelectionRange(start, length ? base.position(offset + length, true) : start);
    } else if (restore.current) {
      const { start, end, direction } = restore.current;
      field.setSelectionRange(start, end, direction);
    }
    restore.current = null;
  }, [selection, value, applied, base]);

  function focusProblem() {
    if (!line || !column) return;
    const field = input.current!;
    positionCursor(field, { line, column });
    field.focus();
    field.scrollIntoView({ block: 'nearest' });
  }
  useLayoutEffect(focusProblem, [problem]);

  return (
    <div hidden={hidden}>
      {problem && (
        <p className={styles.error} role="alert">
          <CircleAlert size={15} aria-hidden /> <span id="json-error">{problem.message}</span>{' '}
          {line && column && (
            <button type="button" onClick={focusProblem}>
              Перейти к ошибке
            </button>
          )}
        </p>
      )}
      <div className={styles.json}>
        <pre ref={gutter} aria-hidden="true">
          {line ? (
            <>
              {numbers.slice(0, line - 1).join('\n')}
              {line > 1 && '\n'}
              <mark>{line}</mark>
              {line < numbers.length && '\n'}
              {numbers.slice(line).join('\n')}
            </>
          ) : (
            numbers.join('\n')
          )}
        </pre>
        <textarea
          className={styles.source}
          ref={input}
          aria-label="JSON отчёта"
          aria-invalid={!!problem}
          aria-describedby={problem ? 'json-error' : undefined}
          wrap="off"
          onScroll={(event) => {
            gutter.current!.scrollTop = event.currentTarget.scrollTop;
          }}
          style={line ? { backgroundPositionY: `calc(12px + ${line - 1}lh)` } : undefined}
          readOnly={readOnly}
          value={text}
          spellCheck={false}
          autoCorrect="off"
          autoCapitalize="off"
          autoComplete="off"
          onSelect={({ currentTarget: field }) => {
            cursor.current = {
              start: field.selectionStart,
              end: field.selectionEnd,
              direction: field.selectionDirection,
            };
          }}
          onKeyDown={(event) => {
            if (readOnly || event.altKey || !(event.ctrlKey || event.metaKey)) return;
            const redo = event.code === 'KeyY' || (event.code === 'KeyZ' && event.shiftKey);
            if (!redo && event.code !== 'KeyZ') return;
            const next = (redo ? future : past).at(-1);
            if (!next && value === applied) return;
            event.preventDefault();
            if (!next) return;
            const current = { value, ...cursor.current };
            restore.current = next;
            onChange(
              next.value,
              redo
                ? { past: remember(past, current), future: future.slice(0, -1) }
                : { past: past.slice(0, -1), future: remember(future, current) },
            );
          }}
          onChange={({ currentTarget: field }) => {
            const raw = field.value;
            const next = formatJson(raw);
            const collapsed = field.selectionStart === field.selectionEnd;
            const start = next.position(field.selectionStart, collapsed);
            const end = collapsed ? start : next.position(field.selectionEnd, true);
            const direction = field.selectionDirection;
            if (next.text === text) {
              field.value = text;
              field.setSelectionRange(start, end, direction);
              return;
            }
            const buffer = next.text === base.text ? applied : raw;
            restore.current = { value: buffer, start, end, direction };
            setLocal({ raw, text: next.text });
            onChange(buffer, { past: remember(past, { value, ...cursor.current }), future: [] });
          }}
        />
      </div>
    </div>
  );
}
