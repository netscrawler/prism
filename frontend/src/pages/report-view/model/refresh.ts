export const intervals = [1, 5, 15, 30, 60];

export function schedule(last: number, interval: number, ttl: number, refresh: () => void) {
  const due = last + Math.max(interval, ttl) * 60000;
  const timer = interval ? setTimeout(refresh, Math.max(0, due - Date.now())) : undefined;
  return () => clearTimeout(timer);
}
