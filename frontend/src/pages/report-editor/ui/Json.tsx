import { useLayoutEffect, useRef } from 'react';
import styles from './Editor.module.css';

type Props = {
  value: string;
  readOnly: boolean;
  selection?: { offset: number; length: number };
  onChange: (value: string) => void;
};

export default function Json({ value, readOnly, selection, onChange }: Props) {
  const input = useRef<HTMLTextAreaElement>(null);
  const localUndo = useRef<string | null>(null);
  useLayoutEffect(() => {
    if (localUndo.current !== value) localUndo.current = null;
  }, [value]);
  useLayoutEffect(() => {
    if (!selection || !input.current) return;
    // textarea нормализует CRLF в LF, а смещения относятся к исходному тексту.
    const position = (offset: number) => value.slice(0, offset).replace(/\r\n/g, '\n').length;
    const { offset, length } = selection;
    input.current.focus();
    input.current.setSelectionRange(position(offset), position(offset + length));
  }, [selection, value]);
  return (
    <textarea
      className={styles.source}
      ref={input}
      aria-label="JSON отчёта"
      readOnly={readOnly}
      value={value}
      spellCheck={false}
      autoCorrect="off"
      autoCapitalize="off"
      autoComplete="off"
      onInput={(event) => {
        localUndo.current =
          (event.nativeEvent as InputEvent).inputType === 'historyUndo'
            ? event.currentTarget.value
            : null;
      }}
      onKeyDown={(event) => {
        // После отмены последней правки буфер снова равен документу, но повтор ещё локальный.
        if (
          localUndo.current === value &&
          (event.code === 'KeyY' || (event.code === 'KeyZ' && event.shiftKey))
        )
          event.stopPropagation();
      }}
      onChange={(event) => onChange(event.currentTarget.value)}
    />
  );
}
