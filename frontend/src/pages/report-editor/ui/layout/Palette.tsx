import { luminance } from '@mantine/core';
import type { BlockProps } from './fields';
import styles from './Layout.module.css';

const names: Record<string, string> = {
  blue: 'Синий',
  orange: 'Оранжевый',
  teal: 'Бирюзовый',
  pink: 'Розовый',
  indigo: 'Индиго',
  green: 'Зелёный',
  purple: 'Фиолетовый',
  amber: 'Янтарный',
  red: 'Красный',
  yellow: 'Жёлтый',
  slate: 'Серый',
  paper: 'Белый',
  slate_light: 'Светло-серый',
  green_light: 'Светло-зелёный',
  red_light: 'Светло-красный',
  amber_light: 'Светло-янтарный',
  good: 'Успех',
  warning: 'Предупреждение',
  bad: 'Ошибка',
  muted: 'Приглушённый',
};

function sample(color?: string, background?: string) {
  return (
    <span aria-hidden className={styles.swatch}>
      {color && (
        <span style={{ backgroundColor: background ?? color, color }}>
          {background ? 'Аа' : null}
        </span>
      )}
    </span>
  );
}

export function paletteOptions({ palette = [], style_presets = {} }: BlockProps['dictionaries']) {
  const colors = palette.map(({ name, hex }) => ({
    value: name,
    hex,
    label: names[name] ?? name,
    sample: sample(hex),
  }));
  const hex = (name: string) => palette.find((c) => c.name === name)?.hex;
  const presets = Object.entries(style_presets).map(([value, { fg, bg }]) => ({
    value,
    label: names[value] ?? value,
    sample: sample(hex(fg), hex(bg)),
  }));
  return { colors, presets };
}

// В HTML и печати область графика и легенда лежат на белой бумаге.
export function lowContrast(hex: string) {
  return 1.05 / (luminance(hex) + 0.05) < 3;
}
