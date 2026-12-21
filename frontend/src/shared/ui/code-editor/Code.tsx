import { useCompletion, type Complete } from './useCompletion';
import { positionCursor } from './positionCursor';
import { Maximize2 } from 'lucide-react';
import { type ReactNode, useId, useEffect, useLayoutEffect, useRef, useState } from 'react';
import styles from './Code.module.css';

export type CodeExtras = { action: ReactNode; result: ReactNode };

type Props = {
  complete?: Complete;
  extras?: CodeExtras;
  required?: boolean;
  name?: string;
  language: 'sql' | 'lua' | 'cel';
  label: string;
  description?: string;
  value: string;
  onChange: (value: string) => void;
  hints: string[];
  readOnly: boolean;
  error?: { line: number; column: number; message?: string };
};

export function Code(props: Props) {
  const { label, value, onChange, readOnly, error } = props;
  const descriptionId = useId();
  const required = props.required ?? props.language !== 'cel';
  const dialog = useRef<HTMLDialogElement>(null);
  const expand = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [tokens, setTokens] = useState<typeof import('./tokens')>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (error) setOpen(true);
  }, [error]);
  useLayoutEffect(() => {
    if (!open) return;
    const element = dialog.current!;
    element.showModal();
    return () => element.close();
  }, [open]);
  useEffect(() => {
    if (!open || tokens) return;
    setFailed(false);
    import('./tokens').then(setTokens, () => setFailed(true));
  }, [open, tokens]);
  return (
    <section className={styles.code}>
      <span>
        {label}
        {required ? ' *' : ''}
      </span>
      {props.description && <p id={descriptionId}>{props.description}</p>}
      <textarea
        required={required}
        name={props.name}
        data-code=""
        aria-label={label}
        aria-describedby={props.description ? descriptionId : undefined}
        spellCheck={false}
        rows={4}
        readOnly={readOnly}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
      <button
        ref={expand}
        type="button"
        aria-label={'Развернуть ' + label}
        onClick={() => setOpen(true)}
      >
        <Maximize2 size={14} />
      </button>
      {open && (
        <dialog
          className={styles.dialog}
          aria-label={label}
          ref={dialog}
          onClose={() => {
            setOpen(false);
            expand.current?.focus();
          }}
        >
          <div className={styles.bar}>
            <h3>{label}</h3>
            {!tokens && (
              <span role="status">
                {failed
                  ? 'Подсветка недоступна. Закройте и снова откройте редактор для повтора.'
                  : 'Загружаем подсветку…'}
              </span>
            )}
            {props.extras?.action}
            <button type="button" onClick={() => dialog.current?.close()}>
              Свернуть
            </button>
          </div>
          <Expanded {...props} required={required} tokenize={tokens?.tokenize} />
          {props.extras?.result}
        </dialog>
      )}
    </section>
  );
}

function Expanded({
  required,
  label,
  language,
  value,
  onChange,
  readOnly,
  error,
  hints,
  complete,
  tokenize,
}: Props & { tokenize?: typeof import('./tokens').tokenize }) {
  const errorId = useId();
  const input = useRef<HTMLTextAreaElement>(null);
  function insert(text: string) {
    const field = input.current!;
    field.focus();
    // Браузер включает вставку в локальную историю ввода.
    if (!document.execCommand('insertText', false, text)) {
      field.setRangeText(text, field.selectionStart, field.selectionEnd, 'end');
      onChange(field.value);
    }
  }
  const completion = useCompletion(input, value, readOnly ? undefined : complete, insert);
  const numbers = useRef<HTMLPreElement>(null);
  const preview = useRef<HTMLPreElement>(null);
  const lines = value.split(/\r\n|\r|\n/);
  const tokens = tokenize?.(value, language);
  function syncScroll() {
    const field = input.current!;
    numbers.current!.scrollTop = field.scrollTop;
    preview.current?.scrollTo(field.scrollLeft, field.scrollTop);
  }
  useLayoutEffect(syncScroll, [tokenize]);
  useEffect(() => {
    const field = input.current!;
    field.focus();
    if (error) positionCursor(field, error);
  }, [error]);
  return (
    <>
      {error?.message && (
        <div role="alert" id={errorId}>
          {error.message}
        </div>
      )}
      <div className={styles.editor}>
        <pre aria-hidden ref={numbers} className={styles.numbers}>
          {lines.map((_, i) => i + 1).join('\n')}
        </pre>
        {tokens && (
          <pre aria-hidden ref={preview}>
            {tokens.map((row, i) => (
              <div key={i}>
                {row.map(({ offset, type }, j) => (
                  <span key={j} data-token={type.split('.')[0]}>
                    {lines[i]!.slice(offset, row[j + 1]?.offset)}
                  </span>
                ))}
                {'\n'}
              </div>
            ))}
          </pre>
        )}
        <textarea
          ref={input}
          aria-invalid={error ? true : undefined}
          aria-describedby={error?.message ? errorId : undefined}
          required={required}
          data-code=""
          aria-label={label}
          spellCheck={false}
          wrap="off"
          readOnly={readOnly}
          value={value}
          {...completion.props}
          onChange={(e) => {
            completion.changed(e.currentTarget);
            onChange(e.target.value);
          }}
          onScroll={syncScroll}
        />
        {completion.list}
      </div>
      {!!hints.length && (
        <div role="group" aria-label="Подсказки" className={styles.hints}>
          {[...new Set(hints)].map((hint) => (
            <button type="button" key={hint} disabled={readOnly} onClick={() => insert(hint)}>
              {hint}
            </button>
          ))}
        </div>
      )}
    </>
  );
}
