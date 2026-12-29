import world from '../../../../assets/world.json';
import type { DistributionView } from './distribution';
import { format } from './Indicator';
import styles from './Visualization.module.css';

export const geoTitles = { map: 'Карта', geo_points: 'Точки', geo_regions: 'Регионы' };

type Samples = DistributionView['samples'];

function colorScale(samples: Samples) {
  const values = samples.map((row) => row.at(-1)!);
  // Приводим к общему десятичному разряду до округления, чтобы не потерять разницу сумм.
  const parts = values.map((value) => {
    const [significand, exponent = '0'] = String(value).split('e');
    const [whole, decimals = ''] = significand!.split('.');
    return { digits: BigInt(whole + decimals), power: Number(exponent) - decimals.length };
  });
  const power = Math.min(...parts.map((p) => p.power));
  const numbers = parts.map((p) => p.digits * 10n ** BigInt(p.power - power));
  const min = numbers.reduce((a, b) => (a < b ? a : b));
  const max = numbers.reduce((a, b) => (a > b ? a : b));
  const colors = numbers.map((n) => {
    const percent = min === max ? 50 : Number(((max - n) * 10000n) / (max - min)) / 100;
    return `color-mix(in srgb, var(--sky) ${percent}%, var(--orange))`;
  });
  return {
    colors,
    low: format(values[numbers.indexOf(min)]!),
    high: format(values[numbers.indexOf(max)]!),
  };
}

export function GeoPanel({ kind, samples }: { kind: keyof typeof geoTitles; samples: Samples }) {
  const scale = kind === 'map' ? undefined : colorScale(samples);
  const regions =
    kind === 'geo_regions'
      ? new Map(samples.map(([code], i) => [code, scale?.colors[i]]))
      : undefined;
  return (
    <>
      <svg
        role="img"
        aria-label={geoTitles[kind]}
        viewBox="-12 -12 384 204"
        className={styles.world}
      >
        <g stroke="var(--bg1)" strokeWidth=".45" fillRule="evenodd">
          {Object.entries(world).map(([code, path]) => (
            <path key={code} data-code={code} fill={regions?.get(code) ?? 'var(--bg3)'} d={path} />
          ))}
        </g>
        {!regions &&
          samples.map(([lon, lat, label], i) => {
            const x = 180 + Number(lon);
            const y = 90 - Number(lat);
            return (
              <g key={i}>
                <circle
                  cx={x}
                  cy={y}
                  r={3.5}
                  fill={scale?.colors[i] ?? 'var(--orange)'}
                  stroke="var(--bg1)"
                >
                  <title>{label}</title>
                </circle>
                {kind === 'map' && (
                  <text x={x + (x > 180 ? -6 : 6)} y={y + 4} textAnchor={x > 180 ? 'end' : 'start'}>
                    {i + 1}
                  </text>
                )}
              </g>
            );
          })}
      </svg>
      <ul className={styles.legend} aria-label="Легенда карты">
        {scale && (
          <li>
            {scale.low}
            {scale.low === scale.high ? (
              <b className={styles.bar} style={{ background: scale.colors[0] }} />
            ) : (
              <>
                <b className={styles.ramp} />
                {scale.high}
              </>
            )}
          </li>
        )}
        {regions && (
          <li>
            <b className={styles.bar} style={{ background: 'var(--bg3)' }} />
            Нет данных
          </li>
        )}
        <li>Natural Earth · 1:110 млн</li>
      </ul>
    </>
  );
}
