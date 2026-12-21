import { useCallback, useLayoutEffect, useRef } from 'react';
import { positionCursor } from '../../../shared/ui/code-editor/positionCursor';

export type NodeTarget = {
  id: string;
  path: string;
  field: string;
  message: string;
  line: number;
  column: number;
};

export function escapeSegment(value: string) {
  return value.replaceAll('~', '~0').replaceAll('/', '~1');
}

export function codePosition(message: string) {
  const match = /(?:line|строка)\s+(\d+)(?:[:, ]+(?:column|столбец)?\s*(\d+))?/i.exec(message);
  return { line: Number(match?.[1] ?? 1), column: Number(match?.[2] ?? 1) };
}

export function useRevealField(target?: NodeTarget) {
  const cleanup = useRef<() => void>(undefined);
  useLayoutEffect(() => () => cleanup.current?.(), [target]);
  return useCallback((root: HTMLElement | null, field: string, message: string) => {
    const key = CSS.escape(field);
    const control = root?.querySelector<HTMLElement>(`[name="${key}"],[data-field="${key}"]`);
    if (!control || control.matches(':disabled')) return false;
    for (let parent = control.parentElement; parent; parent = parent.parentElement) {
      if (parent instanceof HTMLDetailsElement) parent.open = true;
    }
    const hint = document.createElement('span');
    hint.id = 'editor-field-error';
    hint.textContent = message;
    hint.setAttribute('aria-hidden', 'true');
    control.after(hint);
    const invalid = control.ariaInvalid;
    control.ariaInvalid = 'true';
    control.setAttribute('aria-describedby', hint.id);
    // Снимаем серверную ошибку до того, как React применит локальную проверку ввода.
    const clear = () => {
      control.removeEventListener('input', clear);
      control.ariaInvalid = invalid;
      control.removeAttribute('aria-describedby');
      hint.remove();
      cleanup.current = undefined;
    };
    control.addEventListener('input', clear);
    cleanup.current = clear;
    control.focus({ preventScroll: true });
    if (document.activeElement !== control) return false;
    if (control instanceof HTMLTextAreaElement) positionCursor(control, codePosition(message));
    control.scrollIntoView({ block: 'center' });
    return true;
  }, []);
}
