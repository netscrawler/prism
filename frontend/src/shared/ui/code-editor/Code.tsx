import { useCompletion, type Complete, type LocalCompletion } from './useCompletion';
import { positionCursor } from './positionCursor';
import { Maximize2, Play, Square } from 'lucide-react';
import {
  type ReactNode,
  useMemo,
  useId,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { analyzeLua, apiError } from '../../api';
import { diagnosticPosition } from '../../api/fields';
import { CommandError } from '../CommandError';
import { LuaTrial, type TrialDraft } from './LuaTrial';
import styles from './Code.module.css';

export type CodeExtras = { action: ReactNode; result: ReactNode };

type Props = {
  complete?: Complete;
  local?: LocalCompletion;
  sql?: {
    dialect: 'postgres' | 'duckdb';
    format: (text: string) => string;
    library?: (selection: () => string, insert: (text: string) => void) => ReactNode;
    run?: (text: string) => void;
    cancel?: () => void;
  };
  extras?: CodeExtras;
  trial?: 'draft' | TrialDraft;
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
  const opener = useRef<HTMLButtonElement>(null);
  const small = useRef<HTMLTextAreaElement>(null);
  const large = useRef<HTMLTextAreaElement>(null);
  const [open, setOpen] = useState(false);
  const [tokens, setTokens] = useState<typeof import('./tokens')>();
  const [trial, setTrial] = useState(false);
  const [copy, setCopy] = useState<string>();
  const library = props.trial === 'draft' ? undefined : props.trial;
  const local = library && readOnly && trial;
  const text = local ? (copy ?? value) : value;
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (error) {
      opener.current = expand.current;
      setOpen(true);
    }
  }, [error]);
  useLayoutEffect(() => {
    if (!open) {
      opener.current?.focus();
      opener.current = null;
      return;
    }
    const element = dialog.current!;
    element.showModal();
    if (small.current) copySelection(small.current, large.current!);
    return () => element.close();
  }, [open]);
  const dialect = props.sql?.dialect;
  useEffect(() => {
    if ((!open && props.language !== 'lua' && !dialect) || tokens) return;
    setFailed(false);
    import('./tokens').then(setTokens, () => setFailed(true));
  }, [open, tokens, props.language, dialect]);
  const expandButton = (
    <button
      ref={expand}
      type="button"
      aria-label={'Развернуть ' + label}
      onClick={(event) => {
        opener.current = event.currentTarget;
        setOpen(true);
      }}
    >
      <Maximize2 size={14} />
    </button>
  );
  return (
    <section className={styles.code}>
      <span>
        {label}
        {required ? ' *' : ''}
      </span>
      {failed && !open && (props.language === 'lua' || props.sql) && (
        <span role="status">Подсветка недоступна. Разверните редактор для повтора.</span>
      )}
      {props.description && <p id={descriptionId}>{props.description}</p>}
      {props.language === 'lua' || props.local ? (
        <Editor
          {...props}
          required={required}
          compact
          tokens={tokens}
          input={small}
          descriptionId={props.description ? descriptionId : undefined}
          readOnly={open || readOnly}
        >
          {expandButton}
          {library && (
            <button
              type="button"
              aria-haspopup="dialog"
              hidden={open}
              onClick={(event) => {
                opener.current = event.currentTarget;
                setTrial(true);
                setOpen(true);
              }}
            >
              Выполнить скрипт
            </button>
          )}
        </Editor>
      ) : (
        <>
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
          {expandButton}
        </>
      )}
      {open && (
        <dialog
          className={styles.dialog}
          aria-label={label}
          ref={dialog}
          onChange={local ? (e) => e.stopPropagation() : undefined}
          onClose={() => {
            if (small.current && !local) copySelection(large.current!, small.current);
            setOpen(false);
            setTrial(false);
            setCopy(undefined);
          }}
        >
          <Editor
            {...props}
            required={required}
            tokens={tokens}
            input={large}
            readOnly={readOnly && !local}
            value={text}
            onChange={local ? setCopy : onChange}
          >
            <h3>{label}</h3>
            {!tokens && (
              <span role="status">
                {failed
                  ? 'Подсветка недоступна. Закройте и снова откройте редактор для повтора.'
                  : 'Загружаем подсветку…'}
              </span>
            )}
            {props.extras?.action}
            {props.trial && (
              <button type="button" aria-expanded={trial} onClick={() => setTrial(!trial)}>
                {library && readOnly ? 'Пробная копия' : 'Данные для пробы'}
              </button>
            )}
          </Editor>
          {props.extras?.result}
          {local && <span>Изменения копии исчезнут при закрытии редактора.</span>}
          {props.trial && trial && <LuaTrial code={text} draft={library} />}
        </dialog>
      )}
    </section>
  );
}

