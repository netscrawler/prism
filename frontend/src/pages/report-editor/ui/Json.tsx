import { CircleAlert } from 'lucide-react';
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { formatJson } from '../../../entities/report-draft';
import { positionCursor } from '../../../shared/ui/code-editor/positionCursor';
import styles from './Editor.module.css';

type Props = {
  value: string;
  applied: string;
  readOnly: boolean;
  hidden: boolean;
  problem?: { message: string; line?: number; column?: number };
  selection?: { offset: number; length: number };
  onChange: (value: string) => void;
};

type Snapshot = {
  value: string;
  start: number;
  end: number;
  direction: HTMLTextAreaElement['selectionDirection'];
};

// Ограничиваем только локальную историю ввода. Последнюю правку можно отменить всегда.
function remember(history: Snapshot[], snapshot: Snapshot) {
  history.push(snapshot);
  let remaining = 16 * 1024 * 1024 - snapshot.value.length;
  for (let i = history.length - 2; i >= 0; i--) {
    remaining -= history[i]!.value.length;
    if (remaining < 0) {
      history.splice(0, i + 1);
      break;
    }
  }
}

export default function Json({
  value,
  applied,
  readOnly,
  hidden,
  problem,
  selection,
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
  const past = useRef<Snapshot[]>([]);
  const future = useRef<Snapshot[]>([]);
  const cursor = useRef<Omit<Snapshot, 'value'>>({ start: 0, end: 0, direction: 'none' });
  const restore = useRef<Snapshot>(null);
  useLayoutEffect(() => {
    if (value === applied && !restore.current) {
      past.current = [];
      future.current = [];
    }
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

  return (
    <div hidden={hidden}>
      {problem && (
        <p className={styles.error} role="alert">
          <CircleAlert size={15} aria-hidden /> <span id="json-error">{problem.message}</span>{' '}
          {line && column && (
            <button
              type="button"
              onClick={() => {
                const field = input.current!;
                field.focus();
                positionCursor(field, { line, column });
                field.scrollIntoView({ block: 'center' });
              }}
            >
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
            const next = (redo ? future : past).current.pop();
            if (!next && value === applied) return;
            event.preventDefault();
            if (!next) return;
            remember((redo ? past : future).current, { value, ...cursor.current });
            restore.current = next;
            onChange(next.value);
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
            remember(past.current, { value, ...cursor.current });
            future.current = [];
            const buffer = next.text === base.text ? applied : raw;
            restore.current = { value: buffer, start, end, direction };
            setLocal({ raw, text: next.text });
            onChange(buffer);
          }}
        />
      </div>
    </div>
  );
}
