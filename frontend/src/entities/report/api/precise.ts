// Тип значения задаёт объявление параметра. До его проверки сохраняем лексему числа.
export async function readPrecise(response: Response): Promise<unknown> {
  return JSON.parse(
    await response.text(),
    (_key: string, value: unknown, context?: { source?: string }) => {
      if (typeof value !== 'number') return value;
      if (context?.source) return context.source;
      if (!Number.isSafeInteger(value))
        throw new Error('Для точного чтения чисел обновите браузер.');
      return String(value);
    },
  );
}