function copySelection(from: HTMLTextAreaElement, to: HTMLTextAreaElement) {
  to.setSelectionRange(from.selectionStart, from.selectionEnd, from.selectionDirection);
  to.scrollTop = from.scrollTop;
  to.scrollLeft = from.scrollLeft;
}

function Editor({
  children,
  compact,
  descriptionId,
  name,
  required,
  label,
  language,
  value,
  onChange,
  readOnly,
  error,
  hints,
  complete,
  local,
  sql,
  tokens: monaco,
  input,
}: Props & {
  children: ReactNode;
  compact?: boolean;
  descriptionId?: string;
  tokens?: typeof import('./tokens');
  input: React.RefObject<HTMLTextAreaElement | null>;
}) {
  const errorId = useId();

  function insert(text: string) {
    const field = input.current!;
    field.focus();
    // Браузер включает вставку в локальную историю ввода.
    if (!document.execCommand('insertText', false, text)) {
      field.setRangeText(text, field.selectionStart, field.selectionEnd, 'end');
      onChange(field.value);
    }
  }
  const lua = language === 'lua' && !readOnly;
  const provider = lua ? 'lua' : (complete ?? (local && 'sql'));
  const completion = useCompletion(input, value, readOnly ? undefined : provider, local, insert);
  const formatRequest = useRef<AbortController | null>(null);
  const [failure, setFailure] = useState<ReturnType<typeof apiError>>();
  useLayoutEffect(() => {
    setFailure(undefined);
    return () => formatRequest.current?.abort();
  }, [value, lua]);
  async function format() {
    formatRequest.current?.abort();
    const controller = new AbortController();
    formatRequest.current = controller;
    const field = input.current!;
    const code = field.value;
    const result = await analyzeLua({
      body: { code, format: true },
      signal: controller.signal,
    }).catch(() => undefined);
    if (controller.signal.aborted || field.value !== code) return;
    if (!result?.data) {
      const problem = apiError(result ?? { error: undefined });
      if (problem.status === 413)
        problem.message =
          'Слишком большой запрос. Уменьшите код. Лимит тела запроса — не более 256 КиБ с учётом настроек HTTP.';
      else if (!problem.status || problem.status >= 500)
        problem.message = 'Форматирование недоступно. Проверьте код и повторите попытку.';
      setFailure(problem);
      return;
    }
    setFailure(undefined);
    const formatted = result.data.formatted;
    if (formatted !== undefined && formatted !== code) {
      field.select();
      insert(formatted);
    }
  }
  const diagnostic = completion.diagnostic;
  const savedError =
    !compact && language === 'lua' && error?.message
      ? diagnosticPosition(error.message)
      : undefined;
  const issue = savedError ? error : diagnostic;
  const column = savedError?.hasColumn ? savedError.column : undefined;
  const message =
    (!compact ? error?.message : undefined) ??
    (diagnostic && `Строка ${diagnostic.line}: ${diagnostic.message}`);
  function selectedText() {
    const field = input.current!;
    return field.value.slice(field.selectionStart, field.selectionEnd);
  }
  function runSQL() {
    const field = input.current!;
    if (sql?.run) {
      sql.run(selectedText() || field.value);
      field.closest('dialog')?.close();
    }
  }
  function formatSQL() {
    const field = input.current!;
    const formatted = sql!.format(field.value);
    if (formatted !== field.value) {
      field.select();
      insert(formatted);
    }
  }
  const bar = (
    <div className={styles.bar}>
      {children}
      {sql && (
        <>
          <button
            type="button"
            disabled={readOnly}
            title="Shift+Alt+F"
            aria-keyshortcuts="Shift+Alt+F"
            onClick={formatSQL}
          >
            Форматировать
          </button>
          {sql.cancel ? (
            <button type="button" onClick={sql.cancel} aria-keyshortcuts="Escape" title="Esc">
              <Square size={14} aria-hidden /> Отменить
            </button>
          ) : (
            <button
              className={styles.run}
              type="button"
              disabled={readOnly || !sql.run}
              onClick={runSQL}
              aria-keyshortcuts="Control+Enter Meta+Enter"
              title="Выполнить выделение или весь запрос (Ctrl+Enter)"
            >
              <Play size={14} aria-hidden />
              Выполнить
            </button>
          )}
        </>
      )}
      {lua && (
        <button type="button" onClick={format}>
          Форматировать
        </button>
      )}
      {!compact && (
        <button type="button" onClick={(e) => e.currentTarget.closest('dialog')?.close()}>
          Свернуть
        </button>
      )}
    </div>
  );
  const numbers = useRef<HTMLPreElement>(null);
  const preview = useRef<HTMLPreElement>(null);
  const lines = value.split(/\r\n|\r|\n/);
  const [model, setModel] = useState<import('monaco-editor').editor.ITextModel>();
  useLayoutEffect(() => {
    if (!monaco || language !== 'lua') return;
    const document = monaco.luaModel();
    setModel(document);
    return () => {
      document.dispose();
      setModel(undefined);
    };
  }, [monaco, language]);
  useLayoutEffect(() => {
    if (model) model.setValue(value);
  }, [model, value]);
  const [marker, setMarker] = useState<import('monaco-editor').editor.IMarker>();
  useLayoutEffect(() => {
    setMarker(model && monaco?.markLua(model, issue?.line, issue?.message, column));
  }, [monaco, model, issue, column, value]);
  const syntax = model?.getLanguageId() ?? sql?.dialect ?? language;
  const tokens = useMemo(() => monaco?.tokenize(value, syntax), [monaco, value, syntax]);
  function syncScroll() {
    const field = input.current!;
    numbers.current!.scrollTop = field.scrollTop;
    preview.current?.scrollTo(field.scrollLeft, field.scrollTop);
  }
  useLayoutEffect(syncScroll, [monaco, value, input]);
  useEffect(() => {
    if (compact) return;
    const field = input.current!;
    field.focus();
    if (error) positionCursor(field, error);
  }, [compact, error, input]);
  return (
    <>
      {!compact && bar}
      {failure && <CommandError failure={failure} />}
      {message && (
        <div role="alert" id={errorId}>
          {issue ? (
            <ul aria-label="Ошибки Lua" className={styles.errors}>
              <li>
                <button
                  type="button"
                  onClick={() => {
                    input.current!.focus();
                    positionCursor(input.current!, { line: issue.line, column: column ?? 1 });
                  }}
                >
                  {message}
                </button>
              </li>
            </ul>
          ) : (
            message
          )}
        </div>
      )}
      <div className={styles.editor} data-language={syntax}>
        <pre aria-hidden ref={numbers} className={styles.numbers}>
          {issue
            ? lines.map((_, i) => (
                <span
                  key={i}
                  title={issue.line === i + 1 ? issue.message : undefined}
                  data-error={issue.line === i + 1 || undefined}
                >
                  {i + 1}
                  {'\n'}
                </span>
              ))
            : lines.map((_, i) => i + 1).join('\n')}
        </pre>
        {tokens && (
          <pre aria-hidden ref={preview}>
            {tokens.map((row, i) => {
              const mark = marker?.startLineNumber === i + 1 ? marker : undefined;
              return (
                <div key={i} data-marker={mark?.message}>
                  {row.map(({ offset, type }, j) => {
                    const part = lines[i]!.slice(offset, row[j + 1]?.offset);
                    const from = mark ? Math.max(0, mark.startColumn - 1 - offset) : 0;
                    const to = mark ? Math.min(part.length, mark.endColumn - 1 - offset) : 0;
                    return (
                      <span key={j} data-token={type.split('.')[0]}>
                        {from < to ? (
                          <>
                            {part.slice(0, from)}
                            <u>{part.slice(from, to)}</u>
                            {part.slice(to)}
                          </>
                        ) : (
                          part
                        )}
                      </span>
                    );
                  })}
                </div>
              );
            })}
          </pre>
        )}
        <textarea
          ref={input}
          name={compact ? name : undefined}
          aria-invalid={error || diagnostic ? true : undefined}
          aria-describedby={message ? errorId : descriptionId}
          required={required}
          data-code=""
          aria-label={label}
          spellCheck={false}
          wrap="off"
          readOnly={readOnly}
          value={value}
          {...completion.props}
          onKeyDown={(e) => {
            completion.props.onKeyDown?.(e);
            if (!sql || readOnly || e.defaultPrevented || e.nativeEvent.isComposing) return;
            if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') runSQL();
            else if (e.altKey && e.shiftKey && e.code === 'KeyF') formatSQL();
            else if (e.key === 'Escape' && sql.cancel) sql.cancel();
            else return;
            e.preventDefault();
          }}
          onChange={(e) => {
            completion.changed(e.currentTarget);
            onChange(e.target.value);
          }}
          onScroll={syncScroll}
        />
        {completion.list}
      </div>
      {compact && bar}
      {compact && sql?.library?.(selectedText, insert)}
      {!compact && !!hints.length && (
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
