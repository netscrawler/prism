import { useLayoutEffect, useState } from 'react';

export function useRetryExpired(error: Error | undefined) {
  const until =
    error && 'retryUntil' in error && typeof error.retryUntil === 'number'
      ? error.retryUntil
      : undefined;
  const [, refresh] = useState(0);
  useLayoutEffect(() => {
    if (!until) return;
    const timer = setTimeout(() => refresh((n) => n + 1), Math.max(0, until - Date.now()));
    return () => clearTimeout(timer);
  }, [until]);
  return until !== undefined && Date.now() >= until;
}
