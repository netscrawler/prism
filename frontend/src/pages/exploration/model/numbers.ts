// Числа в параметрах и запросах могут быть точнее Number.
export function preserveNumber(_key: string, value: unknown, context?: { source?: string }) {
  if (typeof value !== 'number') return value;
  const raw = context?.source;
  if (raw && raw === JSON.stringify(value)) return value;
  if (raw && 'rawJSON' in JSON && typeof JSON.rawJSON === 'function') return JSON.rawJSON(raw);
  if (!raw && Number.isSafeInteger(value)) return value;
  throw new Error('Для точного чтения чисел обновите браузер.');
}
