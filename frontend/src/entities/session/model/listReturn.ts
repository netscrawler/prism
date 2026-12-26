import { useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef } from 'react';
import { useLocation } from 'react-router';

type Position<T> = { filters: T; page: number; focusId: string; scrollY: number };

export function useListReturn<T>(version: number, ready = false, sourceKey?: unknown) {
  const { key, pathname } = useLocation();
  const queries = useQueryClient();
  const entry = ['list-return', version, pathname, key];
  const saved =
    queries.getQueryData<Position<T>>(entry) ??
    (typeof sourceKey === 'string'
      ? queries.getQueryData<Position<T>>(['list-return', version, pathname, sourceKey])
      : undefined);
  const restored = useRef<string>(null);
  function restore(fallbackId?: string) {
    if (!saved || restored.current === key) return;
    restored.current = key;
    const target = document.getElementById(saved.focusId);
    if (!target && fallbackId) {
      document.getElementById(fallbackId)?.focus();
      return;
    }
    target?.focus({ preventScroll: true });
    window.scrollTo(0, saved.scrollY);
  }
  useLayoutEffect(() => {
    if (ready) restore();
  }, [key, ready, saved]);
  return {
    saved,
    restore,
    forget() {
      queries.removeQueries({ queryKey: entry, exact: true });
    },
    remember(focusId: string, filters: T, page = 1) {
      restored.current = key;
      queries.setQueryData<Position<T>>(entry, { focusId, filters, page, scrollY: window.scrollY });
    },
  };
}
