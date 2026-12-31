// Четыре формы и пять штрихов соответствуют пределу API в 20 серий.
export function hatch(index: number) {
  const angle = [45, -45, 0, 90][index % 4]!;
  const bands = [
    [2, 4],
    [4, 2],
    [1, 3],
    [3, 5],
    [1, 7],
  ] as const;
  const [width, gap] = bands[Math.floor(index / 4) % bands.length]!;
  return { angle, width, gap };
}

export function marker(index: number) {
  const path = [
    'M9 6a4 4 0 1 1 8 0a4 4 0 1 1-8 0',
    'M9 2h8v8H9z',
    'M13 1l5 9H8z',
    'M13 1l5 5-5 5-5-5z',
  ][index % 4]!;
  const dashes = [
    [18, 0],
    [6, 3],
    [2, 2],
    [6, 2, 2, 2],
    [9, 3],
  ] as const;
  return { path, dash: dashes[index % dashes.length]! };
}
