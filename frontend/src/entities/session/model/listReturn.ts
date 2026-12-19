import { useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef } from 'react';
import { useLocation } from 'react-router';

type Position<T> = { filters: T; page: number; focusId: string; scrollY: number };

export function useListReturn<T>(version: number, ready: boolean) {
  const { key } = useLocation();
  const queries = useQueryClient();
  const entry = ['list-return', version, key];
  const saved = queries.getQueryData<Position<T>>(entry);
  const restored = useRef<string>(null);
  useLayoutEffect(() => {
    if (!ready || !saved || restored.current === key) return;
    restored.current = key;
    document.getElementById(saved.focusId)?.focus({ preventScroll: true });
    window.scrollTo(0, saved.scrollY);
  }, [key, ready, saved]);
  return {
    saved,
    remember(focusId: string, filters: T, page = 1) {
      queries.setQueryData<Position<T>>(entry, { focusId, filters, page, scrollY: window.scrollY });
    },
  };
}
