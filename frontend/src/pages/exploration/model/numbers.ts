// Числа в параметрах и запросах могут быть точнее Number.
export function preserveNumber(_key: string, value: unknown, context?: { source?: string }) {
  if (typeof value !== 'number') return value;
  const raw = context?.source;
  if (raw && raw === JSON.stringify(value)) return value;
  if (raw && 'rawJSON' in JSON && typeof JSON.rawJSON === 'function') return JSON.rawJSON(raw);
  if (!raw && Number.isSafeInteger(value)) return value;
  throw new Error('Для точного чтения чисел обновите браузер.');
}

export function formatDecimal(raw: string) {
  const [whole, fraction] = raw.split('.');
  const integer = whole === '-0' ? '-0' : BigInt(whole!).toLocaleString('ru');
  return fraction ? integer + ',' + fraction : integer;
}

export function decimalUnits(values: unknown[]) {
  let scale = 0;
  const parts = [];
  for (const value of values) {
    // До 309 цифр целой части и до 324 знаков после точки в записи конечного DOUBLE.
    const match = /^([+-]?\d{1,309})(?:\.(\d{0,324}))?(?:[eE]([+-]?\d{1,3}))?$/.exec(String(value));
    if (!match) return;
    const [, whole, fraction = '', exponent = '0'] = match;
    const places = fraction.length - Number(exponent);
    if (places > 324 || places < -308) return;
    scale = Math.max(scale, places);
    parts.push({ digits: BigInt(whole + fraction), places });
  }
  const units = parts.map(({ digits, places }) => digits * 10n ** BigInt(scale - places));

  function format(amount: bigint, divisor = 1n) {
    let places = scale;
    // Число строк помещается в uint32. Для конечной дроби хватит 32 знаков.
    while (amount % divisor && places < scale + 32) {
      amount *= 10n;
      places++;
    }
    if (amount % divisor) return Number(`${amount / divisor}e-${places}`);
    const value = amount / divisor;
    if (!places) return Number.isSafeInteger(Number(value)) ? Number(value) : String(value);
    const digits = (value < 0n ? -value : value).toString().padStart(places + 1, '0');
    return (value < 0n ? '-' : '') + digits.slice(0, -places) + '.' + digits.slice(-places);
  }

  return { units, format, scale };
}

// При выделении нескольких колонок рядом с DECIMAL может оказаться DOUBLE.
export function decimalSeries(values: unknown[]) {
  if (!values.some((v) => typeof v === 'string' && !/[eE]/.test(v))) return;
  const exact = decimalUnits(values);
  if (!exact) return;
  const { units, format, scale } = exact;
  const sum = units.reduce((a, b) => a + b);
  function original(value: bigint) {
    const raw = String(values[units.indexOf(value)]);
    return /^-?\d+$/.test(raw) && Number.isSafeInteger(Number(raw)) ? Number(raw) : raw;
  }
  const stats = {
    sum: format(sum),
    average: format(sum, BigInt(units.length)),
    min: original(units.reduce((a, b) => (a < b ? a : b))),
    max: original(units.reduce((a, b) => (a > b ? a : b))),
  };
  function describe() {
    units.sort((a, b) => Number(a - b));
    // Перцентили и границы выбросов считаем в сотых долях исходной единицы.
    function at(percent: number) {
      const position = (units.length - 1) * percent;
      const weight = BigInt(position % 100);
      return (
        units[Math.floor(position / 100)]! * (100n - weight) +
        units[Math.ceil(position / 100)]! * weight
      );
    }
    const p25 = at(25),
      p75 = at(75);
    const margin = (3n * (p75 - p25)) / 2n;
    const outliers = units.filter((x) => x * 100n < p25 - margin || x * 100n > p75 + margin);

    const min = units[0]!,
      span = units.at(-1)! - min;
    const size = span === 0n ? 1 : Math.min(10, Math.ceil(Math.sqrt(units.length)));
    const width = BigInt(size);
    function boundary(index: number) {
      // Округление вверх до десятой доли не переносит значения в соседний интервал.
      const offset = (span * BigInt(index) * 10n + width - 1n) / width;
      return String(format(min * 10n + offset, 10n));
    }
    const bins = Array.from({ length: size }, (_, i) => ({
      from: boundary(i),
      to: boundary(i + 1),
      count: 0,
    }));
    let squares = 0n;
    for (const x of units) {
      squares += x * x;
      const index = span ? Number(((x - min) * width) / span) : 0;
      bins[Math.min(index, size - 1)]!.count++;
    }
    // Квадрат может выходить за диапазон Number, даже если само отклонение конечно.
    const squared = String(BigInt(units.length) * squares - sum * sum);
    const exponent = Math.floor(squared.length / 2);
    const root = Math.sqrt(Number(squared + 'e-' + 2 * exponent)) / units.length;
    const deviation = Number(root.toFixed(30) + 'e' + (exponent - scale));
    return {
      min: String(stats.min),
      max: String(stats.max),
      mean: stats.average,
      median: format(at(50), 100n),
      p25: format(p25, 100n),
      p75: format(p75, 100n),
      p95: format(at(95), 100n),
      deviation,
      outliers: outliers.map((x) => String(format(x))),
      bins,
    };
  }
  return { stats, describe };
}
