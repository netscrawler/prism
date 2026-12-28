const axes = <path opacity=".6" d="M2 2V20H32" />;
const line = <path strokeWidth="2" d="M5 15L13 7 21 12 29 4" />;
const bars = <path strokeWidth="5" d="M8 19V12M17 19V6M26 19V10" />;
const dots = [
  [7, 14],
  [14, 6],
  [20, 12],
  [28, 5],
] as const;

const samples = {
  line: (
    <>
      {axes}
      {line}
    </>
  ),
  area: (
    <>
      {axes}
      <path fill="currentColor" opacity=".3" d="M5 15L13 7 21 12 29 4V19H5Z" />
      {line}
    </>
  ),
  bar: (
    <>
      {axes}
      {bars}
    </>
  ),
  combo: (
    <>
      {axes}
      <path d="M32 2V20" />
      {bars}
      <g stroke="var(--orange)">{line}</g>
    </>
  ),
  scatter: (
    <>
      {axes}
      {dots.map(([x, y]) => (
        <circle key={x} cx={x} cy={y} r="1.5" fill="currentColor" />
      ))}
    </>
  ),
  bubble: (
    <>
      {axes}
      {dots.map(([x, y], i) => (
        <circle key={x} cx={x} cy={y} r={i + 1} />
      ))}
    </>
  ),
  pie: (
    <>
      <circle cx="17" cy="11" r="9" />
      <path fill="currentColor" d="M17 2V11H26A9 9 0 0 0 17 2Z" />
    </>
  ),
  doughnut: (
    <>
      <circle cx="17" cy="11" r="7" strokeWidth="4" opacity=".5" />
      <path strokeWidth="4" d="M17 4A7 7 0 0 1 24 11" />
    </>
  ),
  funnel: <path fill="currentColor" d="M3 2H31L27 6H7ZM9 9H25L21 13H13ZM14 16H20L17 20Z" />,
  treemap: <path d="M3 2H31V20H3ZM18 2V20M18 10H31M24 10V20M3 15H18" />,
  heatmap: (
    <>
      {axes}
      {[0.3, 0.7, 1, 0.6, 1, 0.4, 0.7, 0.2].map((opacity, i) => (
        <rect
          key={i}
          x={4 + (i % 4) * 7}
          y={3 + Math.floor(i / 4) * 8}
          width="5"
          height="6"
          opacity={opacity}
          fill="currentColor"
        />
      ))}
    </>
  ),
  gauge: <path strokeWidth="2.5" d="M10 18A10 10 0 1 1 24 18M17 11L23 6" />,
  radar: (
    <>
      <path opacity=".6" d="M17 1L28 6V16L17 21 6 16V6ZM17 1V21M6 6L28 16M6 16L28 6" />
      <path strokeWidth="1.5" d="M17 4L22 9 26 15 17 16 9 15 12 9Z" />
    </>
  ),
  sankey: (
    <>
      <path strokeWidth="4" d="M5 2V20M29 2V9M29 12V20" />
      <path opacity=".6" strokeWidth="6" d="M6 6C17 6 17 16 28 16M6 14C17 14 17 5 28 5" />
    </>
  ),
};
export function ChartSample({ kind }: { kind: string }) {
  return (
    <svg aria-hidden width="34" height="22" viewBox="0 0 34 22" fill="none" stroke="currentColor">
      {samples[kind as keyof typeof samples]}
    </svg>
  );
}
