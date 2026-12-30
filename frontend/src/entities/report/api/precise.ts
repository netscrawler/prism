// Тип значения задаёт объявление параметра. До его проверки сохраняем лексему числа.
export async function readPrecise(
  response: Response | string,
  parseNumber: (source: string) => unknown = String,
): Promise<unknown> {
  return JSON.parse(
    typeof response === 'string' ? response : await response.text(),
    (_key: string, value: unknown, context?: { source?: string }) => {
      if (typeof value !== 'number') return value;
      if (context?.source) return parseNumber(context.source);
      if (!Number.isSafeInteger(value))
        throw new Error('Для точного чтения чисел обновите браузер.');
      return parseNumber(String(value));
    },
  );
}
