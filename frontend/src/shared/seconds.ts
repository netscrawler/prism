export function seconds(value: number | bigint) {
  const digits = String(value < 0 ? -value : value).padStart(10, '0');
  return (
    (value < 0 ? '-' : '') + digits.slice(0, -9) + ('.' + digits.slice(-9)).replace(/\.?0+$/, '')
  );
}
