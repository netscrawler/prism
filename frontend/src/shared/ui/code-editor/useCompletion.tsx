import {
  type KeyboardEvent,
  type RefObject,
  useEffectEvent,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { analyzeLua, type AnalyzeLuaResponse } from '../../api';
import styles from './Code.module.css';

type Suggestions = Pick<AnalyzeLuaResponse, 'from' | 'to' | 'items'>;
export type LocalCompletion = {
  key: string;
  suggest: (query: string, cursor: number) => Suggestions | undefined;
};
export type Complete = (
  query: string,
  cursor: number,
  signal: AbortSignal,
) => Promise<Suggestions | undefined>;

async function lua(code: string, cursor: number | undefined, signal: AbortSignal) {
  return (await analyzeLua({ body: { code, cursor }, signal })).data;
}

export function useCompletion(
  input: RefObject<HTMLTextAreaElement | null>,
  value: string,
  complete: Complete | 'lua' | 'sql' | undefined,
  local: LocalCompletion | undefined,
  insert: (text: string) => void,
) {
  const [diagnostic, setDiagnostic] = useState<AnalyzeLuaResponse['diagnostic']>();
  const id = useId();
  const marker = useRef<HTMLSpanElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [caret, setCaret] = useState<{
    query: string;
    cursor: number;
    complete: NonNullable<typeof complete>;
    key?: string;
  }>();
  const [menu, setMenu] = useState<Suggestions>();
  const [active, setActive] = useState(0);

  function dismiss() {
    setCaret(undefined);
    setMenu(undefined);
  }
  function changed(field: HTMLTextAreaElement) {
    if (!complete) return;
    dismiss();
    setActive(0);
    if (field.value && field.selectionStart === field.selectionEnd)
      setCaret({ query: field.value, cursor: field.selectionStart, complete, key: local?.key });
  }
  function matches(field: HTMLTextAreaElement) {
    return (
      field.matches(':focus') &&
      field.value === caret?.query &&
      field.selectionStart === caret.cursor &&
      field.selectionEnd === caret.cursor
    );
  }
  const suggest = useEffectEvent((cursor: number) => local?.suggest(value, cursor));
  useLayoutEffect(() => {
    setDiagnostic(undefined);
    if (
      caret &&
      (complete !== caret.complete || caret.key !== local?.key || value !== caret.query)
    ) {
      dismiss();
      return;
    }
    if (!complete || (!caret && (complete !== 'lua' || !value))) return;
    const field = input.current!;
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      const { signal } = controller;
      if (caret && !matches(field)) {
        dismiss();
        return;
      }
      const suggestions = caret && suggest(caret.cursor);
      if (suggestions?.items.length) setMenu(suggestions);
      if (complete === 'sql') return;
      const data: AnalyzeLuaResponse | undefined = await (
        complete === 'lua'
          ? lua(field.value, caret?.cursor, signal)
          : complete(value, caret!.cursor, signal)
      ).catch(() => undefined);
      if (signal.aborted || !data) return;
      setDiagnostic(data.diagnostic);
      if (!suggestions && caret && matches(field) && data.items.length) setMenu(data);
    }, 180);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [caret, complete, input, value, local?.key]);

  useLayoutEffect(() => {
    if (!menu) return;
    const field = input.current!;
    const popup = list.current!;
    const point = marker.current!;
    function place() {
      const x = point.offsetLeft - field.scrollLeft;
      const y = point.offsetTop - field.scrollTop;
      const below = field.clientHeight - y - point.offsetHeight;
      if (x < 0 || x > field.clientWidth || y + point.offsetHeight < 0 || y > field.clientHeight) {
        dismiss();
        return;
      }
      popup.style.left = Math.max(0, Math.min(x, field.clientWidth - popup.offsetWidth)) + 'px';
      popup.style.maxHeight = Math.min(220, Math.max(y, below)) + 'px';
      popup.style.top = (below >= y ? y + point.offsetHeight : y - popup.offsetHeight) + 'px';
    }
    place();
    const observer = new ResizeObserver(place);
    observer.observe(field);
    field.addEventListener('scroll', place);
    return () => {
      observer.disconnect();
      field.removeEventListener('scroll', place);
    };
  }, [menu, input]);
  useLayoutEffect(() => {
    list.current?.children[active]?.scrollIntoView({ block: 'nearest' });
  }, [active, menu]);
  function choose(index: number) {
    const field = input.current!;
    if (!menu || !matches(field)) return;
    field.setSelectionRange(menu.from, menu.to);
    insert(menu.items[index]!.insert);
    dismiss();
  }
  function keyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (
      !menu ||
      event.nativeEvent.isComposing ||
      event.ctrlKey ||
      event.metaKey ||
      event.altKey ||
      event.shiftKey
    )
      return;
    const { key } = event;
    if (key === 'Escape') dismiss();
    else if (key === 'Enter') choose(active);
    else if (key === 'ArrowDown' || key === 'ArrowUp') {
      const length = menu.items.length;
      setActive((active + (key === 'ArrowDown' ? 1 : -1) + length) % length);
    } else return;
    event.preventDefault();
    event.stopPropagation();
  }
  return {
    diagnostic,
    changed,
    props: complete
      ? {
          'aria-autocomplete': 'list' as const,
          'aria-controls': menu ? id : undefined,
          'aria-activedescendant': menu ? id + '-' + active : undefined,
          onKeyDown: keyDown,
          onBlur: dismiss,
          onSelect: () => {
            if (caret && !matches(input.current!)) dismiss();
          },
        }
      : {},
    list: menu && caret && (
      <>
        <pre className={styles.mirror} aria-hidden>
          {value.slice(0, caret.cursor)}
          <span ref={marker} style={{ display: 'inline-block' }}>
            {'\u200b'}
          </span>
        </pre>
        <div
          ref={list}
          id={id}
          role="listbox"
          aria-label={complete === 'lua' ? 'Подсказки Lua' : 'Подсказки SQL'}
          className={styles.completions}
          onMouseDown={(e) => e.preventDefault()}
        >
          {menu.items.map(({ label }, index) => (
            <div
              key={index}
              id={id + '-' + index}
              role="option"
              aria-selected={index === active}
              onClick={() => choose(index)}
            >
              {label}
            </div>
          ))}
        </div>
      </>
    ),
  };
}
